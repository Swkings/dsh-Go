package live2d

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

type testFiles struct {
	fstest.MapFS
	closed int
}

func (f *testFiles) Close() error {
	f.closed++
	return nil
}

func TestStageServesOnlyTheActivePack(t *testing.T) {
	Assets = os.DirFS("../../app/assets/companion")
	files := &testFiles{MapFS: fstest.MapFS{
		"character/海风.png":             {Data: []byte("model data")},
		"runtime/shaders/example.frag": {Data: []byte("shader")},
		"private":                      {Data: []byte("internal")},
	}}
	stage, err := Serve(files, true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	u, _ := url.Parse(stage.URL)
	if u.Hostname() != "127.0.0.1" || u.Query().Get("bare") != "1" || strings.Contains(u.Path, stage.Ticket) {
		t.Fatal("incorrect launch scope")
	}
	base := "http://" + u.Host
	for _, tc := range []struct {
		path, method, host, content string
		status                      int
	}{
		{"app/index.html", "GET", "", "<script src=\"bridge.js\">", 200},
		{"app/stage.js", "GET", "", "window.stage =", 200},
		{"app/bridge.js", "GET", "", "dsh:live2d", 200},
		{"pack/character/海风.png", "GET", "", "model data", 200},
		{"pack/runtime/shaders/example.frag", "GET", "", "shader", 200},
		{"pack/character/海风.png", "HEAD", "", "", 200},
		{"pack/character/%2e%2e/private", "GET", "", "", 404},
		{"pack/character%2f" + url.PathEscape("海风.png"), "GET", "", "", 404},
		{"pack/private", "GET", "", "", 404},
		{"app/notice_triage.md", "GET", "", "", 404},
		{"app/stage.js", "POST", "", "", 404},
		{"app/stage.js", "GET", "other.example", "", 404},
		{"/bad/app/index.html", "GET", "", "", 404},
	} {
		p := stage.prefix + tc.path
		if strings.HasPrefix(tc.path, "/") {
			p = tc.path
		}
		req, _ := http.NewRequest(tc.method, base+p, nil)
		req.Header.Set("Origin", "null")
		if tc.host != "" {
			req.Host = tc.host
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal("local request failed")
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || !strings.Contains(string(body), tc.content) {
			t.Errorf("%s %s: %d", tc.method, tc.path, res.StatusCode)
		}
		if tc.path == "app/index.html" && (strings.Contains(string(body), "'self'") ||
			!strings.Contains(string(body), "script-src "+base+stage.prefix) ||
			!strings.Contains(string(body), "connect-src "+base+stage.prefix)) {
			t.Fatal("sandbox cannot load only its own stage")
		}
		if tc.status == 200 && (res.Header.Get("Access-Control-Allow-Origin") != "null" || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "no-referrer") {
			t.Errorf("unexpected sandbox headers for %s", tc.path)
		}
	}
	stage.Close()
	if files.closed != 1 {
		t.Fatal("pack not retired")
	}
	if res, err := http.Get(stage.URL); err == nil {
		res.Body.Close()
		t.Fatal("old stage is still reachable")
	}
}
