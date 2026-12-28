package tavern

type PackTarget struct {
	Kind   string `json:"kind"`
	CardID string `json:"cardId,omitempty"`
	ChatID string `json:"chatId,omitempty"`
}

type PackScopeView struct {
	Token       PackRevision         `json:"token"`
	Bindings    []BoundPack          `json:"bindings"`
	Targets     []PackAliasTarget    `json:"targets,omitempty"`
	Composition *PackCompositionView `json:"composition,omitempty"`
}

type PackAliasTarget struct {
	BindingID string    `json:"bindingId"`
	Name      string    `json:"name"`
	Scope     PackScope `json:"scope"`
}

// The editor needs the references, never the source map or full receipts.
type BoundPack struct {
	BindingID   string                 `json:"bindingId"`
	PackRef     PackRef                `json:"packRef"`
	Enabled     bool                   `json:"enabled"`
	Removed     bool                   `json:"removed"`
	OnceEpoch   int                    `json:"onceEpoch"`
	Name        string                 `json:"name"`
	Unavailable bool                   `json:"unavailable"`
	Books       int                    `json:"books"`
	Regexes     int                    `json:"regexes"`
	Issues      []string               `json:"issues"`
	Aliases     map[string]string      `json:"aliases"`
	CastImports map[string]PackCastRef `json:"castImports"`
}

type PackChange struct {
	OperationID string `json:"operationId"`
	Changed     bool   `json:"changed"`
}
