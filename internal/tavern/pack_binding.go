package tavern

import "errors"

type PackScope struct {
	Kind     string `json:"kind"`
	TargetID string `json:"targetId"`
}

type PackCastRef struct {
	DomainID    string `json:"domainId"`
	OperationID string `json:"operationId"`
}

type PackSource struct {
	Kind            string      `json:"kind"`
	ResourceLocalID string      `json:"resourceLocalId"`
	EntryLocalID    string      `json:"entryLocalId,omitempty"`
	StableID        string      `json:"stableId"`
	WIPolicyEpoch   int         `json:"wiPolicyEpoch,omitempty"`
	WIPolicy        storyObject `json:"wiPolicy,omitzero"`
}

type PackBinding struct {
	BindingID       string                 `json:"bindingId"`
	BindingRevision int                    `json:"bindingRevision"`
	PackRef         PackRef                `json:"packRef"`
	Enabled         bool                   `json:"enabled"`
	Removed         bool                   `json:"removed"`
	Order           int                    `json:"order"`
	OnceEpoch       int                    `json:"onceEpoch"`
	Aliases         map[string]string      `json:"aliases"`
	CastImports     map[string]PackCastRef `json:"castImports"`
	SourceMap       []PackSource           `json:"sourceMap"`
}

type PackSnapshot struct {
	Scope    PackScope     `json:"scope"`
	Token    PackRevision  `json:"token"`
	Bindings []PackBinding `json:"bindings"`
	Issues   []storyObject `json:"issues"`
}

type PackReceipt struct {
	OperationID     string            `json:"operationId"`
	Snapshot        PackSnapshot      `json:"snapshot"`
	CreatedBindings map[string]string `json:"createdBindings"`
	ResourceChanges []storyObject     `json:"resourceChanges"`
	Changed         bool              `json:"changed"`
}

type PackEdit struct {
	Kind        string                 `json:"kind"`
	ClientKey   string                 `json:"clientKey,omitempty"`
	PackRef     *PackRef               `json:"packRef,omitempty"`
	BindingID   string                 `json:"bindingId,omitempty"`
	PackVersion string                 `json:"packVersion,omitempty"`
	Enabled     *bool                  `json:"enabled,omitempty"`
	BindingIDs  []string               `json:"bindingIds,omitempty"`
	Aliases     map[string]string      `json:"aliases,omitzero"`
	CastImports map[string]PackCastRef `json:"castImports,omitzero"`
	Imports     map[string]PackCastRef `json:"imports,omitzero"`
}

var (
	errPackTimerPolicy    = errors.New("tavern/pack-timer-policy")
	errPackBindingMissing = errors.New("tavern/pack-binding-missing")
	errPackUnavailable    = errors.New("tavern/pack-unavailable")
	errPackScope          = errors.New("tavern/pack-scope")
	errPackEdit           = errors.New("tavern/pack-edit")
)
