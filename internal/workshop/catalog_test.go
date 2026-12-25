package workshop

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Exercise the real request/redirect/cache path without a public network.
type marketFixture struct {
	t                                *testing.T
	index, item                      object
	archive, picture                 []byte
	down, redirect, withdraw, cached bool
}

func market(t *testing.T) (*marketFixture, *Library, string, object) {
	t.Helper()
	l, dir := testLibrary(t)
	manifest := []byte(`{"schema":1,"id":"test","name":"Example","author":"Author","license":"MIT","source":"https://example.org/","extends":"paper","palette":{"seed":"#112233"}}`)
	b := zipBytes(t, map[string][]byte{"theme.json": manifest})
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	pic := pngData.Bytes()
	path := "/market/workshop/theme/test/1.0.0/" + digest(b)
	item := object{"kind": "theme", "id": "test", "title": object{"zh": "作品", "en": "Example"}, "version": "1.0.0", "minApp": "1.0.0", "author": "Author", "license": "MIT", "source": "https://example.org/", "url": path + ".zip", "sha256": digest(b), "size": len(b), "blockedVersions": []string{}, "previewSource": "theme-preview", "preview": object{"path": path + "/preview/" + digest(pic) + ".png", "sha256": digest(pic), "size": len(pic), "width": 16, "height": 16}}
	index := object{"schema": 1, "generatedAt": "2026-01-01T00:00:00.000Z", "features": object{"uploads": true, "companion": false}, "entries": []object{item}, "withdrawn": []object{}}
	f := &marketFixture{t: t, item: item, index: index, archive: b, picture: pic}
	l.transport = f
	return f, l, dir, object{"kind": "theme", "id": "test", "sha256": digest(b)}
}

func (f *marketFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != "GET" || "https://"+req.URL.Host != Origin || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Accept-Encoding") != "identity" {
		f.t.Fatal("unexpected request")
	}
	if f.down {
		return nil, io.ErrUnexpectedEOF
	}
	status := 200
	h := http.Header{}
	var body []byte
	switch req.URL.Path {
	case "/market/workshop.json":
		body, _ = json.Marshal(f.index)
		tag := "\"" + digest(body) + "\""
		h.Set("ETag", tag)
		if tag == req.Header.Get("If-None-Match") {
			status, body, f.cached = 304, nil, true
		}
	case str(f.item["url"]):
		body = f.archive
		if f.withdraw {
			f.item["blockedVersions"] = []string{"1.0.0"}
		}
		if f.redirect {
			status = 302
			h.Set("Location", "https://elsewhere.invalid/")
		}
	case str(obj(f.item["preview"])["path"]):
		body = f.picture
	default:
		f.t.Fatal("unknown route")
	}
	return &http.Response{Request: req, Header: h, StatusCode: status, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func TestCatalogOriginAndCache(t *testing.T) {
	f, l, dir, cmd := market(t)
	catalog := run(t, l, dir, object{"action": "list"})
	items := catalog["entries"].([]Entry)
	if len(items) != 1 || items[0].Installed || !items[0].Preview || catalog["stale"] != false {
		t.Fatal("unexpected catalog")
	}
	cmd["action"] = "preview"
	if !strings.HasPrefix(str(run(t, l, dir, cmd)["image"]), "data:image/png;base64,") {
		t.Fatal("preview")
	}
	cmd["action"] = "detail"
	m := obj(run(t, l, dir, cmd)["manifest"])
	if obj(m["palette"])["seed"] != "#112233" || m["surfaces"] == nil || m["extends"] != nil || !f.cached {
		t.Fatal("invalid inherited theme or missing ETag")
	}
	cmd["action"] = "install"
	run(t, l, dir, cmd)
	cmd["action"] = "apply"
	run(t, l, dir, cmd)
	l = &Library{transport: f}
	f.down = true
	if len(run(t, l, dir, object{"action": "appearance"})) != 1 {
		t.Fatal("appearance not persisted")
	}
	catalog = run(t, l, dir, object{"action": "list"})
	if catalog["stale"] != true || !catalog["entries"].([]Entry)[0].Active {
		t.Fatal("cache lost")
	}
	cmd["action"] = "install"
	if _, err := l.Run(t.Context(), dir, cmd); err != network {
		t.Fatal("allowed cached installation", err)
	}
	f.down = false
	f.item["blockedVersions"] = []string{"1.0.0"}
	if run(t, l, dir, object{"action": "list"})["entries"].([]Entry)[0].Unavailable != "workshop_version_withdrawn" {
		t.Fatal("missing withdrawal warning")
	}
	f.item["blockedVersions"] = []string{}
	if _, err := l.Run(t.Context(), dir, cmd); err == nil || err.Error() != "workshop_catalog_rollback" {
		t.Fatal("accepted rollback", err)
	}
	cmd["action"] = "uninstall"
	run(t, l, dir, cmd)
}

func TestCatalogBlocksUnverifiedInstall(t *testing.T) {
	cases := []struct {
		name, code string
		change     func(*marketFixture)
	}{
		{"redirect", "workshop_network", func(f *marketFixture) { f.redirect = true }},
		{"wrong checksum", "workshop_sha_mismatch", func(f *marketFixture) { f.archive[0]++ }},
		{"wrong size", "workshop_size_mismatch", func(f *marketFixture) { f.archive = f.archive[:len(f.archive)-1] }},
		{"withdrawn during transfer", "workshop_version_withdrawn", func(f *marketFixture) { f.withdraw = true }},
		{"future app", "workshop_min_app", func(f *marketFixture) { f.item["minApp"] = "2222.0.0" }},
		{"external URL", "workshop_bad_catalog", func(f *marketFixture) { f.item["url"] = "https://elsewhere.invalid/pack.zip" }},
		{"wrong author", "workshop_bad_pack", func(f *marketFixture) { f.item["author"] = "Other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, l, dir, cmd := market(t)
			tc.change(f)
			cmd["action"] = "install"
			if _, err := l.Run(t.Context(), dir, cmd); err == nil || err.Error() != tc.code {
				t.Fatal("unexpected result", err)
			}
			s, err := load(dir)
			if err != nil || len(s.Packs) > 0 {
				t.Fatal("unexpected state", err)
			}
		})
	}
}
