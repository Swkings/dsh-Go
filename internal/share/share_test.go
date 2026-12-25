package share

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const started = "2026-10-24T14:00:00.100Z"

func flutterFile(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../app/test/replay/fixtures/timeline.json")
	if err != nil {
		t.Fatal(err)
	}
	return []byte(text(asObject(data)["file"]))
}

func TestFlutterConversation(t *testing.T) {
	file := flutterFile(t)
	got, err := Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.V != 2 || got.Schema != 1 || got.Title != "修复登录重复提交" || got.Model != "deepseek-v4-pro" || got.App != "dsh-go 1.0.0" || got.Start != "2026-10-24T14:00:00.1Z" || !got.Tools || !got.Thinking {
		t.Fatal("lost metadata from the Dart exporter")
	}
	entries := got.Entries
	kinds := []string{"turn", "user", "reply", "tool", "todos", "reply", "command", "turn", "user", "tool", "tool", "goal", "reply", "notice"}
	if len(entries) != len(kinds) {
		t.Fatalf("got %d rows", len(entries))
	}
	for i, e := range entries {
		if e.Type != kinds[i] {
			t.Fatalf("entry %d type %q", i, e.Type)
		}
	}
	if *entries[0].D != 30900 || *entries[0].Tokens != 2400 || entries[2].T != 2100 || *entries[2].D != 3000 || entries[2].Think == "" || entries[3].Status != "failed" || entries[3].More == 0 ||
		!json.Valid([]byte(entries[3].Args)) || len(entries[4].Items) == 0 || entries[5].Plain == "" || !*entries[6].OK || entries[11].Phase == "" {
		t.Fatal("replay content or timing changed")
	}
	user := entries[1]
	if len(user.Files) != 1 || user.Files[0].Name != "log.txt" || *user.Files[0].Size != 2048 || len(user.Images) != 1 || len(got.Assets) != 1 {
		t.Fatal("lost attachments")
	}
	image := got.Assets[user.Images[0].ID]
	if image.Type != "image/png" || *image.W != 4 || *image.H != 4 || image.Data == "" {
		t.Fatal("lost image")
	}
	for _, tampered := range [][]byte{
		bytes.Replace(file, []byte(image.Data), []byte("AQID"), 1),
		bytes.Replace(file, []byte(image.Type), []byte("image/gif"), 1),
		bytes.Replace(file, []byte(image.Type), []byte("image/svg+xml"), 1),
		bytes.Replace(file, []byte(user.Images[0].ID), []byte("other-asset"), 1),
	} {
		v, err := Decode(tampered)
		if err != nil || len(v.Assets) != 0 || len(v.Entries) != len(kinds) {
			t.Fatal("bad picture must be dropped independently", err)
		}
	}
}

func reviewed() Draft {
	return Draft{Title: "离线回放", Start: started, Tools: true, Entries: []Entry{
		{Type: "user", Text: "~/workspace/test"},
		{Type: "reply", T: 17, Text: "已完成 😀"},
		{Type: "tool", T: 18, Name: "read", Status: "failed", Result: "已遮挡"},
		{Type: "notice", T: 30, Text: "Disconnected"},
	}}
}

func TestWebViewerOpensGoFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conversation.dshgo")
	if err := Save(path, reviewed()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("private output expected", err)
	}
	got, err := Open(path)
	if err != nil || got.Thinking || !got.Tools || len(got.Entries) != 4 || got.Entries[2].Status != "failed" || len(got.Assets) != 0 {
		t.Fatal("round trip failed", err)
	}

	// Use the site's real decoder with verification enabled and compare the
	// Dart fixture timeline with its Go-decoded entries in the same process.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node not available for web viewer")
	}
	viewer, err := filepath.Abs("../../site/share/viewer.js")
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := filepath.Abs("../../app/test/replay/fixtures/timeline.json")
	if err != nil {
		t.Fatal(err)
	}
	const test = `
import {readFileSync} from 'node:fs';
import {pathToFileURL} from 'node:url';
import assert from 'node:assert/strict';
globalThis.fetch = () => { throw new Error("network disabled") };
await import(pathToFileURL(process.argv[1]));
const V = globalThis.DshgoViewer;
const file = readFileSync(process.argv[2], "utf8");
const env=V.readEnvelope(file);
assert.equal(env.name,"离线回放");
assert.equal(env.kind,"conversation");
const raw=await V.decodeCode(env.code);
assert.equal(raw.v,2);
assert.equal(raw.schema,1);
assert.deepEqual(raw.include,{thinking:false,tools:true});
const {conversation,assets}=await V.openFile(file);
assert.equal(conversation.start,Date.parse("2026-10-24T14:00:00.100Z"));
assert.deepEqual(conversation.entries.map(e=>e.type),["user","reply","tool","notice"]);
assert.equal(conversation.entries[1].text,"已完成 😀");
assert.equal(conversation.entries[2].status,"failed");
assert.equal(conversation.entries[2].result,"已遮挡");
assert.deepEqual(assets,{});
const entries=JSON.parse(readFileSync(0,"utf8"));
const expected=JSON.parse(readFileSync(process.argv[3],"utf8")).timeline;
assert.deepEqual(JSON.parse(JSON.stringify(V.timeline(entries))),expected);
`
	fromDart, err := Decode(flutterFile(t))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := json.Marshal(fromDart.Entries)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", test, viewer, path, fixture)
	cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "PATH=" + os.Getenv("PATH")}
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(entries)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("site viewer: %s", out)
	}
}

