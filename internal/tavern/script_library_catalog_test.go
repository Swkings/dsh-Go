package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScriptCatalogScopes(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	if _, err := l.ImportGlobalScripts([]byte(`{"type":"folder","id":"tools","scripts":[{"type":"script","enabled":true,"id":"same","name":"Global","content":"// global"}]}`)); err != nil {
		t.Fatal(err)
	}
	card, err := l.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Card","first_mes":"Start","extensions":{
		"TavernHelper_scripts":[{"id":"legacy","content":"// old","enabled":true}],
		"tavern_helper":{"scripts":[
			{"enabled":true,"id":"same","name":"Character","content":"// character"},
			{"type":"folder","enabled":false,"scripts":[{"enabled":true,"id":"hidden","content":"// off"}]},
			{"children":[{"enabled":true,"id":"child","name":"Child","content":"// nested"}]},
			{"enabled":true,"content":"// missing"},
			{"enabled":true,"id":"dup","content":"// ambiguous"},{"enabled":false,"id":"dup"},
			{"enabled":true,"id":"blank","content":"  "},null
		]}
	}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := l.ImportPreset("Demo", []byte(`{"main_prompt":"ordinary","custom_include_headers":"not-to-copy","extensions":{
		"js":"not-to-copy","TavernHelper_scripts":[{"id":"same","enabled":true,"name":"Preset","info":"note","content":"// preset",
		"data":{"value":"not-to-copy"},"button":{"enabled":false,"buttons":[{},{"name":"Go"},{"name":"Skip","visible":false}]}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(l.dir, "presets", p.ID+".json")); err != nil || bytes.Contains(raw, []byte("not-to-copy")) || strings.Contains(p.Preview, "// preset") {
		t.Fatal("preset leaked non-catalog material", err)
	}
	chat, err := l.New(card.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetPrompts(card.ID, chat.ID, PromptChoice{PresetID: p.ID}); err != nil {
		t.Fatal(err)
	}
	fresh := &Library{dir: l.dir}
	out, err := fresh.ChatScripts(card.ID, chat.ID, "")
	if err != nil || len(out.Scripts) != 4 {
		t.Fatal(out, err)
	}
	for i, want := range []string{"Global", "Preset", "Character", "Child"} {
		if out.Scripts[i].Name != want || len(out.Scripts[i].Digest) != 64 {
			t.Fatal(out.Scripts[i])
		}
	}
	g, pr, c := out.Scripts[0], out.Scripts[1], out.Scripts[2]
	if g.Source != "global" || g.AssetID != "" || pr.Source != "preset" || pr.AssetID != p.ID || c.Source != "character" || c.AssetID != card.ID || g.Digest == pr.Digest || pr.Digest == c.Digest {
		t.Fatal(out)
	}
	if pr.Info != "note" || pr.ButtonsEnabled || !slices.Equal(pr.Buttons, []ScriptButton{{"Go", true}, {"Skip", false}}) {
		t.Fatal(pr)
	}
	if !slices.Equal(out.Issues, []ScriptIssue{{"character", "$[3].id", "missingScriptId"}, {"character", "$[4].id", "ambiguousName"}}) {
		t.Fatal(out.Issues)
	}
	if _, err = fresh.SetGlobalScriptEnabled("tools", false); err != nil {
		t.Fatal(err)
	}
	group, err := fresh.NewGroup(card.ID, "", Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{{CharacterID: card.ID, ModelRole: "main"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if out, err = fresh.ChatScripts(card.ID, group.ID, ""); err != nil || len(out.Scripts) != 0 {
		t.Fatal(out, err)
	}
	if out, err = fresh.ChatScripts(card.ID, group.ID, card.ID); err != nil || len(out.Scripts) != 2 || out.Scripts[0].Name != "Character" {
		t.Fatal(out, err)
	}
}

func TestScriptCatalogDigest(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Card"}`, "{}\n"+`{"mes":"A","swipes":["A","B"],"swipe_id":0}`)
	const raw = `{"type":"script","id":"one","enabled":true,"content":"// hi","button":{"buttons":[{"name":"Go"}]}}`
	if _, err := l.ImportGlobalScripts([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	digest := func() string {
		t.Helper()
		out, err := l.ChatScripts(card, id, "")
		if err != nil || len(out.Scripts) != 1 {
			t.Fatal(out, err)
		}
		return out.Scripts[0].Digest
	}
	before := digest()
	if before != digest() {
		t.Fatal("unstable digest")
	}
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	after := digest()
	if after == before {
		t.Fatal("branch selection did not invalidate digest")
	}
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = nodes[nodes.leaf()].putMacroState(fields{"variables": encoded(map[string]int{"count": 1})}); err != nil {
		t.Fatal(err)
	}
	if err = save(path+".tree", encoded(nodes)); err != nil {
		t.Fatal(err)
	}
	changed := digest()
	if after == changed {
		t.Fatal("variable change did not invalidate digest")
	}
	if err := l.DeleteGlobalScript("one"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ImportGlobalScripts([]byte(strings.Replace(raw, "Go", "Run", 1))); err != nil {
		t.Fatal(err)
	}
	if digest() == changed {
		t.Fatal("button change did not invalidate digest")
	}
}

func TestScriptCatalogBootstrap(t *testing.T) {
	raw, err := os.ReadFile(fixtureDir + "spreset/bootstrap.js")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	variant := strings.NewReplacer("'", "\"", "\n", "\r\n", "jnai2d9kgnbs6xzx5c.com", "starowo.github.io").Replace(source)
	if !nativeSPresetLoader(source) || !nativeSPresetLoader(variant) || nativeSPresetLoader(source+"\nother();") || nativeSPresetLoader(string(encoded(source))) {
		t.Fatal("bootstrap identity")
	}
	l, card, id := directorLibrary(t, `{"name":"Card","extensions":{"tavern_helper":{"scripts":[]},"TavernHelper_scripts":[{"id":"legacy","enabled":true,"content":"// old"}]}}`, "")
	if _, err := l.ImportGlobalScripts(encoded(scriptRow{"type": "script", "id": "loader", "enabled": true, "content": source})); err != nil {
		t.Fatal(err)
	}
	out, err := l.ChatScripts(card, id, "")
	if err != nil || len(out.Scripts) != 0 || len(out.Issues) != 1 || out.Issues[0].Code != "nativeRuntimeSkipped" {
		t.Fatal(out, err)
	}
	fixtureFile(t, filepath.Join(l.dir, card, ".regex"), encoded(regexProfile{External: true}))
	if out, err = l.ChatScripts(card, id, ""); err != nil || len(out.Scripts) != 1 || out.Scripts[0].ID != "loader" {
		t.Fatal(out, err)
	}
}

func TestScriptCatalogLegacyPreset(t *testing.T) {
	src := legacyPromptFixture(t)
	fixtureSQL(t, src, `UPDATE presets SET raw_json='{"extensions":{"tavern_helper":{"scripts":[{"id":"legacy","content":"// SQL","enabled":true}]}}}' WHERE id='two';`)
	l := &Library{dir: t.TempDir()}
	p, err := l.Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	out, err := l.ChatScripts(legacyID("card", "card"), legacyID("chat", "story"), "")
	if err != nil || len(out.Scripts) != 1 || out.Scripts[0].Content != "// SQL" || out.Scripts[0].AssetID != legacyID("preset", "two") {
		t.Fatal(out, err)
	}
}
