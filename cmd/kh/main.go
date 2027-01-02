// kh is a lightweight, fast coding harness.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"encoding/json"
	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/delegation"
	"kh/internal/help"
	"kh/internal/image"
	"kh/internal/learn"
	"kh/internal/memory"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/terminal"
	"kh/internal/tools"
	"kh/internal/visual"
)

func main() {
	// A private inherited pipe owns the guardian lifetime, including os.Exit
	// and fatal signals that cannot run main's deferred cleanup.
	if len(os.Args) == 2 && os.Args[1] == visual.GuardianArgument {
		exit(visual.GuardianMain())
		return
	}
	// Claim a spawned process before configuration, rebuilding or any task
	// work, so startup failures cannot leave an untracked launch behind.
	exit(claimInheritedStartup(context.Background()))
	cfg, err := config.Load()
	configErr := err
	if configErr != nil {
		cfg = config.Defaults
	} // --rebuild does not need valid chat config
	fromFile := cfg // before inheritance/flags, to spot later file changes
	for key, field := range map[string]*string{
		"KH_PROVIDER": &cfg.Provider, "KH_MODEL": &cfg.Model, "KH_EFFORT": &cfg.Effort,
	} {
		if value := os.Getenv(key); value != "" {
			*field = value
		}
	}
	if value := os.Getenv("KH_AUTO"); value == "1" || value == "0" {
		cfg.Auto = value == "1"
	}
	// Flags override inherited settings and the config file.
	flag.StringVar(&cfg.Provider, "provider", cfg.Provider, "backend adapter")
	flag.StringVar(&cfg.Model, "model", cfg.Model, "model id")
	flag.StringVar(&cfg.Effort, "effort", cfg.Effort, "reasoning effort: low, medium, high")
	flag.BoolVar(&cfg.Auto, "auto", cfg.Auto, "automatically approve command execution")
	resume := flag.Bool("r", false, "resume the latest session")
	id := flag.String("s", "", "resume a session by id (files in ~/.kh/sessions)")
	list := flag.Bool("sessions", false, "list this folder's saved sessions")
	stay := flag.Bool("i", false, "interactive chat (the default; retained for compatibility)")
	printOnly := flag.Bool("p", false, "run a task headlessly, then exit")
	reuseWorker := flag.Bool("reuse-worker", false, "retain a task-fresh native worker")
	taskHandoff := flag.String("task-handoff", "", "native structured task handoff JSON")
	rebuildFlag := flag.Bool("rebuild", false, "rebuild this executable from local kh sources, then exit")
	helpFlag := flag.Bool("help", false, "show usage, or answer a one-off question without saving a session")
	flag.BoolVar(helpFlag, "h", false, "alias for --help")
	flag.Parse()
	if *rebuildFlag {
		otherFlags := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name != "rebuild" {
				otherFlags = true
			}
		})
		if otherFlags || flag.NArg() != 0 {
			exit(fmt.Errorf("kh --rebuild takes no other flags or task; rebuild, then run kh -r separately"))
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		exit(rebuild(ctx))
		return
	}
	if *helpFlag {
		if flag.NArg() == 0 {
			flag.Usage()
			return
		}
		if *resume || *id != "" || *stay || *printOnly || *list {
			exit(fmt.Errorf("kh --help with a request cannot be combined with -r, -s, -i, -p, or --sessions"))
		}
		exit(configErr)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		var usage strings.Builder
		previousOutput := flag.CommandLine.Output()
		flag.CommandLine.SetOutput(&usage)
		flag.PrintDefaults()
		flag.CommandLine.SetOutput(previousOutput)
		exit(help.Run(ctx, cfg, strings.Join(flag.Args(), " "), usage.String(), terminal.NewRenderer(os.Stdout, os.Stderr)))
		return
	}
	exit(configErr)
	if *taskHandoff != "" && *stay && !*reuseWorker {
		exit(fmt.Errorf("keep/interactive with structured handoff is unsupported; use reuse-worker for task-fresh follow-ups"))
	}
	applyAuto(nil, cfg.Auto)
	args := flag.Args()
	if *list || strings.Join(args, " ") == "sessions" {
		listSessions(cfg)
		return
	}
	ctx := context.Background()
	if len(args) > 0 && args[0] == "login" {
		if len(args) != 2 {
			exit(fmt.Errorf("usage: kh login <provider>"))
			return
		}
		exit(backend.Login(ctx, args[1]))
		fmt.Println("Logged in.")
		return
	}
	if len(args) > 0 {
		switch args[0] {
		case "ui":
			exit(runUICommand(ctx, cfg, fromFile, *resume, *id, args[1:]))
			return
		case "clipboard-paste":
			if len(args) != 2 {
				exit(fmt.Errorf("usage: kh clipboard-paste <tmux-pane>"))
				return
			}
			exit(clipboardPaste(args[1]))
			return
		case "spawn", "assign", "send", "peek", "inspect", "wait", "agents", "stats", "set_role", "stop":
			exit(agentCommand(args, cfg))
			return
		case "plugins":
			exit(pluginCommand(ctx, args[1:]))
			return
		case "memory":
			exit(memoryCommand(args[1:], cfg))
			return
		}
	}
	// Reject unreserved inherited chat startup before rebuilding or attaching
	// a fresh tmux session; the tmux server must not erase authoritative scope.
	if currentEcosystem == nil && (os.Getenv("KH_ECOSYSTEM_ID") != "" || os.Getenv("KH_ECOSYSTEM_AGENT_ID") != "") {
		exit(fmt.Errorf("scoped kh startup requires a spawn reservation; use native agents or /new for an independent user chat"))
	}
	if *printOnly && *stay {
		exit(fmt.Errorf("-p cannot be combined with -i"))
	}
	if *printOnly && strings.TrimSpace(strings.Join(args, " ")) == "" {
		exit(fmt.Errorf("usage: kh -p \"task\""))
	}
	// Native stop cancels startup/rebuild and running tool process groups,
	// then exits. Ctrl-C remains a per-turn cancellation below.
	ctx, shutdown := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer shutdown()
	interactive := !*printOnly
	// Build before handing a terminal to tmux so compiler failures remain
	// visible. The newly created main pane consumes a one-time skip marker;
	// other spawned/forked sessions still perform their own startup build.
	rebuildCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
	rebuilt, err := rebuildBeforeSession(rebuildCtx)
	stop()
	exit(err)
	if interactive && os.Getenv("TMUX") == "" && chatTerminal() {
		exit(attachChat(ctx, os.Args[1:], rebuilt))
		return
	}

	if os.Getenv("TMUX") != "" && interactive {
		installImagePasteBinding()
		// "on" forwards modified keys only to applications requesting them,
		// unlike "always". Leave an existing "always" setting untouched.
		if mode, err := tmux("show-options", "-s", "-v", "extended-keys"); err == nil && mode == "off" {
			_, _ = tmux("set-option", "-s", "extended-keys", "on")
		}
		defer clearImagePastePane()
	}

	if *resume {
		*id, err = session.Latest()
		exit(err)
	}
	resuming := *id != ""
	var saved session.Record
	if resuming {
		b, err := session.Load(*id)
		exit(err)
		saved, err = session.Decode(b)
		exit(err)
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "provider" && backend.Normalize(cfg.Provider) != backend.Normalize(saved.Provider) {
				exit(fmt.Errorf("session uses provider %q, not %q", saved.Provider, cfg.Provider))
			}
		})
		cfg.Provider = backend.Normalize(saved.Provider)
	} else {
		cfg.Provider = backend.Normalize(cfg.Provider)
		*id = session.New()
		name := strings.TrimPrefix(os.Getenv("KH_AGENT"), "kh:")
		if currentEcosystem != nil {
			name = currentEcosystem.self.Name
		}
		saved.Identity = session.NewIdentity(os.Getenv("KH_PARENT"), name)
		if parentSess := os.Getenv("KH_PARENT_SESSION_ID"); parentSess != "" && saved.Identity.Role == "subagent" {
			_ = session.SaveParentSession(*id, parentSess)
		}
	}
	if os.Getenv("TMUX") != "" && chatTerminal() {
		exit(nameChatPane())
	}
	eco, err := startEcosystem(ctx, cfg, *id, resuming)
	exit(err)
	defer eco.store.Close()

	if *reuseWorker || *taskHandoff != "" {
		if eco.self.ParentID == "" || resuming {
			exit(fmt.Errorf("structured task workers require a new native spawn"))
		}
		var h delegation.Handoff
		if *taskHandoff != "" {
			exit(json.Unmarshal([]byte(*taskHandoff), &h))
		} else {
			cwd, err := canonicalDirectory()
			exit(err)
			h = delegation.Handoff{Version: 1, Task: strings.Join(args, " "), Directory: cwd}
		}
		exit(h.Validate())
		exit(runTaskWorker(ctx, cfg, fromFile, h, *reuseWorker))
		return
	}

	db, err := memory.Open(memory.Path())
	exit(err)
	defer db.Close()
	cwd, err := os.Getwd()
	exit(err)
	repoScope, owner := memory.RepoScope(cwd), memory.Owner(cwd)
	memoryActive := startMemory(ctx, db, cfg, memoryNotice)
	var learner *learn.Learner
	// Delegated task prompts are not user preferences. Workers read shared
	// memory, but only user-facing chats learn durable knowledge.
	if cfg.MemoryModel != "off" && eco.self.ParentID == "" && os.Getenv("KH_PARENT") == "" {
		learner = learn.New(db, repoScope, owner, hookModel(cfg), cfg.SummaryMaxTokens*4)
		// Give queued hooks time to finish so a one-shot task's lesson is kept.
		defer func() {
			for _, n := range learner.Close(30 * time.Second) {
				fmt.Fprintln(os.Stderr, terminal.Color(os.Stderr, terminal.Harness, "(memory) "+n))
			}
		}()
	}
	var stdin io.Reader = os.Stdin
	if os.Getenv("KH_HEADLESS_WORKERS") == "1" && os.Getenv("TMUX") == "" && eco.self.ParentID != "" && interactive {
		srv, pipeR, err := startHeadlessInputServer(eco.self.ID, eco.process)
		exit(err)
		eco.headlessInput = srv
		defer func() {
			eco.headlessInput = nil
			srv.Close()
		}()
		stdin = pipeR
	}
	console := terminal.NewConsole(stdin, os.Stdout, os.Stderr)
	defer console.Close()
	stdout, stderr := console.Stdout(), console.Stderr()
	ui := terminal.NewRenderer(stdout, stderr)
	eco.stopResults = eco.startResults(ctx, terminalResultPresenter{ui})
	defer eco.stopResults()
	task := strings.Join(args, " ")
	assignedTask := eco.self.ParentID != "" && task != ""
	if assignedTask {
		ui.Task(eco.self.Name, task)
	}
	activityName := eco.self.Name
	if activityName == "" {
		activityName = "kh"
	}
	ui.Activity = terminal.NewActivity(os.Stdout, activityName)
	defer ui.Activity.Close()
	console.SetActivity(ui.Activity)
	eco.stopTitles = eco.startLiveDescendants(ctx, ui.Activity)
	defer eco.stopTitles()
	policy := tools.NewApprovalPolicy(cfg.Auto)
	visualRoot, err := eco.store.Get(ctx, eco.self.EcosystemID)
	exit(err)
	visualManager, err := visual.New(visual.Options{Owner: visualRoot.Process})
	exit(err)
	defer visualManager.Close()
	var imageGen provider.ImageGenerator
	ts := []tools.Tool{
		tools.BashWithPolicy(cfg, console, policy),
		tools.EditWithOutput(ui.Action),
		tools.Memory(db, repoScope, owner),
		tools.ViewImage(ui.Action),
		tools.GenerateImage(cwd, ui.Action, func(ctx context.Context, req provider.ImageGenRequest) (provider.ImageGenResult, error) {
			if imageGen == nil {
				return provider.ImageGenResult{}, fmt.Errorf("active provider does not support native image generation")
			}
			return imageGen.GenerateImage(ctx, req)
		}),
		delegateTool(cfg, ui.Action, policy, console),
		agentTool(cfg, ui.Action, policy, console),
		tools.Visual(visualManager, cfg, console, policy),
	}
	foundation, err := resolveProjectFoundation(ctx, cfg, cwd)
	exit(err)
	project := foundation.Config
	ts = append(ts, project.Tools()...)
	if project.Prompt != "" || len(project.Warnings) > 0 || len(project.Servers) > 0 {
		ui.Notice(project.Summary())
	}
	// Startup MCP trust prompts need live input before the model is built.
	if len(project.Servers) > 0 {
		console.Start()
	}
	mcpTools, closeMCP, connectors, err := projectTools(ctx, project, console, policy, ui.Notice)
	defer closeMCP()
	exit(err)
	ts = append(ts, mcpTools...)
	isRoot := eco.self.ParentID == "" && os.Getenv("KH_PARENT") == ""
	if isRoot {
		homeDir, _ := os.UserHomeDir()
		_ = autoTrustSelectedImports(ctx, cfg, homeDir)
	}
	hooks, err := newPluginLifecycle(cfg, project, cwd, *id, isRoot, ui.Warning)
	exit(err)
	if hooks != nil {
		hooks.action = ui.Action
		if resuming {
			hooks.input.Source = "resume"
		}
		hooks.pending = hooks.run(ctx, "SessionStart", "", "", nil, false)
		activePluginHooks = hooks
		defer hooks.end()
		ts = pluginTools(hooks, ts, console, policy)
	}
	boot, err := bootstrapSession(ctx, cfg, project, cwd, ts, ui, &imageGen, nil)
	exit(err)
	registry, exposed, dispatch, chatConfig, p := boot.registry, boot.exposed, boot.dispatch, boot.chatConfig, boot.provider
	bootstrap := newBootstrapDiagnostic(cfg.System, chatConfig.System, project.Prompt, exposed, boot.totalTools)
	ui.Notice(bootstrap.awareness())
	if warning := bootstrap.warning(); warning != "" {
		ui.Warning(warning)
	}
	if resuming {
		exit(p.Load(saved.State))
		if interactive {
			fmt.Fprintln(stdout, terminal.Color(stdout, terminal.Harness, fmt.Sprintf("--- session %s ---", *id)))
			p.Replay(terminal.NewRenderer(stdout, stdout))
			fmt.Fprintln(stdout, terminal.Color(stdout, terminal.Harness, "---"))
		}
	}

	archive, err := session.OpenArchive(*id)
	exit(err)
	defer func() {
		if err := archive.Close(); err != nil {
			fmt.Fprintln(stderr, "error:", err)
		}
	}()
	archiveOrigin := "new"
	if resuming {
		archiveOrigin = "resume"
	}
	parentSession := os.Getenv("KH_FORK_SESSION_ID")
	if parentSession != "" && resuming {
		archiveOrigin = "fork"
	}
	os.Unsetenv("KH_FORK_SESSION_ID")
	exit(archive.Append(session.ArchiveRecord{Event: provider.Event{Type: "session_start"}, Origin: archiveOrigin, ParentSessionID: parentSession}))
	if observed, ok := p.(provider.EventObserver); ok {
		observed.SetEventObserver(func(ev provider.Event) error { return archive.Append(session.ArchiveRecord{Event: ev}) })
	}
	exportModel(p, cfg.Provider)
	c := chat{hooks: hooks, archive: archive, model: p, backend: cfg.Provider, id: *id, repo: repoScope, project: project, connectors: connectors, identity: saved.Identity,
		memory: db, memoryActive: memoryActive, learn: learner, input: terminalChatInput{console}, ui: terminalChatPresenter{ui}, tools: dispatch, bootstrap: bootstrap, logicalCall: registry.LogicalCall, seen: fromFile, policy: policy,
		budget: memory.Budget{SummaryChars: cfg.SummaryMaxTokens * 4, MaxNotes: cfg.MemoryMaxNotes, CriticalChars: cfg.CriticalMemoryChars(), TopInstructions: cfg.TopInstructions, TopGotchas: cfg.TopGotchas,
			TopKnowledge: cfg.TopKnowledge, TotalChars: cfg.MemoryMaxTokens * 4}}
	exit(c.snapshotFork())
	console.SetCommandHandler(func(line string) bool {
		if line != "/fork" && line != "/new" {
			return false
		}
		if out, err := openChatPane(ctx, cfg, &c, line == "/fork"); err != nil {
			fmt.Fprintln(stderr, strings.TrimPrefix(line, "/")+":", err)
		} else {
			// Do not flush or interrupt the original session's streaming reply.
			fmt.Fprintln(stderr, terminal.Color(stderr, terminal.Harness, "("+out+")"))
		}
		return true
	})
	console.Start()
	exit(setPeerInput(true))
	defer func() { _ = setPeerInput(false) }()
	turn := func(msg string) error { return c.turn(ctx, msg) }

	setAgentState("waiting")
	if task != "" && !interactive {
		err := turn(task)
		// Failed one-shot panes may remain visible, but never retain a live
		// interactive agent process or a capacity slot just to display an error.
		exit(err)
		fmt.Fprintf(stderr, "(session %s: kh -r to continue)\n", *id)
		return
	}
	model, effort := p.Use("", "")
	fmt.Fprintln(stderr, terminal.Color(stderr, terminal.Harness, fmt.Sprintf("kh chat, session %s (%s, %s). Type while it works to steer. Ctrl-C stops a task, Ctrl-D quits, /help for commands.", *id, model, effort)))
	if task != "" {
		if !assignedTask {
			ui.Query(task)
		}
		if err := turn(task); err != nil {
			fmt.Fprintln(stderr, "error:", err)
		}
	}
	for {
		var line string
		var ok bool
		select {
		case <-ctx.Done():
			return
		case line, ok = <-console.Lines:
		}
		if ctx.Err() != nil {
			return
		}
		if !ok { // Ctrl-D
			fmt.Fprintln(stdout)
			return
		}
		// Multiline paste is message content, never a batch of slash commands.
		singleLine := !strings.ContainsAny(line, "\r\n")
		if singleLine && (line == "/image" || strings.HasPrefix(line, "/image ")) {
			attacher, ok := p.(provider.ImageAttacher)
			if !ok {
				fmt.Fprintln(stderr, "image: this provider does not support images")
				continue
			}
			path := strings.TrimSpace(strings.TrimPrefix(line, "/image"))
			url, err := image.Read(path)
			if err != nil {
				fmt.Fprintln(stderr, "image:", err)
				continue
			}
			attacher.AttachImage(url)
			fmt.Fprintln(stdout, "(image attached; type your message)")
			continue
		}
		if singleLine && line == "/compact" {
			if err := c.compact(ctx); err != nil {
				fmt.Fprintln(stderr, "compact:", err)
			}
			continue
		}
		if singleLine && strings.HasPrefix(line, "/") {
			c.command(ctx, line)
			if err := c.snapshotFork(); err != nil {
				fmt.Fprintln(stderr, "fork checkpoint:", err)
			}
		} else if line != "" {
			if err := turn(line); err != nil {
				fmt.Fprintln(stderr, "error:", err)
			}
		}
	}
}

