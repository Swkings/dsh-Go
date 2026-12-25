package workshop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
	"golang.org/x/mod/semver"
)

type cover struct {
	Path                string `json:"path"`
	SHA                 string `json:"sha256"`
	Size, Width, Height int
}
type release struct {
	Entry
	URL           string   `json:"url"`
	Picture       *cover   `json:"preview"`
	Blocked       []string `json:"blockedVersions"`
	PreviewSource string   `json:"previewSource"`
}
type catalog struct {
	Origin, ETag string
	Raw          json.RawMessage
	generated    time.Time
	entries      map[string]release
	blocked      map[string]bool
}

func timestamp(v string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil && (t.UTC().Format(time.RFC3339) == v || t.UTC().Format("2006-01-02T15:04:05.000Z") == v)
}
func (c *catalog) decode() error {
	var data struct {
		Schema                int
		GeneratedAt           string
		Features              struct{ Uploads, Companion *bool }
		Entries, LargeEntries []release
		Withdrawn             []struct{ Kind, ID, Version, Reason, At string }
	}
	if !strict(c.Raw) || json.Unmarshal(c.Raw, &data) != nil || data.Schema != 1 || data.Features.Uploads == nil || data.Features.Companion == nil ||
		data.Entries == nil || len(data.Entries)+len(data.LargeEntries) > 1000 || data.Withdrawn == nil || len(data.Withdrawn) > 4000 {
		return badCatalog
	}
	var ok bool
	c.generated, ok = timestamp(data.GeneratedAt)
	if !ok {
		return badCatalog
	}
	c.entries = map[string]release{}
	c.blocked = map[string]bool{}
	for _, w := range data.Withdrawn {
		k := w.Kind + "/" + w.ID + "/" + w.Version
		if _, ok := timestamp(w.At); !ok || !validID(w.Kind) || !validID(w.ID) || !validVersion(w.Version) || !text(w.Reason, 2000) || c.blocked[k] {
			return badCatalog
		}
		c.blocked[k] = true
	}
	for _, r := range append(data.Entries, data.LargeEntries...) {
		if _, seen := c.entries[r.key()]; seen || !r.valid() {
			return badCatalog
		}
		seen := map[string]bool{}
		for _, v := range r.Blocked {
			if seen[v] || !validVersion(v) {
				return badCatalog
			}
			seen[v] = true
			c.blocked[r.key()+"/"+v] = true
		}
		r.Installed, r.Active, r.Builtin = false, false, false
		r.InstalledHash, r.InstalledVersion, r.Unavailable = "", "", ""
		r.Preview = r.Picture != nil
		r.Title = map[string]string{"zh": r.Title["zh"], "en": r.Title["en"]}
		if r.Tags == nil {
			r.Tags = []string{}
		}
		switch {
		case c.blocked[r.key()+"/"+r.Version]:
			r.Unavailable = "workshop_version_withdrawn"
		case semver.Compare("v"+version.Version, "v"+r.MinApp) < 0:
			r.Unavailable = "workshop_min_app"
		case r.Size > marketLimit:
			r.Unavailable = "workshop_app_too_old"
		}
		c.entries[r.key()] = r
	}
	return nil
}

