package dsh

import "errors"

const providerNS = "llm-pi-ai"

var (
	errProviderUnavailable = errors.New("provider/unavailable")
	errProviderReadOnly    = errors.New("provider/read-only")
	errProviderInvalid     = errors.New("provider/invalid")
	errProviderKey         = errors.New("provider/invalid-key")
	errProviderDiscovery   = errors.New("provider/discovery-failed")
	errProviderConflict    = errors.New("provider/conflict")
	errProviderRejected    = errors.New("provider/rejected")
	errProviderUnverified  = errors.New("provider/unverified")
)

type ProviderModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	ContextWindow int64    `json:"contextWindow,omitempty"`
	MaxTokens     int64    `json:"maxTokens,omitempty"`
	Input         []string `json:"input,omitempty"`
}

type ProviderDraft struct {
	Name    string          `json:"name"`
	API     string          `json:"api"`
	BaseURL string          `json:"baseURL"`
	Models  []ProviderModel `json:"models"`
}

type ProviderDiscovery struct {
	BaseURL string          `json:"baseURL"`
	Models  []ProviderModel `json:"models"`
}

// Never include the Host's credential references, headers or diagnostics.
type ProviderProfile struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	API         string          `json:"api"`
	BaseURL     string          `json:"baseURL"`
	Models      []ProviderModel `json:"models"`
	Configured  bool            `json:"configured"`
	KeyWritable bool            `json:"keyWritable"`
	Removable   bool            `json:"removable"`
}

type ProviderSettings struct {
	Revision  int64             `json:"revision"`
	Writable  bool              `json:"writable"`
	Providers []ProviderProfile `json:"providers"`
	CreatedID string            `json:"createdId,omitempty"`
}
