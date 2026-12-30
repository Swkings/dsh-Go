package dsh

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Load the complete bridge preset from the repository, as the runtime overlay
// does, without installing a plugin into the user's DSH profile.
func companionEngine(t *testing.T, tasks bool) *Client {
	t.Helper()
	prefix := os.Getenv("COMPANION_DSH_PREFIX")
	if prefix == "" {
		t.Skip("COMPANION_DSH_PREFIX is unset, full companion Host not run")
	}
	prefix, err := filepath.Abs(prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DSH_PREFIX", prefix)
	bridge, err := filepath.Abs("../../runtime/bridge/dsh-go-bridge")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(bridge, "cordis.patch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if tasks {
		// Task modules resolve zod and Temporal from the Host installation.
		// Leave both the source tree and the shared engine prefix untouched.
		stage := t.TempDir()
		if err := os.Symlink(filepath.Join(prefix, "node_modules"), filepath.Join(stage, "node_modules")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(bridge, "package.json"), filepath.Join(stage, "package.json")); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(filepath.Join(stage, "lib"), os.DirFS(filepath.Join(bridge, "lib"))); err != nil {
			t.Fatal(err)
		}
		bridge = stage
	}
	patch := strings.NewReplacer(
		"name: dsh-go-bridge\n", "name: "+strconv.Quote(filepath.Join(bridge, "lib", "index.js"))+"\n",
		"name: dsh-go-bridge/companion/full-context\n", "name: "+strconv.Quote(filepath.Join(bridge, "lib", "companion", "full-context.js"))+"\n",
	).Replace(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	path := filepath.Join(t.TempDir(), "companion.patch.yml")
	if err = os.WriteFile(path, []byte(patch), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", path)
	ctx := t.Context()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestCompanionRoomsEngine(t *testing.T) {
	c := companionEngine(t, false)
	ctx := t.Context()
	run := func(op string, body object) object {
		t.Helper()
		result, err := c.Companion(ctx, op, body)
		if err != nil {
			t.Fatal(op, err)
		}
		return result
	}
	state := run("state", nil)
	body := object{"storeId": state["storeId"]}
	id := str(run("createRoom", body)["sessionId"])
	if id == "" {
		t.Fatal("missing room ID")
	}
	rooms, ok := run("rooms", body)["rooms"].([]object)
	if !ok || len(rooms) != 1 || rooms[0]["id"] != id {
		t.Fatal("new room missing from isolated Host")
	}
	body["sessionId"] = id
	if run("openRoom", body)["sessionId"] != id {
		t.Fatal("reopened the wrong room")
	}
	if err := c.CheckAlertRoom(ctx, id); err != nil {
		t.Fatal("could not verify room for notification", err)
	}
	if current := run("state", nil); current["storeId"] != state["storeId"] || current["revision"] != state["revision"] {
		t.Fatal("opening a room changed the memory store")
	}
}
