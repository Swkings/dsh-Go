package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestHostManagedCompanion(t *testing.T) {
	const root = "/dsh-go/v1/companion"
	ctx, session := managedWeb(t, root, "", "/events", "/memories", "/memories/delete", "/memories/clear", "/context", "/export")
	file := filepath.Join(os.Getenv("DSH_HOME"), "companion", "state.json")
	for _, suffix := range []string{"/recall", "/session-tools/list", "/prompt-context", "/tasks", "/memories/unknown"} {
		if _, err := session.Bridge(ctx, "GET", root+suffix, nil); err == nil {
			t.Fatalf("unexpected companion route %s", suffix)
		}
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("access outside admitted routes initialized the companion")
	}
	type object = map[string]any
	call := func(op string, body object, rev float64) object {
		t.Helper()
		doc, err := session.Companion(ctx, op, body)
		if err != nil || doc["revision"] != rev {
			t.Fatal(op, "unexpected companion acknowledgement", err)
		}
		return doc
	}
	state := call("state", nil, 0)
	id := state["storeId"].(string)
	caps := state["capabilities"].(object)
	if caps["automaticRecall"] != false || caps["automaticExtraction"] != false || caps["persistence"] != "host" {
		t.Fatal("incorrect companion capabilities")
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("companion data must be private and respect DSH_HOME", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".dsh", "companion")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("companion wrote to a different DSH profile")
	}
	event := object{"storeId": id, "expectedRevision": 0, "type": "pet"}
	if call("interact", event, 1)["eventApplied"] != true {
		t.Fatal("first event was lost")
	}
	if _, err := session.Companion(ctx, "interact", event); err == nil || err.Error() != "companion/conflict" {
		t.Fatal("stale event must fail without replay")
	}
	const memoryID = "bda14047-120d-4001-8022-ed163a34521c"
	memory := object{"id": memoryID, "kind": "fact", "text": "海边", "keywords": []string{"散步"},
		"pinned": false, "source": object{"kind": "manual"}, "expiresAt": nil}
	input := object{"storeId": id, "expectedRevision": 1, "memory": memory}
	call("remember", input, 2)
	if len(call("memories", object{"storeId": id}, 2)["memories"].([]any)) != 1 ||
		len(call("context", object{"storeId": id, "query": "散步"}, 2)["memories"].([]any)) != 1 {
		t.Fatal("manual memory was not returned by the original selector")
	}
	data, err := session.CompanionExport(ctx, id, 2)
	if err != nil || !json.Valid(data) || !bytes.Contains(data, []byte("海边")) {
		t.Fatal("unexpected companion export", err)
	}
	if call("forget", object{"storeId": id, "expectedRevision": 2, "id": memoryID}, 3)["deleted"] != true {
		t.Fatal("memory was not removed")
	}
	input["expectedRevision"] = 3
	call("remember", input, 4)
	call("clear", object{"storeId": id, "expectedRevision": 4}, 5)
	if len(call("memories", object{"storeId": id}, 5)["memories"].([]any)) != 0 {
		t.Fatal("manual memories were not cleared")
	}
}
