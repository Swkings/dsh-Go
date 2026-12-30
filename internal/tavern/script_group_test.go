package tavern

import (
	"errors"
	"testing"
)

func TestGroupScriptPanel(t *testing.T) {
	ctx := t.Context()
	g, host, chat := groupTurnFixture(t, "manual")
	defer g.Close()
	key := addScript(t, g, host, chat.ID, `
		let count = 0
		eventOnButton("Save", () => replaceVariables({count: ++count}))
	`)
	panel, err := g.StartScriptPanel(ctx, host, chat.ID, key.digest, "group")
	if err != nil || panel.Receipt == "" {
		t.Fatal("opening global script in group", err)
	}
	for _, want := range []string{"1", "2"} {
		panel, err = g.PressScriptPanel(ctx, "group", panel.Receipt, "Save")
		if err != nil || !panel.Result.Changed || savedLocal(t, g, host, chat.ID).get("count") != want {
			t.Fatal("group panel lost closure or branch", err)
		}
	}
	chat.Group.Members[0].Muted = true
	if _, err := g.SetGroup(host, chat.ID, *chat.Group); err != nil {
		t.Fatal(err)
	}
	if _, err := g.PressScriptPanel(ctx, "group", panel.Receipt, "Save"); !errors.Is(err, errScriptStale) || g.panel != nil {
		t.Fatal("panel survived a roster change", err)
	}
	catalog, err := g.ChatScripts(host, chat.ID, "")
	if err != nil || len(catalog.Scripts) != 1 {
		t.Fatal("missing group catalog", err)
	}
	addBound(t, g, PackTarget{Kind: "global"}, directorEveryPack(t, g, "guard", `{"director":{"secretSlots":{}}}`))
	if _, err := g.StartScriptPanel(ctx, host, chat.ID, catalog.Scripts[0].Digest, "new"); !errors.Is(err, errScriptProtected) {
		t.Fatal("ignored group protection", err)
	}
}