// command handles native slash commands. Approval-policy changes apply to future
// requests immediately; model switches apply from the next message.
func (c *chat) command(ctx context.Context, line string) {
	p, policy := c.model, c.policy
	stdout := c.input.Stdout()
	cmd, arg, _ := strings.Cut(line, " ")
	var model, effort string
	switch cmd {
	case "/connector":
		if strings.TrimSpace(arg) != "" {
			fmt.Fprintln(stdout, "usage: /connector")
			return
		}
		fmt.Fprint(stdout, connectorSummary(c.connectors))
		return
	case "/project":
		if strings.TrimSpace(arg) != "diagnostics" {
			fmt.Fprintln(stdout, "usage: /project diagnostics")
			return
		}
		if c.project == nil {
			fmt.Fprintln(stdout, "No project configuration loaded.")
			return
		}
		fmt.Fprintln(stdout, c.project.Summary())
		fmt.Fprint(stdout, c.bootstrap.summary())
		fmt.Fprintf(stdout, "Configured automatic memory budget: %d bytes (configured tokens × 4 heuristic); last recalled memory: %d bytes.\n", c.budget.TotalChars, c.lastMemoryBytes)
		if c.budget.TotalChars <= 0 {
			fmt.Fprintln(stdout, "Nonpositive configured memory budget uses the retrieval legacy fallback: 16000 bytes; it does not disable recall.")
		}
		for _, warning := range c.project.Warnings {
			fmt.Fprintln(stdout, warning)
		}
		return
	case "/memory":
		if err := c.memoryCommand(ctx, strings.Fields(arg)); err != nil {
			fmt.Fprintln(stdout, "error:", err)
		}
		return
	case "/auto":
		arg = strings.TrimSpace(arg)
		if arg != "" {
			if arg != "on" && arg != "off" {
				fmt.Fprintln(stdout, "usage: /auto [on|off]")
				return
			}
			enabled := arg == "on"
			if err := config.Set("auto", enabled); err != nil {
				fmt.Fprintln(stdout, "error:", err)
				return
			}
			applyAuto(policy, enabled)
			c.seen.Auto = enabled
		}
		if policy.Auto() {
			fmt.Fprintln(stdout, "(auto on: command execution is automatically approved)")
		} else {
			fmt.Fprintln(stdout, "(auto off: commands require approval unless configured safe)")
		}
		return
	case "/provider":
		arg = strings.TrimSpace(arg)
		if arg == "" {
			var names []string
			for _, m := range backend.List() {
				if m.Capabilities.Models {
					names = append(names, m.ID)
				}
			}
			fmt.Fprintln(stdout, terminal.Color(stdout, terminal.Harness, fmt.Sprintf("(provider %s; available: %s)", backend.Normalize(c.backend), strings.Join(names, ", "))))
			return
		}
		m, ok := backend.Get(arg)
		if !ok || !m.Capabilities.Models {
			fmt.Fprintf(stdout, "error: unsupported provider %q\n", arg)
			return
		}
		if err := config.Set("provider", m.ID); err != nil {
			fmt.Fprintln(stdout, "error:", err)
			return
		}
		c.seen.Provider = m.ID
		fmt.Fprintln(stdout, terminal.Color(stdout, terminal.Harness, fmt.Sprintf("(provider %s saved for new sessions; use /new to start with %s)", m.ID, m.DisplayName)))
		return
	case "/model", "/effort":
		if arg = strings.TrimSpace(arg); arg != "" {
			// Saved to config, so every session (including open ones) follows.
			if err := config.Set(cmd[1:], arg); err != nil {
				fmt.Fprintln(stdout, "error:", err)
				return
			}
		}
		if cmd == "/model" {
			model, effort = p.Use(arg, "")
		} else {
			model, effort = p.Use("", arg)
		}
	default:
		if c.project.HasCommand(line) {
			if err := c.turn(ctx, line); err != nil {
				fmt.Fprintln(stdout, "error:", err)
			}
			return
		}
		if c.project != nil && len(c.project.Commands) > 0 {
			fmt.Fprintln(stdout, "Project commands/skills: "+strings.Join(c.project.CommandNames(), ", "))
		}
		fmt.Fprintln(stdout, "/compact   summarize context and save the session\n/fork   open the last completed conversation in a pane on the right, without steering\n/new   open a fresh session in a pane on the right, without steering\n/provider [id]   show or switch the default provider for new sessions\n/model [id]   show or switch the model, for all sessions\n/effort [low|medium|high]   show or switch thinking effort, for all sessions\n/image [path]   attach a clipboard image (macOS) or a local image for your next message\n/auto [on|off]   persist automatic command execution approval\n/memory hybrid on|off   enable local hybrid retrieval or keyword-only memory\n/memory explain   show the last retrieval’s full candidate IDs and scores\n/project diagnostics   show startup configuration diagnostics\n/connector   list session MCP startup snapshot and exposed service hints")
		return
	}
	fmt.Fprintln(stdout, terminal.Color(stdout, terminal.Harness, fmt.Sprintf("(model %s, effort %s)", model, effort)))
}

// Keep bash-invoked kh subcommands on the session's active permission policy.
func applyAuto(policy *tools.ApprovalPolicy, enabled bool) {
	if policy != nil {
		policy.SetAuto(enabled)
	}
	value := "0"
	if enabled {
		value = "1"
	}
	os.Setenv("KH_AUTO", value)
}

func exit(err error) {
	if err != nil {
		activePluginHooks.end()
		if currentEcosystem != nil {
			if currentEcosystem.stopResults != nil {
				currentEcosystem.stopResults()
			}
			if currentEcosystem.stopTitles != nil {
				currentEcosystem.stopTitles()
			}
			// Startup/configuration failures can precede chat.turn; still retain
			// their diagnostic after the one-shot pane closes.
			if self, readErr := currentEcosystem.store.Get(context.Background(), currentEcosystem.self.ID); readErr == nil && self.Conclusion == "" {
				status := "process failed"
				if self.ParentID != "" {
					status = "Failed: " + err.Error()
				}
				_ = currentEcosystem.store.PublishConclusion(context.Background(), self.ID, status)
			}
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