func (r release) valid() bool {
	path := "/market/workshop/" + r.key() + "/" + r.Version + "/" + r.SHA
	if !validID(r.Kind) || !validID(r.ID) || !validVersion(r.Version) || !validVersion(r.MinApp) || !hashPattern.MatchString(r.SHA) || r.Size < 1 ||
		!text(r.Title["zh"], 120) || !text(r.Title["en"], 120) || !text(r.Author, 256) || !text(r.License, 100) || !validSource(r.Source) ||
		r.URL != path+".zip" || r.Blocked == nil || len(r.Blocked) > 4000 || r.Description != "" && !text(r.Description, 512) || !validTags(r.Tags) ||
		r.Category != "" && !validID(r.Category) {
		return false
	}
	for _, v := range []string{r.PublishedAt, r.UpdatedAt} {
		if _, ok := timestamp(v); v != "" && !ok {
			return false
		}
	}
	if r.Kind != "theme" && r.Kind != "pet" {
		return true
	}
	if !slices.Contains([]string{"CC0-1.0", "CC-BY-4.0", "CC-BY-SA-4.0", "MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "LicenseRef-Author-Permission"}, r.License) {
		return false
	}
	if r.PreviewSource != "" && r.PreviewSource != map[string]string{"pet": "pet-idle", "theme": "theme-preview"}[r.Kind] {
		return false
	}
	p := r.Picture
	return p == nil || hashPattern.MatchString(p.SHA) && p.Path == path+"/preview/"+p.SHA+".png" && p.Size >= 1 && p.Size <= 2<<20 && p.Width >= 1 && p.Width <= 512 && p.Height >= 1 && p.Height <= 512
}

func (l *Library) site() string {
	if l.origin != "" {
		return l.origin
	}
	return Origin
}

func (l *Library) get(ctx context.Context, path, etag string, limit int) ([]byte, string, error) {
	site := l.site()
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || site != "https://"+u.Host {
		return nil, "", errors.New("workshop_untrusted_origin")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", site+path, nil)
	if err != nil {
		return nil, "", network
	}
	req.Header.Set("Accept-Encoding", "identity")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	client := http.Client{Transport: l.transport, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", network
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 && etag != "" {
		return nil, etag, nil
	}
	if resp.StatusCode != 200 || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return nil, "", network
	}
	if resp.ContentLength > int64(limit) {
		return nil, "", errors.New("workshop_size_mismatch")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, "", network
	}
	if len(b) > limit {
		return nil, "", errors.New("workshop_size_mismatch")
	}
	return b, resp.Header.Get("ETag"), nil
}

func validETag(tag string) bool { return len(tag) <= 512 && !strings.ContainsAny(tag, "\r\n") }

func (l *Library) cached(dir string) *catalog {
	if l.current == nil {
		var c catalog
		b, err := readFile(filepath.Join(dir, "catalog.json"), 9<<20)
		if err == nil && json.Unmarshal(b, &c) == nil && c.Origin == l.site() && validETag(c.ETag) && c.decode() == nil {
			l.current = &c
		}
	}
	return l.current
}

// A stale catalog is browse-only. Never accept a server rollback that forgets
// a withdrawn release, even if its current entry has since disappeared.
func (l *Library) refresh(ctx context.Context, dir string) (*catalog, error) {
	l.catalogMu.Lock()
	defer l.catalogMu.Unlock()
	old := l.cached(dir)
	var tag string
	if old != nil {
		tag = old.ETag
	}
	b, etag, err := l.get(ctx, "/market/workshop.json", tag, 8<<20)
	if err != nil {
		return old, err
	}
	if b == nil {
		return old, nil
	}
	c := &catalog{Origin: l.site(), ETag: etag, Raw: b}
	if !validETag(etag) || c.decode() != nil {
		return old, badCatalog
	}
	if old != nil {
		rollback := errors.New("workshop_catalog_rollback")
		if c.generated.Before(old.generated) {
			return old, rollback
		}
		for k := range old.blocked {
			if !c.blocked[k] {
				return old, rollback
			}
		}
	}
	l.current = c
	if raw, err := json.Marshal(c); err == nil && os.MkdirAll(dir, 0700) == nil {
		_ = atomicWrite(filepath.Join(dir, "catalog.json"), raw)
	}
	return c, nil
}

func (l *Library) verified(ctx context.Context, path, hash string, size int) ([]byte, error) {
	b, _, err := l.get(ctx, path, "", size)
	if err != nil {
		return nil, err
	}
	if len(b) != size {
		return nil, errors.New("workshop_size_mismatch")
	}
	if digest(b) != hash {
		return nil, errors.New("workshop_sha_mismatch")
	}
	return b, nil
}
