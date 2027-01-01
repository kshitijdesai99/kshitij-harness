package backend

// Facet identifies a category of ecosystem artifacts a provider can expose for opt-in import.
type Facet string

const (
	FacetSkills  Facet = "skills"
	FacetPlugins Facet = "plugins"
	FacetHooks   Facet = "hooks"
	FacetRules   Facet = "rules"
	FacetMCP     Facet = "mcp"
)

// AuthKind describes how a provider authenticates with its upstream backend.
type AuthKind string

const (
	AuthOAuth  AuthKind = "oauth"
	AuthCLI    AuthKind = "cli"
	AuthAPIKey AuthKind = "api_key"
	AuthNone   AuthKind = "none"
)

// AuthStatus reports whether credentials or runtime prerequisites are configured.
type AuthStatus struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// Capabilities declares which model and ecosystem features a provider module supports.
type Capabilities struct {
	Models          bool     `json:"models"`
	Effort          bool     `json:"effort"`
	WebSearch       bool     `json:"web_search"`
	TitleGeneration bool     `json:"title_generation"`
	EffortLevels    []string `json:"effort_levels,omitempty"`
	ImportFacets    []Facet  `json:"import_facets,omitempty"`
}

// EcosystemItem describes one discoverable skill, plugin, hook, rule, or MCP server.
type EcosystemItem struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Facet       Facet             `json:"facet"`
	Path        string            `json:"path,omitempty"`
	Description string            `json:"description,omitempty"`
	TrustID     string            `json:"trust_id,omitempty"`
	Trusted     bool              `json:"trusted,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// EcosystemInventory groups discoverable ecosystem items by facet for one provider.
type EcosystemInventory struct {
	Skills  []EcosystemItem `json:"skills,omitempty"`
	Plugins []EcosystemItem `json:"plugins,omitempty"`
	Hooks   []EcosystemItem `json:"hooks,omitempty"`
	Rules   []EcosystemItem `json:"rules,omitempty"`
	MCP     []EcosystemItem `json:"mcp,omitempty"`
}
