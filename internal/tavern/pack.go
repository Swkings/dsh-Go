package tavern

import "errors"

type decodedPack struct {
	manifest    storyObject
	manifestRaw string
	files       map[string][]byte
	archive     []byte
	digest      string
}

type PackRef struct {
	InstalledPackID string `json:"installedPackId"`
	PackVersion     string `json:"packVersion"`
}

type PackRevision struct {
	DomainID string `json:"domainId"`
	Revision int    `json:"revision"`
}

type PackResource struct {
	LocalID string   `json:"localId"`
	Kind    string   `json:"kind"`
	Path    string   `json:"path"`
	Entries int      `json:"entries"`
	Issues  []string `json:"issues"`
}

type PackVersion struct {
	Cast           []PackMember   `json:"cast"`
	Name           string         `json:"name"`
	Resources      []PackResource `json:"resources"`
	Issues         []string       `json:"issues"`
	Ref            PackRef        `json:"ref"`
	ExternalPackID string         `json:"externalPackId"`
	Digest         string         `json:"digest"`
	Availability   PackRevision   `json:"availability"`
	Removed        bool           `json:"removed"`
	ManifestRaw    string         `json:"-"`
	Manifest       storyObject    `json:"-"`
	Inspection     storyObject    `json:"-"`
}

type PackImport struct {
	Version PackVersion `json:"version"`
	Reused  bool        `json:"reused"`
}

type PackRemoval struct {
	Ref          PackRef      `json:"ref"`
	OperationID  string       `json:"operationId"`
	Availability PackRevision `json:"availability"`
	Changed      bool         `json:"changed"`
}

var (
	errPackInvalid   = errors.New("tavern/pack-invalid")
	errPackLimit     = errors.New("tavern/pack-limit")
	errPackMissing   = errors.New("tavern/pack-missing")
	errPackConflict  = errors.New("tavern/pack-version-conflict")
	errPackRevision  = errors.New("tavern/pack-revision-conflict")
	errPackOperation = errors.New("tavern/pack-operation-conflict")
	errPackStorage   = errors.New("tavern/pack-storage")
)
