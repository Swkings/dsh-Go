package dsh

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote"
)

type panelTransport func(*http.Request) (*http.Response, error)

func (call panelTransport) RoundTrip(r *http.Request) (*http.Response, error) { return call(r) }

func nativeClient(t *testing.T, bundles []object, get func(string) (int, object)) *Client {
	t.Helper()
	return scopedPanelClient(t, bundles, "", get)
}

func scopedPanelClient(t *testing.T, bundles []object, session string, get func(string) (int, object)) *Client {
	t.Helper()
	c := profileClient(t, func(method string, _ object) object {
		if method != "pluginManager/listBundles" {
			t.Fatal("unexpected RPC")
		}
		return object{"ok": true, "value": bundles}
	})
	rpc := c.http.Transport
	c.http.Transport = panelTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			return rpc.RoundTrip(r)
		}
		if _, err := r.Cookie("fixture"); err != nil || r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/dsh-go/v1/") {
			t.Fatal("wrong route or authentication")
		}
		path := strings.TrimPrefix(r.URL.Path, "/dsh-go/v1/")
		q := r.URL.Query()
		if session != "" && strings.HasPrefix(path, "views/") {
			if len(q["sessionId"]) != 1 || q.Get("sessionId") != session {
				t.Fatal("wrong session scope")
			}
			q.Del("sessionId")
		}
		if path != "capabilities" && (len(q) != 5 || q.Get("locale") != "zh-CN" || q.Get("v") != "1" ||
			q.Get("surfaces") != "panels" || q.Get("app") == "" ||
			!strings.Contains(q.Get("components"), "metric") || strings.Contains(q.Get("components"), "actions")) {
			t.Fatal("unexpected negotiation or private context")
		}
		status, body := get(path)
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	return c
}

func TestNativePanelsSelection(t *testing.T) {
	ctx := t.Context()
	const pkg = "@lab/usage~v2"
	plugin := func(name string, items ...object) object {
		return object{"pkg": name, "contributes": object{"panels": items}}
	}
	row := object{"id": "daily", "title": "今日用量", "placement": []string{"session.tab", "features"}, "backends": []string{"dsh"}, "ready": true}
	invalid := plugin("bad", row)
	invalid["native"] = false
	degraded := plugin("limited", row)
	degraded["state"] = "degraded"
	catalog := object{"v": 1, "rev": "first", "plugins": []object{
		plugin("../untrusted", row), plugin("off", row), invalid, degraded,
		plugin("sensitive", object{"id": "secret", "placement": "features", "title": "https://fixture.invalid"}),
		plugin(pkg,
			object{"id": "disabled", "placement": "features", "ready": false},
			object{"id": "private", "placement": "features", "requires": []string{"audio"}},
			object{"id": "../invoke", "placement": "features"},
			object{"id": "external", "placement": "features", "backends": []string{"other"}},
			object{"id": "chat", "placement": "session.tab"}, object{"id": "default"},
			row, row, object{"id": "fifth", "placement": "features"}),
	}}
	snapshot := object{"v": 1, "pkg": pkg, "id": "daily", "data": object{"total": 7, "other": "internal"},
		"view": object{"type": "metric", "value": object{"$": "data.total"}, "action": "internal"}, "issues": []string{"internal"}}
	bundles := []object{{"name": "off", "enabled": false}, {"name": pkg, "enabled": true}}
	views := 0
	c := nativeClient(t, bundles, func(path string) (int, object) {
		switch path {
		case "contributions":
			return 200, catalog
		case "views/" + pkg + "/daily":
			views++
			return 200, snapshot
		default:
			t.Fatal("unexpected panel route")
			return 0, nil
		}
	})
	panels, err := c.ReadNativePanels(ctx, "zh")
	if err != nil || len(panels.Items) != 1 || panels.Items[0].Package != pkg || panels.Items[0].Title != "今日用量" || views != 0 {
		t.Fatal("incorrect directory or automatic panel access", err)
	}
	rev := panels.Items[0].Revision
	view, err := c.ReadNativePanel(ctx, "zh", rev)
	if err != nil || view.View["value"] != float64(7) || views != 1 {
		t.Fatal("did not load selected panel", err)
	}
	encoded, _ := json.Marshal(view)
	if bytes.Contains(encoded, []byte("internal")) {
		t.Fatal("unbound fields escaped")
	}
	expect := func(revision string, want error) {
		t.Helper()
		if v, err := c.ReadNativePanel(ctx, "zh", revision); v != nil || err != want {
			t.Fatal("unexpected view", err)
		}
	}
	expect("../invoke", errPanelStale)
	catalog["rev"] = "second"
	expect(rev, errPanelStale)
	catalog["rev"] = "first"
	bundles[1]["enabled"] = false
	expect(rev, errPanelStale)
	if views != 1 {
		t.Fatal("unverified selection opened a panel")
	}
	bundles[1]["enabled"] = true
	snapshot["id"] = "other"
	expect(rev, errPanelStale)
	snapshot["id"] = "daily"
	snapshot["data"] = strings.Repeat("x", 32769)
	expect(rev, errPanelView)
	snapshot["data"] = nil
	snapshot["view"] = object{"type": "actions"}
	expect(rev, errPanelView)
}

