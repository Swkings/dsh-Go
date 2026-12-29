package tavern

import (
	"errors"
	"slices"
	"testing"
)

func TestScriptButtonsOwner(t *testing.T) {
	// The active card and global library have the same script ID. The helper
	// must see its own list even when passed that ID explicitly.
	const source = `
		const name = getScriptName()
		if (getScriptId() !== "7" || TavernHelper.getIframeName() !== "TH-script--" + name + "--7") throw Error()
		if (typeof frameElement !== "undefined" || typeof document !== "undefined" ||
			typeof getScriptData !== "undefined" || typeof replaceScriptButtons !== "undefined" ||
			TavernHelper.appendInexistentScriptButtons || TavernHelper.updateScriptButtonsWith) throw Error()
		let refused = false
		try { getScriptButtons("other") } catch (_) { refused = true }
		if (!refused) throw Error()
		const copy = getScriptButtons()
		copy[0].name = "wrong"
		copy[1].visible = true
		copy.push({name:"extra", visible:true})
		const expected = [{name,visible:true}, {name:"hidden",visible:false}, {name:"",visible:true}]
		for (const id of [undefined, null, 7, getScriptId()]) {
			if (JSON.stringify(TavernHelper.getScriptButtons(id)) !== JSON.stringify(expected)) throw Error()
		}
		await triggerSlash("/echo " + name)
		eventOnButton("hidden", () => { throw Error() })
		eventOnButton("", () => { throw Error() })
		eventOnButton("extra", () => { throw Error() })
		eventOnButton(name, () => triggerSlash("/echo " + getScriptButtons()[0].name))
	`
	script := func(name string, enabled bool) scriptRow {
		return scriptRow{"id": "7", "name": name, "type": "script", "enabled": true, "content": source,
			"data": scriptRow{"private": true},
			"button": scriptRow{"enabled": enabled, "buttons": []scriptRow{
				{"name": name, "private": true}, {"name": "hidden", "visible": false}, {"name": ""},
			}},
		}
	}
	raw := encoded(scriptRow{"name": "Guide", "extensions": scriptRow{
		"tavern_helper": scriptRow{"scripts": []scriptRow{script("card", true)}},
	}})
	l, card, id := directorLibrary(t, string(raw), "")
	other := scriptRow{"id": "other", "type": "script", "enabled": true, "content": "if (getScriptButtons().length) throw Error()"}
	if _, err := l.ImportGlobalScripts(encoded([]scriptRow{script("global", false), other})); err != nil {
		t.Fatal(err)
	}
	catalog, err := l.ChatScripts(card, id, "")
	if err != nil || len(catalog.Scripts) != 3 {
		t.Fatal("missing scripts", err)
	}
	ctx := t.Context()
	global, owner := catalog.Scripts[0].Digest, catalog.Scripts[2].Digest
	if _, err := l.RunScript(ctx, card, id, catalog.Scripts[1].Digest, ""); err != nil {
		t.Fatal("script without buttons", err)
	}
	if v, err := l.RunScript(ctx, card, id, global, ""); err != nil || !slices.Equal(v.Echoes, []string{"global"}) {
		t.Fatal("disabled button group lost its metadata", err)
	}
	if _, err := l.RunScript(ctx, card, id, global, "global"); !errors.Is(err, errScriptStale) {
		t.Fatal("disabled button accepted", err)
	}
	if _, err := l.StartScriptPanel(ctx, card, id, global, "disabled"); !errors.Is(err, errScriptStale) {
		t.Fatal("disabled controls opened", err)
	}
	if v, err := l.RunScript(ctx, card, id, owner, "card"); err != nil || !slices.Equal(v.Echoes, []string{"card", "card"}) {
		t.Fatal("one-shot owner metadata", err)
	}
	v, err := l.StartScriptPanel(ctx, card, id, owner, "active")
	if err != nil || !slices.Equal(v.Buttons, []ScriptButton{{"card", true}}) {
		t.Fatal("script changed controls", err)
	}
	defer l.CloseScriptPanel("active")
	for _, button := range []string{"", "hidden", "extra", "global"} {
		if _, err := l.PressScriptPanel(ctx, "active", v.Receipt, button); !errors.Is(err, errScriptStale) {
			t.Fatal("non-actionable button accepted", err)
		}
	}
	v, err = l.PressScriptPanel(ctx, "active", v.Receipt, "card")
	if err != nil || !slices.Equal(v.Result.Echoes, []string{"card"}) {
		t.Fatal("panel did not keep the owner's list", err)
	}
}
