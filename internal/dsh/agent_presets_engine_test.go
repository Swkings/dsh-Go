package dsh

import (
	"errors"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestDefaultAgentPresetEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx := t.Context()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	content, err := c.AgentPresetContent(ctx, "minimal")
	if err != nil || *content == "" {
		t.Fatal("missing preset content", err)
	}
	before, err := c.AgentPresets(ctx)
	if err != nil || !before.Writable || before.Custom || !before.matches("standard", true) || !before.matches("minimal", false) {
		t.Fatal("unexpected isolated registry", err)
	}
	create := func() string {
		t.Helper()
		id, err := c.Create(ctx, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(id, want string) {
		t.Helper()
		result, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
		if err != nil || obj(obj(result)["values"])["agentPreset"] != want {
			t.Fatal("unexpected session preset", want, err)
		}
	}
	first := create()
	after, err := c.SetDefaultAgentPreset(ctx, before.Revision, "minimal", false)
	if err != nil || !after.Custom || !after.matches("minimal", true) {
		t.Fatal("set", err)
	}
	if _, err = c.SetDefaultAgentPreset(ctx, before.Revision, "chat", false); !errors.Is(err, errSettingConflict) {
		t.Fatal("lost conflict", err)
	}
	second := create()
	check(first, "standard")
	check(second, "minimal")
	cleared, err := c.SetDefaultAgentPreset(ctx, after.Revision, "", true)
	if err != nil || cleared.Custom || !cleared.matches("standard", true) {
		t.Fatal("reset", err)
	}
	check(second, "minimal")
	check(create(), "standard")
}
