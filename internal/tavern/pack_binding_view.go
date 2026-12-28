package tavern

type PackTarget struct {
	Kind   string `json:"kind"`
	CardID string `json:"cardId,omitempty"`
	ChatID string `json:"chatId,omitempty"`
}

type PackScopeView struct {
	Token    PackRevision `json:"token"`
	Bindings []BoundPack  `json:"bindings"`
}

// Only display data travels over the bridge. Source identities, cast adoption
// records and the original documents belong to the library.
type BoundPack struct {
	BindingID   string   `json:"bindingId"`
	PackRef     PackRef  `json:"packRef"`
	Enabled     bool     `json:"enabled"`
	Removed     bool     `json:"removed"`
	OnceEpoch   int      `json:"onceEpoch"`
	Name        string   `json:"name"`
	Unavailable bool     `json:"unavailable"`
	Books       int      `json:"books"`
	Regexes     int      `json:"regexes"`
	Issues      []string `json:"issues"`
}

type PackChange struct {
	OperationID string `json:"operationId"`
	Changed     bool   `json:"changed"`
}
