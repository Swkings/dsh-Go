package dsh

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestDeleteListedEngine(t *testing.T) {
	prefix := os.Getenv("COMPANION_DSH_PREFIX")
	if prefix == "" || runtime.GOOS == "windows" {
		t.Skip("requires a patched DSH with the deletion bridge on a supported platform")
	}
	t.Setenv("DSH_PREFIX", prefix)
	bridge, err := filepath.Abs("../../runtime/bridge/dsh-go-bridge/lib/index.js")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "patch.json")
	body := `[
		{"id":"session-telemetry-otel","disabled":true},
		{"id":"desktop-product-telemetry","disabled":true},
		{"insert":[{"id":"dsh-go-bridge","name":` + strconv.Quote(bridge) + `}]}
	]`
	if err := os.WriteFile(patch, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	client, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated login failed")
	}
	defer client.Close()
	if ok, err := client.CanDelete(ctx); err != nil || !ok {
		t.Fatal("patched engine did not offer permanent deletion", err)
	}
	id, err := client.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := client.DeleteListed(ctx, id); got != "inventory-changed" {
		t.Fatalf("blank target was accepted, got %s", got)
	}
	if err := client.Prompt(ctx, id, "temporary deletion target", uuid()); err != nil {
		t.Fatal(err)
	}
	for {
		rows, err := client.Sessions(ctx)
		if err != nil || len(rows) != 1 || rows[0].SessionID != id {
			t.Fatal("isolated inventory unexpected", err)
		}
		if !rows[0].Blank && !rows[0].Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	value, err := client.Call(ctx, "schedule/create", object{"request": object{
		"title": "Protect test chat", "prompt": "test", "timing": object{"kind": "every", "every_seconds": 86400},
		"target": object{"kind": "session", "sessionId": id},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := client.DeleteListed(ctx, id); got != "session-related" {
		t.Fatalf("expected scheduled task refusal, got %s", got)
	}
	task := obj(value)
	if _, err := client.Call(ctx, "schedule/edit", object{"request": object{
		"id": task["id"], "action": "delete", "expectedUpdatedAt": task["updatedAt"],
	}}); err != nil {
		t.Fatal(err)
	}
	if got := client.DeleteListed(ctx, id); got != "deleted" {
		t.Fatalf("expected deletion, got %s", got)
	}
	if rows, err := client.Sessions(ctx); err != nil || len(rows) != 0 {
		t.Fatal("deleted session still listed", err)
	}
}
