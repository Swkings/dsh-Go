package tavern

import "testing"

func TestScriptVariableEventBranch(t *testing.T) {
	const history = `{"chat_metadata":{"variables":{"name":"Guest","old":1}}}
{"name":"Guide","mes":"left","swipes":["left","right"],"swipe_id":0}`
	l, card, id := directorLibrary(t, `{"name":"Guide"}`, history)
	key := addScript(t, l, card, id, `
		eventOnce("choice", async value => {
			await insertVariables({name:"default",count:1})
			await insertOrAssignVariables({choice:value})
			const {variables} = await deleteVariable("old")
			await triggerSlash("/setinput " + variables.name + " " + variables.choice)
			updateVariablesWith(async v => {
				for (let i = 0; i < 10; i++) await Promise.resolve()
				v.count++
			})
		})
		eventOnButton("Save", () => eventEmitAndWait("choice",getChatMessages(-1)[0].message))
	`)
	got, err := l.RunScript(t.Context(), card, id, key.digest, "Save")
	if err != nil || !got.Changed || got.Input == nil || *got.Input != "Guest left" {
		t.Fatal("button event", err)
	}
	fresh := &Library{dir: l.dir}
	v := savedLocal(t, fresh, card, id)
	if _, hasOld := v["old"]; hasOld || v.get("count") != "2" || v.get("choice") != "left" {
		t.Fatal("merged chat variables missing")
	}
	if _, err = fresh.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	if v = savedLocal(t, fresh, card, id); v.get("choice") != "" || v.get("count") != "" {
		t.Fatal("choice wrote to another branch")
	}
}
