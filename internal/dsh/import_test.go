package dsh

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestImportResult(t *testing.T) {
	for _, test := range []struct{ body, code string }{
		{`{"type":"progress","done":1,"total":2}`, "deepseekChatImport/interrupted"},
		{`{"type":"outcome","outcome":{"ok":false,"error":{"reason":"busy","message":"Busy"}}}`, "deepseekChatImport/busy"},
		{`{"type":"outcome","outcome":{"ok":true,"value":{}}}`, "dsh/invalid-response"},
		{`{"type":"outcome","outcome":{"ok":true,"value":{"sessionIds":[]}}}`, "dsh/invalid-response"},
		{`{"type":"outcome","outcome":{"ok":true,"value":{"sessionIds":[],"skipped":[null],"omittedByLimit":0}}}`, "dsh/invalid-response"},
	} {
		if _, err := importResult(strings.NewReader(test.body), func(object) {}); err == nil || !strings.Contains(err.Error(), test.code) {
			t.Fatal("incorrect import failure", err)
		}
	}
}

func TestEngineArchive(t *testing.T) {
	base, token := testengine.Start(t)
	checkImportedArchive(t, base, token, false)
}

func checkImportedArchive(t *testing.T, base, token string, indexed bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.Call(ctx, "deepseekChatImport/limits", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := client.Call(ctx, "workspace/create", object{"request": object{"path": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	id := str(obj(obj(v)["workspace"])["workspaceId"])
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, entry := range []struct{ name, data string }{
		{"manifest.json", `{"export_format_version":3}`},
		{"chat_session_index.json", `[{"id":"a","inserted_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:10Z"}]`},
		{"chat_sessions/a.json", `{"id":"a","title":"Imported conversation","inserted_at":"2026-01-01T00:00:00Z","messages":[
			{"id":1,"parent_id":null,"role":"USER","status":"FINISHED","inserted_at":"2026-01-01T00:00:01Z","fragments":[{"type":"REQUEST","content":"Hello 项目审批检查"}]},
			{"id":2,"parent_id":1,"role":"ASSISTANT","status":"FINISHED","inserted_at":"2026-01-01T00:00:02Z","fragments":[{"type":"RESPONSE","content":"Hi 功能验证通过"}]},
			{"id":3,"parent_id":2,"role":"USER","status":"FINISHED","inserted_at":"2026-01-01T00:00:03Z","fragments":[{"type":"REQUEST","content":"Next"}]},
			{"id":4,"parent_id":3,"role":"ASSISTANT","status":"FINISHED","inserted_at":"2026-01-01T00:00:04Z","fragments":[{"type":"RESPONSE","content":"Done"}]}]}`},
	} {
		file, err := z.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(file, entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	content := buf.Bytes()
	progress := 0
	result, err := client.Import(ctx, id, "en", bytes.NewReader(content), int64(len(content)), func(line object) {
		if line["type"] == "progress" {
			progress++
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := list(result["sessionIds"])
	if progress == 0 || len(ids) != 1 {
		t.Fatal("missing import or progress")
	}
	rows, err := client.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != ids[0] {
		t.Fatal("imported session not found", err)
	}
	op, stop := context.WithCancel(ctx)
	stop()
	_, err = client.Import(op, id, "en", bytes.NewReader(content), int64(len(content)), func(object) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("import did not cancel")
	}
	verifyArchivedSessionSearch(t, ctx, client, rows[0], indexed)
	verifyArchiveSearch(t, ctx, client, rows[0].SessionID, indexed)
	if !indexed {
		verifyDelayedArchive(t, ctx, client, rows[0].SessionID)
		verifyForks(t, ctx, client, rows[0].SessionID)
	}
}
