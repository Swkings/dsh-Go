package deepseek

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, text := range files {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTest(t *testing.T, files map[string]string) *Archive {
	t.Helper()
	a, err := Open(fixture(t, files))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

const short = `{"messages":[{"id":0,"role":"USER","fragments":[{"type":"REQUEST","content":"Hello"}]}]}`

func TestArchive(t *testing.T) {
	a := openTest(t, map[string]string{
		"chat_session_index.json":      `[{"id":"long","updated_at":"2026-11-15T00:00:00Z"}]`,
		"chat_sessions/short.json":     short,
		"chat_sessions/bad.json":       "{}\n{}",
		"chat_sessions/sub/other.json": short,
		"chat_sessions/empty.json":     `{"messages":[]}`,
		"chat_sessions/long.json": `{"title":"  小满  🌊 ","current_message_id":8,"messages":[
 {"id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"ask"},{"type":"FILE","files":[{"file_name":"one.png"}]}]},
 {"id":2,"parent_id":1,"fragments":[{"type":"THINK","content":"notes"},{"type":"RESPONSE","content":"answer"}]},
 {"id":5,"parent_id":2,"fragments":[{"type":"RESPONSE","content":"incomplete"}],"status":"FAILED"},
 {"id":4,"parent_id":2,"fragments":[{"type":"TEMPLATE_RESPONSE","content":"alternate"}]},
 {"id":7,"parent_id":5,"fragments":[]},
 {"id":8,"parent_id":7,"role":"USER","fragments":[{"type":"REQUEST","content":"next"}]}
 ]}`,
	})
	list, err := a.List(t.Context())
	if err != nil || len(list) != 2 || list[0].ID != "long" || list[0].MessageCount != 5 || list[0].Title != "小满 🌊" || list[1].ID != "short" || !list[0].UpdatedAt.Equal(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("list %+v: %v", list, err)
	}
	c, err := a.Read(list[0])
	if err != nil {
		t.Fatal(err)
	}
	m := c.Messages
	if c.Current != 5 || m[0].Text != "ask\n\n〔one.png〕" || m[1].Text != "answer" || m[1].Reasoning != "notes" || !m[2].Hidden || m[2].Text != "alternate" || !m[3].Hidden || m[4].Parent != 4 {
		t.Fatalf("%+v", c)
	}
	other := openTest(t, map[string]string{"chat_sessions/long.json": short})
	if _, err = other.Read(list[0]); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = a.List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = Open(fixture(t, map[string]string{"elsewhere.json": short})); !errors.Is(err, ErrExport) {
		t.Fatal(err)
	}
}

func TestCurrentAndDroppedRoots(t *testing.T) {
	for selected, want := range map[string]int{"1": 0, "4": 1, "999": 2, "null": 2} {
		a := openTest(t, map[string]string{"chat_sessions/path.json": fmt.Sprintf(`{"current_message_id":%s,"messages":[
   {"id":1},{"id":2,"parent_id":1,"fragments":[{"type":"REQUEST","content":"question"}]},
   {"id":3,"parent_id":2,"fragments":[{"type":"RESPONSE","content":"reply"}]},
   {"id":4,"parent_id":2},{"id":5}]}`, selected)})
		list, err := a.List(t.Context())
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		c, err := a.Read(list[0])
		if err != nil || c.Current != want || c.Messages[0].Parent != 0 || c.Messages[1].Parent != 1 {
			t.Fatal(selected, c, err)
		}
	}
}

func TestCyclesAndLargeIDs(t *testing.T) {
	data := `{"messages":[
 {"id":9007199254740993,"parent_id":9007199254740992,"fragments":[{"type":"REQUEST","content":"one"}]},
 {"id":9007199254740992,"parent_id":9007199254740993,"fragments":[{"type":"RESPONSE","content":"two"}]},
 {"id":3,"parent_id":4},{"id":4,"parent_id":3},
 {"id":5,"parent_id":4,"fragments":[{"type":"REQUEST","content":"another root"}]}]}`
	a := openTest(t, map[string]string{"chat_sessions/tree.json": "\ufeff" + strings.TrimSpace(data)})
	list, err := a.List(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	c, err := a.Read(list[0])
	if err != nil || len(c.Messages) != 3 || c.Current != 3 || c.Messages[1].Text != "two" || c.Messages[2].Parent != 2 || c.Messages[0].Parent != 0 {
		t.Fatal(c, err)
	}
}