func TestNativePanelsAdmission(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status                int
		body                  object
		negotiate, advertised bool
		want                  error
	}{
		{"owner denied", 403, object{"detail": "internal"}, false, false, errPanelsDenied},
		{"explicit absence", 404, object{"error": object{"code": "route-not-found"}}, false, false, errPanelsUnsupported},
		{"legacy", 404, nil, true, false, errPanelsUnsupported},
		{"advertised missing", 404, nil, true, true, errPanelsUnavailable},
		{"resource error", 404, object{"error": object{"code": "not-found"}}, false, false, errPanelsUnavailable},
		{"unsupported protocol", 200, object{"v": 2, "plugins": []any{}}, false, false, errPanelsUnavailable},
		{"malformed", 200, object{"v": 1}, false, false, errPanelsUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			negotiated := false
			c := nativeClient(t, nil, func(path string) (int, object) {
				if path == "capabilities" {
					negotiated = true
					features := []string{}
					if tc.advertised {
						features = append(features, "native-ui")
					}
					return 200, object{"v": 1, "capabilities": features}
				}
				return tc.status, tc.body
			})
			if _, err := c.ReadNativePanels(t.Context(), "zh"); err != tc.want || negotiated != tc.negotiate {
				t.Fatal("bad route negotiation", err)
			}
		})
	}
	c := nativeClient(t, nil, func(string) (int, object) { t.Fatal("unexpected HTTP"); return 0, nil })
	c.paired = true
	if _, err := c.ReadNativePanels(t.Context(), "zh"); err != errPanelsUnsupported {
		t.Fatal("paired gateway accepted")
	}
	c.paired = false
	c.tunnel = &remote.Session{}
	if _, err := c.ReadNativePanel(t.Context(), "zh", "unknown"); err != errPanelsUnsupported {
		t.Fatal("remote tunnel accepted")
	}
}

func TestNativePanelsSession(t *testing.T) {
	const id = "chat +&cwd=other?x#y"
	ctx := t.Context()
	rows := []object{
		{"id": "omitted"}, {"id": "explicit", "placement": "session.tab"},
		{"id": "both", "placement": []string{"session.tab", "features"}},
		{"id": "global", "placement": "features"},
	}
	catalog := object{"v": 1, "rev": "current", "plugins": []object{
		{"pkg": "local", "contributes": object{"panels": rows}},
		{"pkg": "disabled", "contributes": object{"panels": rows}},
	}}
	views := 0
	c := scopedPanelClient(t, []object{{"name": "disabled", "enabled": false}}, id, func(path string) (int, object) {
		switch path {
		case "contributions":
			return 200, catalog
		case "views/local/both":
			views++
			return 200, object{"v": 1, "pkg": "local", "id": "both",
				"view": object{"type": "text", "text": "Result", "action": "copy"}}
		default:
			t.Fatal("unexpected session route")
			return 0, nil
		}
	})
	tabs, err := c.ReadSessionPanels(ctx, id, "current", "zh")
	if err != nil || len(tabs.Items) != 3 || tabs.Items[0].Title != "omitted" ||
		tabs.Items[1].Title != "explicit" || tabs.Items[2].Title != "both" || views != 0 {
		t.Fatal("incorrect session catalog", err)
	}
	rev := tabs.Items[2].Revision
	for _, old := range [][2]string{{id, ""}, {"", "current"}, {"other", "current"}, {id, "reload"}} {
		if v, err := c.ReadSessionPanel(ctx, old[0], old[1], "zh", rev); err != errPanelStale || v != nil {
			t.Fatal("selection crossed a chat boundary")
		}
	}
	if v, err := c.ReadNativePanel(ctx, "zh", rev); err != errPanelStale || v != nil {
		t.Fatal("chat selection authorized a global view")
	}
	view, err := c.ReadSessionPanel(ctx, id, "current", "zh", rev)
	if err != nil || views != 1 || view.CopyAction != nil || view.View["text"] != "Result" || view.View["action"] != nil {
		t.Fatal("missing or interactive chat view", err)
	}
	catalog["rev"] = "new"
	if _, err := c.ReadSessionPanel(ctx, id, "current", "zh", rev); err != errPanelStale || views != 1 {
		t.Fatal("retired session panel reopened")
	}
	c.paired = true
	if _, err := c.ReadSessionPanels(ctx, id, "current", "zh"); err != errPanelsUnsupported {
		t.Fatal("paired connection obtained session panels")
	}
}
