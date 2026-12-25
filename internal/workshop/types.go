// Package workshop installs and submits declarative, schema-1 theme and pet packs.
package workshop

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/mod/semver"
)

const (
	Origin      = "https://go.chimneys.ai"
	MaxArchive  = 64 << 20
	marketLimit = 50 << 20
)

var (
	BuiltinPets fs.FS
	badPack     = errors.New("workshop_bad_pack")
	badCatalog  = errors.New("workshop_bad_catalog")
	conflict    = errors.New("workshop_install_conflict")
	storage     = errors.New("workshop_storage")
	missing     = errors.New("workshop_not_found")
	changed     = errors.New("workshop_catalog_changed")
	network     = errors.New("workshop_network")
	builtin     = errors.New("workshop_builtin")
	identifier  = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")
	hashPattern = regexp.MustCompile("^[a-f0-9]{64}$")
)

type object = map[string]any

func obj(v any) object       { m, _ := v.(object); return m }
func str(v any) string       { s, _ := v.(string); return s }
func list(v any) []any       { a, _ := v.([]any); return a }
func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func validID(s string) bool  { return len(s) <= 40 && identifier.MatchString(s) }
func validVersion(s string) bool {
	return len(s) <= 80 && strings.Count(strings.SplitN(s, "-", 2)[0], ".") == 2 && !strings.Contains(s, "+") && semver.IsValid("v"+s)
}
func text(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, func(r rune) bool { return r < 32 }) < 0
}
func validSource(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && text(s, 2048) && strings.IndexFunc(s, unicode.IsSpace) < 0
}
func validTags(tags []string) bool {
	seen := map[string]bool{}
	for _, tag := range tags {
		if seen[tag] || !text(tag, 32) {
			return false
		}
		seen[tag] = true
	}
	return len(tags) <= 8
}

type Entry struct {
	Kind             string            `json:"kind"`
	ID               string            `json:"id"`
	Title            map[string]string `json:"title"`
	Version          string            `json:"version"`
	MinApp           string            `json:"minApp"`
	Author           string            `json:"author"`
	License          string            `json:"license"`
	Source           string            `json:"source"`
	Description      string            `json:"description"`
	Tags             []string          `json:"tags"`
	Category         string            `json:"category,omitempty"`
	SHA              string            `json:"sha256"`
	Size             int               `json:"size"`
	PublishedAt      string            `json:"publishedAt,omitempty"`
	UpdatedAt        string            `json:"updatedAt,omitempty"`
	Preview          bool              `json:"preview"`
	Unavailable      string            `json:"unavailable,omitempty"`
	Installed        bool              `json:"installed"`
	Active           bool              `json:"active"`
	InstalledVersion string            `json:"installedVersion,omitempty"`
	InstalledHash    string            `json:"installedHash,omitempty"`
	Builtin          bool              `json:"builtin,omitempty"`
	Publishable      bool              `json:"publishable,omitempty"`
}

func (e Entry) key() string { return e.Kind + "/" + e.ID }

type Library struct {
	author   authorState
	mu       sync.Mutex
	builtins map[string]*pack
	pending  *pack
	importID string

	catalogMu sync.Mutex
	origin    string
	transport http.RoundTripper
	current   *catalog
}

type pack struct {
	originalID string
	entry      Entry
	manifest   object
	assets     map[string][]byte
}

func (p *pack) detail(entry Entry) object {
	assets := map[string]string{}
	for name, b := range p.assets {
		typ := "image/png"
		switch strings.ToLower(name[strings.LastIndexByte(name, '.'):]) {
		case ".gif":
			typ = "image/gif"
		case ".webp":
			typ = "image/webp"
		case ".ttf":
			typ = "font/ttf"
		case ".otf":
			typ = "font/otf"
		}
		assets[name] = "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	return object{"entry": entry, "manifest": p.manifest, "assets": assets}
}
