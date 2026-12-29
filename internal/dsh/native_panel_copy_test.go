package dsh

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestNativePanelCopyIdentityAndConsumption(t *testing.T) {
	ctx := t.Context()
	const pkg = "@lab/report"
	button := object{"action": "copy", "label": "复制统计"}
	actions := object{"type": "actions", "items": []object{button, {"label": "Guide", "action": "guide"}}}
	view := object{"type": "stack", "children": []object{{"type": "text", "text": "Usage"}, actions}}
	panel := object{"id": "totals", "title": "Report", "ready": true, "placement": "features"}
	source := object{"pkg": pkg, "version": "1.2.0", "state": "ok", "native": true, "contributes": object{"panels": []object{panel}}}
	manifest := object{"v": 1, "bridge": "1.0.0", "rev": "initial", "plugins": []object{source}}
	caps := object{"v": 1, "bridge": "1.0.0", "capabilities": []string{"native-ui"}}
	snapshot := object{"v": 1, "pkg": pkg, "id": "totals", "view": view, "data": object{"total": 1}, "rev": "r1"}
	c := nativeClient(t, []object{}, func(path string) (int, object) {
		switch path {
		case "contributions":
			return 200, manifest
		case "capabilities":
			if caps == nil {
				return 404, nil
			}
			return 200, caps
		case "views/" + pkg + "/totals":
			return 200, snapshot
		default:
			t.Fatal("unexpected read")
			return 0, nil
		}
	})
	posts := 0
	loseReply := false
	previous := c.http.Transport
	c.http.Transport = panelTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/dsh-go/v1/invoke" {
			return previous.RoundTrip(req)
		}
		posts++
		var body object
		defer req.Body.Close()
		want := object{"v": float64(1), "pkg": pkg, "id": "totals", "surface": "panel", "action": "copy", "value": object{}, "scope": object{}, "userGesture": true, "locale": "zh-CN"}
		if _, err := req.Cookie("fixture"); err != nil || req.Method != "POST" || req.URL.RawQuery != "" || json.NewDecoder(req.Body).Decode(&body) != nil || !reflect.DeepEqual(body, want) {
			t.Fatal("unexpected target, private context or missing authentication")
		}
		if loseReply {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"v":1,"issues":[],"effects":[{"type":"copy","text":"total 1"},{"type":"toast","text":"already copied"}]}`))}, nil
	})
	catalog, err := c.ReadNativePanels(ctx, "zh")
	if err != nil || len(catalog.Items) != 1 {
		t.Fatal("missing test panel", err)
	}
	rev := catalog.Items[0].Revision
	read := func(enabled bool) string {
		t.Helper()
		got, err := c.ReadNativePanel(ctx, "zh", rev)
		if err != nil || got.View == nil || (got.CopyAction != nil) != enabled {
			t.Fatal("wrong copy availability", err)
		}
		if !enabled {
			return ""
		}
		if got.CopyAction.PanelID != "totals" || got.CopyAction.Label != "复制统计" || got.CopyAction.Ticket == "" {
			t.Fatal("unsigned button")
		}
		return got.CopyAction.Ticket
	}
	stale := func(ticket string) {
		t.Helper()
		if result, err := c.InvokeNativePanelCopy(ctx, "zh", rev, ticket); err != errCopyStale || result != nil {
			t.Fatal("obsolete action accepted", err)
		}
	}
	saved := caps
	caps = nil
	read(false)
	caps = object{"v": 1, "bridge": "1.0.0", "capabilities": []string{"inventory"}}
	read(false)
	caps = saved
	manifest["plugins"] = []object{source, source}
	read(false)
	manifest["plugins"] = []object{source}
	for _, change := range []struct {
		row   object
		key   string
		value any
	}{
		{button, "label", "修改后的动作"}, {snapshot, "rev", "r2"}, {snapshot, "data", object{"total": 2}},
		{source, "version", "1.2.1"}, {manifest, "rev", "updated"}, {caps, "bridge", "2.0.0"},
	} {
		ticket := read(true)
		before := change.row[change.key]
		change.row[change.key] = change.value
		stale(ticket)
		change.row[change.key] = before
		stale(ticket)
	}
	old, ticket := read(true), read(true)
	stale(old)
	stale("../untrusted")
	if posts != 0 {
		t.Fatal("early invoke")
	}
	got, err := c.InvokeNativePanelCopy(ctx, "zh", rev, ticket)
	if err != nil || got.Text != "total 1" || posts != 1 {
		t.Fatal("wrong preview", err)
	}
	stale(ticket)
	loseReply = true
	ticket = read(true)
	if v, err := c.InvokeNativePanelCopy(ctx, "zh", rev, ticket); v != nil || err != errCopyUnknown {
		t.Fatal("lost receipt reported as success")
	}
	stale(ticket)
	if posts != 2 {
		t.Fatal("replayed non-idempotent action")
	}
}

func TestNativePanelCopyLiteralControls(t *testing.T) {
	offer := func(buttons ...any) string {
		return nativeCopyLabel(object{"type": "stack", "children": []any{object{"type": "actions", "items": buttons}}})
	}
	valid := object{"label": "Copy", "action": object{"id": "copy", "args": object{}}}
	if offer(valid) != "Copy" || offer(valid, valid) != "" {
		t.Fatal("ambiguous action or empty args")
	}
	for _, button := range []object{
		{"label": "Copy", "action": "guide"}, {"label": "Copy", "action": object{"$": "data.copy"}},
		{"label": "Copy", "action": object{"id": "copy", "args": object{"url": "untrusted"}}},
		{"label": "https://fixture.invalid", "action": "copy"}, {"label": object{"$": "data.label"}, "action": "copy"},
	} {
		if offer(button) != "" {
			t.Fatal("exposed unverified action")
		}
	}
}

func TestNativePanelCopyUnsupportedEffects(t *testing.T) {
	copyEffect := object{"type": "copy", "text": "visible"}
	for _, other := range []any{copyEffect, object{"type": "command"}, object{"type": "link"}, object{"type": "patch"}, object{"type": "open"}, object{"type": "prompt"}} {
		if _, err := nativeCopyPreview(object{"issues": []any{}, "effects": []any{copyEffect, other}}); err != errCopyResult {
			t.Fatal("partial acceptance of mixed effects")
		}
	}
	for _, s := range []string{"", "\u202ehello", "https://fixture.invalid", "<dsh-note>hidden", "password=example", strings.Repeat("x", 8001)} {
		if _, err := nativeCopyPreview(object{"issues": []any{}, "effects": []any{object{"type": "copy", "text": s}}}); err != errCopyResult {
			t.Fatal("unsafe text escaped")
		}
	}
	for _, reply := range []object{
		{"issues": []any{object{"code": "bad-effect"}}, "effects": []any{copyEffect}},
		{"issues": []any{}, "effects": []any{copyEffect}, "pending": object{}},
	} {
		if _, err := nativeCopyPreview(reply); err != errCopyResult {
			t.Fatal("unconfirmed response")
		}
	}
}
