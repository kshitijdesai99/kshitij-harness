package provider

// ModelInfo describes a selectable model exposed by a provider catalog.
type ModelInfo struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"display_name"`
	Provider         string   `json:"provider"`
	ContextWindow    int      `json:"context_window,omitempty"`
	DefaultEffort    string   `json:"default_effort,omitempty"`
	SupportedEfforts []string `json:"supported_efforts,omitempty"`
}

// ProviderCatalog groups available models for one provider backend.
type ProviderCatalog struct {
	ID          string      `json:"id"`
	DisplayName string      `json:"display_name"`
	Available   bool        `json:"available"`
	Error       string      `json:"error,omitempty"`
	Models      []ModelInfo `json:"models"`
}
