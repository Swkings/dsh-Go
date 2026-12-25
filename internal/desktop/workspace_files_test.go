package desktop

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestEngineWorkspaceFiles(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	events := make(chan map[string]any, 32)
	s := New(func(name string, data any) {
		if name == "tool:files" || name == "tool:preview" {
			select {
			case events <- data.(map[string]any):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, root, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := map[string]any{"workspaceFileScopeId": id, "path": "src"}
	if err := s.Subscribe("files", "workspaceFiles/changes", dir); err != nil {
		t.Fatal(err)
	}
	wait := func(kind string) map[string]any {
		t.Helper()
		for {
			select {
			case event := <-events:
				if event["done"] == true {
					t.Fatal("workspace watch ended", event["error"])
				}
				frame := event["value"].(map[string]any)
				if frame["kind"] == kind {
					return frame
				}
			case <-ctx.Done():
				t.Fatal("missing workspace event", kind)
			}
		}
	}
	wait("ready")
	const name = "sample42.txt"
	if err := os.WriteFile(filepath.Join(root, "src", name), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	wait("change")
	s.Unsubscribe("files")
	list, err := s.Tool(ctx, "workspaceFiles/list", dir)
	if err != nil {
		t.Fatal(err)
	}
	entries := list.(map[string]any)["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["name"] != name {
		t.Fatal("watch triggered before the new file was visible")
	}
	results, err := s.Tool(ctx, "fileReferences/list", map[string]any{"agentId": id, "query": "src/sample42"})
	if err != nil {
		t.Fatal(err)
	}
	hits, ok := results.([]any)
	if !ok || len(hits) != 1 {
		t.Fatal("expected one matching file")
	}
	match := hits[0].(map[string]any)
	if match["kind"] != "file" || match["path"] != "src/"+name {
		t.Fatal("search should return workspace-relative file paths")
	}
	file := map[string]any{"workspaceFileScopeId": id, "path": match["path"]}
	if err := s.Subscribe("preview", "workspaceFiles/changes", file); err != nil {
		t.Fatal(err)
	}
	defer s.Unsubscribe("preview")
	wait("ready")
	if err := os.Remove(filepath.Join(root, "src", name)); err != nil {
		t.Fatal(err)
	}
	if wait("change")["change"].(map[string]any)["absent"] != true {
		t.Fatal("deleted file did not invalidate the preview")
	}
}
