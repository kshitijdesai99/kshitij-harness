package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"kh/internal/config"
	"kh/internal/ecosystem"
	"kh/internal/terminal"
)

const headlessPanePrefix = "headless:"

func useHeadlessWorkers() bool {
	return os.Getenv("KH_HEADLESS_WORKERS") == "1" || os.Getenv("TMUX") == ""
}

func isHeadlessPane(paneID string) bool {
	return strings.HasPrefix(paneID, headlessPanePrefix)
}

func headlessPaneID(agentID string) string {
	return headlessPanePrefix + agentID
}

func headlessAgentIDFromPane(paneID string) string {
	return strings.TrimPrefix(paneID, headlessPanePrefix)
}

func headlessWorkersDir() (string, error) {
	dir := filepath.Join(config.Dir(), "workers")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func headlessLogPath(agentID string) (string, error) {
	dir, err := headlessWorkersDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, agentID+".log"), nil
}

// headlessSocketPath stays short (< 50 bytes) to respect macOS's 104-byte
// sockaddr_un.sun_path limit even under deep test temp directories.
func headlessSocketPath(agentID string) string {
	sum := sha256.Sum256([]byte(filepath.Join(config.Dir(), "workers", agentID)))
	return filepath.Join("/tmp", fmt.Sprintf("kh-w-%d-%x.sock", os.Getuid(), sum[:8]))
}

type headlessWorkerMeta struct {
	PID          int    `json:"pid"`
	StartToken   string `json:"start_token"`
	PeerInput    bool   `json:"peer_input"`
	TaskInput    bool   `json:"task_input"`
	WorkerConfig string `json:"worker_config,omitempty"`
}

// headlessInputServer accepts isolated peer messages and task assignments over
// a private Unix socket and feeds framed sequences into the worker's Console
// (or directly into an optional onPeer callback for root Web UI sessions).
type headlessInputServer struct {
	sockPath string
	listener net.Listener
	server   *http.Server
	pipeW    *io.PipeWriter
	onPeer   func(string)

	mu        sync.RWMutex
	writeMu   sync.Mutex
	meta      headlessWorkerMeta
	closed    bool
	closeOnce sync.Once
}

func startHeadlessInputServer(agentID string, process ecosystem.ProcessIdentity) (*headlessInputServer, io.Reader, error) {
	return startHeadlessServer(agentID, process, nil)
}

func startHeadlessPeerReceiver(agentID string, process ecosystem.ProcessIdentity, onPeer func(string)) (*headlessInputServer, error) {
	srv, _, err := startHeadlessServer(agentID, process, onPeer)
	if err != nil {
		return nil, err
	}
	srv.SetPeerInput(true)
	return srv, nil
}

func startHeadlessServer(agentID string, process ecosystem.ProcessIdentity, onPeer func(string)) (*headlessInputServer, io.Reader, error) {
	sockPath := headlessSocketPath(agentID)
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, nil, fmt.Errorf("listen headless worker socket: %w", err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, nil, err
	}
	var pr io.Reader
	var pw *io.PipeWriter
	if onPeer == nil {
		pr, pw = io.Pipe()
	}
	s := &headlessInputServer{
		sockPath: sockPath,
		listener: ln,
		pipeW:    pw,
		onPeer:   onPeer,
		meta: headlessWorkerMeta{
			PID:        process.PID,
			StartToken: process.StartToken,
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", s.handleMeta)
	mux.HandleFunc("/peer", s.handlePeer)
	mux.HandleFunc("/control", s.handleControl)
	s.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = s.server.Serve(ln) }()
	return s, pr, nil
}

func (s *headlessInputServer) SetPeerInput(active bool) {
	s.mu.Lock()
	s.meta.PeerInput = active
	s.mu.Unlock()
}

func (s *headlessInputServer) SetTaskInput(active bool, workerConfig string) {
	s.mu.Lock()
	s.meta.TaskInput = active
	if workerConfig != "" {
		s.meta.WorkerConfig = workerConfig
	}
	s.mu.Unlock()
}

func (s *headlessInputServer) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.meta.PeerInput = false
		s.meta.TaskInput = false
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
		_ = s.listener.Close()
		_ = os.Remove(s.sockPath)
		s.writeMu.Lock()
		if s.pipeW != nil {
			_ = s.pipeW.Close()
		}
		s.writeMu.Unlock()
	})
}

func (s *headlessInputServer) handleMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.RLock()
	meta := s.meta
	s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meta)
}

func (s *headlessInputServer) handlePeer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || req.Message == "" {
		http.Error(w, "invalid peer message", http.StatusBadRequest)
		return
	}
	s.mu.RLock()
	active := s.meta.PeerInput && !s.closed
	s.mu.RUnlock()
	if !active {
		http.Error(w, "peer input inactive", http.StatusConflict)
		return
	}
	if s.onPeer != nil {
		go s.onPeer(req.Message)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	frame := terminal.PeerMessage(req.Message)
	s.writeMu.Lock()
	_, err := io.WriteString(s.pipeW, frame)
	s.writeMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusGone)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *headlessInputServer) handleControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var control terminal.TaskControl
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&control); err != nil {
		http.Error(w, "invalid control message", http.StatusBadRequest)
		return
	}
	s.mu.RLock()
	active := s.meta.TaskInput && !s.closed
	s.mu.RUnlock()
	if !active {
		http.Error(w, "task input inactive", http.StatusConflict)
		return
	}
	frame, err := terminal.TaskFrame(control)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.writeMu.Lock()
	_, err = io.WriteString(s.pipeW, frame)
	s.writeMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusGone)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func headlessHTTPClient(sockPath string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 5 * time.Second,
	}
}

