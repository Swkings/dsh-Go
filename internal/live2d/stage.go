// Package live2d hosts the bundled companion stage and a verified local model.
package live2d

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// Assets holds only the application's fixed stage, never an imported model.
var Assets fs.FS

//go:embed bridge.js
var bridge []byte

type Stage struct {
	URL    string
	Ticket string
	server *http.Server
	host   string
	prefix string
	mu     sync.RWMutex
	files  fs.FS
}

// Serve takes ownership of files, including when the loopback listener fails.
func Serve(files fs.FS, bare bool) (*Stage, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		closeFiles(files)
		return nil, errors.New("live2d/unavailable")
	}
	s := &Stage{files: files, Ticket: rand.Text(), host: listener.Addr().String(), prefix: "/" + rand.Text() + "/"}
	s.URL = "http://" + s.host + s.prefix + "app/index.html"
	if bare {
		s.URL += "?bare=1"
	}
	s.server = &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second}
	go s.server.Serve(listener)
	return s, nil
}

func closeFiles(files fs.FS) {
	if closer, ok := files.(io.Closer); ok {
		closer.Close()
	}
}

func (s *Stage) Close() {
	s.server.Close()
	// A handler can still be reading when Close returns. Do not let it
	// read a replacement model under the previous launch path.
	s.mu.Lock()
	defer s.mu.Unlock()
	closeFiles(s.files)
	s.files = nil
}

var types = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".json": "application/json", ".vert": "text/plain", ".frag": "text/plain",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp",
	".wav": "audio/wav", ".mp3": "audio/mpeg",
}

func (s *Stage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	name, ok := strings.CutPrefix(r.URL.Path, s.prefix)
	if !ok || s.files == nil || r.Host != s.host || (r.Method != "GET" && r.Method != "HEAD") ||
		!fs.ValidPath(name) || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// The sandboxed iframe has an opaque origin. It needs GET access to
	// textures and shaders but does not need cookies or the parent origin.
	if r.Header.Get("Origin") == "null" {
		h.Set("Access-Control-Allow-Origin", "null")
	}
	contentType := types[strings.ToLower(path.Ext(name))]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h.Set("Content-Type", contentType)
	var body io.ReadSeeker
	switch name {
	case "app/bridge.js":
		body = bytes.NewReader(bridge)
	case "app/index.html", "app/bare.js", "app/float.js", "app/scene.js", "app/stage.js", "app/stage.css":
		raw, err := fs.ReadFile(Assets, strings.TrimPrefix(name, "app/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if name == "app/index.html" {
			h.Set("Content-Security-Policy", "sandbox allow-scripts; base-uri 'none'; form-action 'none'")
			// A sandbox without allow-same-origin cannot match CSP 'self'.
			// Permit only this launch path, including for shader fetches.
			raw = bytes.ReplaceAll(raw, []byte("'self'"), []byte("http://"+s.host+s.prefix))
			raw = bytes.Replace(raw, []byte("</head>"), []byte(`<script src="bridge.js"></script></head>`), 1)
		}
		body = bytes.NewReader(raw)
	default:
		file, ok := strings.CutPrefix(name, "pack/")
		if !ok || !(strings.HasPrefix(file, "character/") || strings.HasPrefix(file, "runtime/")) {
			http.NotFound(w, r)
			return
		}
		f, err := s.files.Open(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		body, ok = f.(io.ReadSeeker)
		if !ok {
			http.NotFound(w, r)
			return
		}
	}
	http.ServeContent(w, r, name, time.Time{}, body)
}