func pack(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	body := map[string]any{"v": 1, "schema": 1, "kind": "conversation", "start": started, "entries": []any{}}
	for k, v := range fields {
		body[k] = v
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	code, err := encodeCode(b)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(`{"dshgo":1,"name":"ignore","kind":"profile","code":"` + code + `"}`)
}

func TestLegacyBodyAndDisplayLimits(t *testing.T) {
	title := strings.Repeat("a", 118)
	msg := strings.Repeat("文", maxText-1)
	file := pack(t, map[string]any{
		"title": " \n" + title + "😀b", "range": map[string]int{"from": 1, "to": 2, "of": 5},
		"entries": []any{
			map[string]any{"type": "future"},
			map[string]any{"type": "user", "text": msg + "😀", "t": 1.6, "files": []any{nil, "file", map[string]any{"name": "valid"}}},
			map[string]any{"type": "tool", "status": "future", "d": 0, "args": map[string]any{"cmd": "do not execute"}},
			map[string]any{"type": "command", "line": "/help", "ok": false},
		},
	})
	got, err := Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.V != 1 || got.Title != title+"…" || got.Range.Of != 5 || len(got.Entries) != 3 || got.Entries[0].Text != msg+"…" || got.Entries[0].T != 2 || len(got.Entries[0].Files) != 1 ||
		got.Entries[1].Status != "ok" || *got.Entries[1].D != 0 || got.Entries[1].Args != `{"cmd":"do not execute"}` || *got.Entries[2].OK {
		t.Fatal("legacy display semantics changed")
	}
}

func TestInvalidOrUnsupported(t *testing.T) {
	b := flutterFile(t)
	code := text(asObject(b)["code"])
	for _, c := range []struct {
		data []byte
		want error
	}{
		{[]byte("https://example.invalid/"), invalid},
		{[]byte(code), invalid},
		{bytes.Replace(b, []byte(code), []byte(code[:len(code)-8]+"________"), 1), invalid},
		{[]byte(`{"dshgo":2,"code":"not-valid.12345678"}`), invalid},
		{bytes.Repeat([]byte{' '}, maxFile+1), tooLarge},
		{pack(t, map[string]any{"v": 3}), newer},
		{pack(t, map[string]any{"schema": 2}), newer},
		{pack(t, map[string]any{"v": 0}), invalid},
		{pack(t, map[string]any{"kind": "profile"}), wrongKind},
		{pack(t, map[string]any{"start": "invalid"}), invalid},
		{pack(t, map[string]any{"entries": "broken"}), invalid},
		{pack(t, map[string]any{"entries": []any{nil}}), invalid},
		{pack(t, map[string]any{"entries": make([]struct{}, maxEntries+1)}), tooLarge},
	} {
		if _, err := Decode(c.data); !errors.Is(err, c.want) {
			t.Errorf("got %v, want %v", err, c.want)
		}
	}
	var zip bytes.Buffer
	z, _ := flate.NewWriter(&zip, flate.BestSpeed)
	chunk := make([]byte, 1<<16)
	for i := 0; i <= maxBody/len(chunk); i++ {
		_, _ = z.Write(chunk)
	}
	_ = z.Close()
	if _, err := decodeCode(base64.RawURLEncoding.EncodeToString(zip.Bytes()) + ".AAAAAAAA"); !errors.Is(err, tooLarge) {
		t.Fatal("inflation cap", err)
	}
}

func TestInviteReview(t *testing.T) {
	fragment := "v1." + strings.Repeat("0", 20) + "." + strings.Repeat("_", 43) +
		"." + strings.Repeat("-", 43) + "." + strings.Repeat("A", 22)
	for _, scheme := range []string{"https", "DSHGO"} {
		for _, host := range []string{"go.chimneys.ai", "go.dshtui.com"} {
			prefix := scheme + "://" + host + "/f#"
			d := reviewed()
			d.Entries = []Entry{{Type: "reply", Text: "邀请（" + prefix + fragment + "）"}}
			if _, err := Encode(d); !errors.Is(err, review) {
				t.Fatal("unreviewed invite accepted", err)
			}
			d.Entries[0].Text = prefix + "••••••"
			d.Title = prefix + "v1.example"
			if _, err := Encode(d); !errors.Is(err, review) {
				t.Fatal("partial invite in title accepted", err)
			}
			d.Title = "https://other.invalid/f#v1.example"
			if _, err := Encode(d); err != nil {
				t.Fatal("reviewed text rejected", err)
			}
		}
	}
}

func TestSaveOnlyReviewedFields(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "existing.dshgo")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, e := range []Entry{
		{Type: "reply", Think: "unapproved"},
		{Type: "tool", Args: "unapproved"},
		{Type: "user", Images: []ImageRef{{ID: "attachment"}}},
		{Type: "user", Text: "<dsh-note>hidden</dsh-note>"},
		{Type: "user", Text: "/home/example/project"},
		{Type: "user", Text: "API_KEY=sample-value"},
		{Type: "tool", Result: "Authorization: Bearer example"},
		{Type: "command", Line: "hidden"},
		{Type: "user", Text: strings.Repeat("a", maxText+1)},
	} {
		d := reviewed()
		d.Entries = []Entry{e}
		if err := Save(target, d); err == nil {
			t.Errorf("unexpected export for %s", e.Type)
		}
	}
	d := reviewed()
	d.Tools = false
	if err := Save(target, d); !errors.Is(err, review) {
		t.Fatal("tool opt-out ignored")
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "original" {
		t.Fatal("existing file damaged")
	}
	d.Entries = []Entry{{Type: "user", Text: "token=••••••", Error: "hidden value"}}
	if err := Save(target, d); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	body, err := decodeCode(text(asObject(data)["code"]))
	if err != nil || bytes.Contains(body, []byte("hidden value")) {
		t.Fatal("unreviewed field escaped")
	}
}