func fetchHeadlessMeta(ctx context.Context, agent ecosystem.Agent) (headlessWorkerMeta, error) {
	sockPath := headlessSocketPath(agent.ID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/meta", nil)
	if err != nil {
		return headlessWorkerMeta{}, err
	}
	resp, err := headlessHTTPClient(sockPath).Do(req)
	if err != nil {
		return headlessWorkerMeta{}, fmt.Errorf("%s is not ready for headless input: %w", agent.Address, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return headlessWorkerMeta{}, fmt.Errorf("%s headless meta returned %d", agent.Address, resp.StatusCode)
	}
	var meta headlessWorkerMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return headlessWorkerMeta{}, err
	}
	identity, err := ecosystem.ProcessForPID(meta.PID)
	if err != nil || identity != agent.Process {
		return headlessWorkerMeta{}, fmt.Errorf("%s headless receiver identity changed", agent.Address)
	}
	return meta, nil
}

func postHeadlessJSON(ctx context.Context, agent ecosystem.Agent, endpoint string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	sockPath := headlessSocketPath(agent.ID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix"+endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := headlessHTTPClient(sockPath).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("headless %s returned %d: %s", endpoint, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (e *ecosystemRuntime) spawnHeadlessWorker(ctx context.Context, spawn workerSpawn, cfg config.Config, reservation ecosystem.Reservation, attempt *spawnAttempt) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	command := []string{exe, "--provider", cfg.Provider, "--model", cfg.Model, "--effort", cfg.Effort, "--auto=" + strconv.FormatBool(cfg.Auto)}
	if spawn.keep || spawn.reuse {
		command = append(command, "-i")
	} else {
		command = append(command, "-p")
	}
	if spawn.reuse {
		command = append(command, "--reuse-worker")
	}
	if spawn.handoff != nil {
		b, err := json.Marshal(spawn.handoff)
		if err != nil {
			return "", err
		}
		command = append(command, "--task-handoff", string(b))
	}
	command = append(command, spawn.task)

	logPath, err := headlessLogPath(reservation.Agent.ID)
	if err != nil {
		return "", err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", fmt.Errorf("open worker log: %w", err)
	}

	env := filterEnv(os.Environ(), "TMUX", "TMUX_PANE", "KH_REBUILD_EXEC_PID", "KH_PARENT", "KH_AGENT", "KH_ECOSYSTEM_ID", "KH_ECOSYSTEM_AGENT_ID", "KH_ECOSYSTEM_TOKEN", "KH_HEADLESS_WORKERS")
	env = append(env,
		"KH_HEADLESS_WORKERS=1",
		"KH_PARENT="+e.self.Address,
		"KH_AGENT="+reservation.Agent.Address,
		"KH_ECOSYSTEM_ID="+reservation.Agent.EcosystemID,
		"KH_ECOSYSTEM_AGENT_ID="+reservation.Agent.ID,
		"KH_ECOSYSTEM_TOKEN="+reservation.Token,
		"KH_AUTO="+boolFlag(cfg.Auto),
	)
	// Avoid redundant `go build` auto-rebuilds on every headless worker spawn;
	// workers already inherit the exact executable launched by their parent.
	if os.Getenv("KH_AUTO_REBUILD") == "" {
		env = append(env, "KH_AUTO_REBUILD=0")
	}

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if attempt != nil {
		attempt.attempted = true
	}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return "", err
	}
	_ = logFile.Close()
	if attempt != nil {
		attempt.created = true
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()

	if process, err := ecosystem.ProcessForPID(pid); err == nil {
		_ = e.store.ObserveLaunch(context.WithoutCancel(ctx), reservation.Agent.ID, reservation.Token, process, ecosystem.PaneInfo{SessionID: "headless", PaneID: headlessPaneID(reservation.Agent.ID)})
		if observed, err := e.store.Get(context.WithoutCancel(ctx), reservation.Agent.ID); err == nil && observed.State == ecosystem.Stopping {
			_, _ = e.stop(context.WithoutCancel(ctx), reservation.Agent.Address, "agent")
		}
	}
	return "spawned kh:" + spawn.name + " (headless; parent " + e.self.Address + ")", nil
}

func filterEnv(env []string, drop ...string) []string {
	blocked := make(map[string]bool, len(drop))
	for _, k := range drop {
		blocked[k] = true
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if !blocked[key] {
			out = append(out, kv)
		}
	}
	return out
}

func boolFlag(v bool) string {
	if v {
		return "1"
	}
	return "0"
}
