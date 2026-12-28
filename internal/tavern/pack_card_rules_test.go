package tavern

import (
	"bytes"
	"testing"
)

const exportRuleHost = `{"spec":"chara_card_v3","spec_version":"3.0","data":{
 "name":"Harbour","first_mes":"Welcome","character_book":{"entries":[{"id":"host","content":"original"}]},
 "extensions":{"vendor":9007199254740993,"regex_scripts":[{"id":"existing","findRegex":"a","replaceString":"b","placement":[1]}],
 "dshgo":{"v":1,"director":{"every":1,"eventRules":{"v":1,"rules":[{"id":"watch","name":"signal","when":false,"do":[]}]}},
 "state":{"schema":{"type":"object","properties":{"count":{"type":"integer"}}},"init":{"count":1},
 "rules":[{"id":"load","when":false,"do":[]}]}}
}}}`

// The original host and pack intentionally reuse rule, handler and event names.
func exportRulesFixture(t *testing.T, pic []byte) []byte {
	t.Helper()
	p, err := decodePack(exportFixture(t, pic))
	if err != nil {
		t.Fatal(err)
	}
	delete(p.files, packRoot)
	p.manifest["schemaPatches"] = []any{authorObject(`{"path":"/cargo","node":{"type":"integer","default":2,"x-dsh-by":["rules"]}}`)}
	own := p.manifest["dshgo"].(storyObject)
	own["state"] = authorObject(`{"rules":[{"id":"load","when":true,"once":true,"do":[
	 {"type":"state","ops":[{"op":"add","path":"/cargo","value":3,"why":"load"}]},
	 {"type":"event","name":"placeholder","data":null}]}]}`)
	own["director"].(storyObject)["eventRules"] = authorObject(`{"v":1,"rules":[{"id":"watch","name":"signal","when":true,"once":true,
	 "do":[{"type":"notice","text":"arrived"},{"type":"event","name":"to-host","data":null}]}]}`)
	p.manifest["references"] = append([]any{
		authorObject(`{"pointer":"/state/rules/0/do/1/name","kind":"event","source":"self","localId":"signal"}`),
		authorObject(`{"pointer":"/director/eventRules/rules/0/do/1/name","kind":"event","source":"card","localId":"signal"}`),
	}, p.manifest["references"].([]any)...)
	raw, err := encodePack(p.manifest, p.files)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPackCardRuleReimport(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(exportRuleHost))
	if err != nil {
		t.Fatal(err)
	}
	history := authorObject(`{"mes":"private-conversation","extra":{"dshgo":{"tavernState":{
	"messageVariables":{"dshgo":{"count":932,"cargo":754}},"dshgoPackDefinitionConfigId":"private-config",
	"dshgoStateRuntime":{"version":1,"firedRules":["id:load"]},
	"dshgoPackRuntime":{"v":1,"bindings":{}},"dshgoDirectorEventRuntime":{"firedHandlers":["watch"]}}}}}`)
	room, err := l.New(card.ID, "", "{}\n"+string(encoded(history)))
	if err != nil {
		t.Fatal(err)
	}
	_, pic := draftMediaFixture(t, exportRuleHost)
	version, err := l.ImportPack(t.Context(), exportRulesFixture(t, pic))
	if err != nil {
		t.Fatal(err)
	}
	binding := addBound(t, l, PackTarget{Kind: "chat", CardID: card.ID, ChatID: room.ID}, version.Version)
	req := exportSelection(t, l, card.ID, room.ID)
	p, err := l.PreviewPackCard(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private-", "dshgoPack", "dshgoDirectorEventRuntime", "dshgoStateRuntime", "executionSource", "hidden-", binding, room.ID, card.ID, "placeholder", "to-host"} {
		if bytes.Contains(raw, []byte(private)) || bytes.Contains(encoded(p), []byte(private)) {
			t.Fatal("projection leaked source or branch data")
		}
	}
	fresh := &Library{dir: t.TempDir()}
	t.Cleanup(fresh.Close)
	reloaded, err := fresh.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := fresh.New(reloaded.ID, "User", "")
	if err != nil {
		t.Fatal(err)
	}
	panel, err := fresh.Director(reloaded.ID, chat.ID)
	if err != nil || panel.Enabled || panel.Events["handlers"] != 2 || panel.Events["fired"] != 0 || panel.PackStateEventsEnabled || panel.PackPromptsEnabled {
		t.Fatal("standalone handlers or new authority incorrect", err)
	}
	before := stateRead(t, fresh, reloaded.ID, chat.ID)
	if !stateEqual(before.Values, storyObject{"count": 1, "cargo": 2}) {
		t.Fatal("imported branch value instead of definition")
	}
	denied, err := fresh.SetStateValue(reloaded.ID, chat.ID, before.Revision, "/cargo", "9")
	if err != nil || denied.Applied {
		t.Fatal("schema writer restriction lost", err)
	}
	for _, n := range []string{"2", "3"} {
		edit, err := fresh.SetStateValue(reloaded.ID, chat.ID, before.Revision, "/count", n)
		if err != nil || !edit.Applied || !stateEqual(edit.Snapshot.Values.(storyObject)["cargo"], 5) {
			t.Fatal("ordinary once rule changed", err)
		}
		before = edit.Snapshot
	}
}

func bindRuleExport(t *testing.T, l *Library, id, fields string) string {
	t.Helper()
	doc := authorObject(`{"formatVersion":1,"packId":"` + id + `","packVersion":"1",` + fields + `}`)
	raw, err := encodePack(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return addBound(t, l, PackTarget{Kind: "global"}, v.Version)
}

func TestPackCardForwardEventAlias(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(exportRuleHost))
	if err != nil {
		t.Fatal(err)
	}
	const fields = `"dshgo":{"state":{"rules":[{"id":"load","when":true,"do":[{"type":"event","name":"signal","data":null}]}]},
	 "director":{"eventRules":{"v":1,"rules":[{"id":"watch","name":"signal","when":true,"do":[{"type":"notice","text":"ok"}]}]}}}`
	first := bindRuleExport(t, l, "from", fields+`,"references":[{"kind":"event","source":"receiver","pointer":"/state/rules/0/do/0/name","localId":"signal"}]`)
	second := bindRuleExport(t, l, "receiver", fields)
	if _, err := l.PackCardSources(card.ID, ""); err != errPackCardUnsupported {
		t.Fatal("fell back to an unrelated name", err)
	}
	editBound(t, l, PackTarget{Kind: "global"}, PackEdit{Kind: "setAliases", BindingID: first, Aliases: map[string]string{"receiver": second}})
	s, err := l.PackCardSources(card.ID, "")
	if err != nil || s.Definitions != 2 || len(s.Offers) != 0 {
		t.Fatal("missing declaration-only export", err)
	}
	req := PackCardRequest{CardID: card.ID, SourceID: s.SourceID}
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Definitions != 2 {
		t.Fatal(err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := stateLookup(authorObject(string(raw)), []string{"data", "extensions", "dshgo"})
	rules, _ := stateLookup(doc, []string{"state", "rules"})
	events, _ := stateLookup(doc, []string{"director", "eventRules", "rules"})
	r, h := packRows(rules), packRows(events)
	if len(r) != 3 || len(h) != 3 || r[0]["id"] != "load" || h[0]["name"] != "signal" || h[0]["id"] != "watch" ||
		r[1]["id"] == r[2]["id"] || h[1]["name"] == h[2]["name"] || h[1]["id"] == h[2]["id"] ||
		packRows(r[1]["do"])[0]["name"] != h[2]["name"] || packRows(r[2]["do"])[0]["name"] != h[2]["name"] {
		t.Fatal("event reference or binding-local identity changed")
	}
}

func TestPackCardBlockedRuleExports(t *testing.T) {
	for label, fields := range map[string]string{
		"secret":                 `"dshgo":{"director":{"secretSlots":[]}}`,
		"hidden":                 `"schemaPatches":[{"path":"/count","node":{"type":"integer","x-dsh-hidden":true}}]`,
		"private-init":           `"dshgo":{"state":{"init":{"undeclared":"private"}}}`,
		"unused-private-default": `"schemaPatches":[{"path":"","node":{"type":"object","default":{"undeclared":"private"},"properties":{"count":{"type":"integer"}}}}]`,
		"missing-id":             `"dshgo":{"state":{"rules":[{"when":true,"do":[]}]}}`,
		"duplicates":             `"dshgo":{"state":{"rules":[{"id":"q","when":true,"do":[]},{"id":"q","when":true,"do":[]}]}}`,
		"broken-parent":          `"schemaPatches":[{"path":"/missing/deep","node":{"type":"integer"}}]`,
		"missing-handler":        `"dshgo":{"director":{"eventRules":{"v":1,"rules":[{"name":"x","when":true,"do":[]}]}}}`,
		"prompt-grant":           `"dshgo":{"director":{"eventRules":{"v":1,"rules":[{"id":"q","name":"x","when":true,"do":[{"type":"prompt","text":"prompt"}]}]}}}`,
		"state-grant":            `"dshgo":{"director":{"eventRules":{"v":1,"rules":[{"id":"q","name":"x","when":true,"do":[{"type":"state","ops":[]}]}]}}}`,
	} {
		t.Run(label, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			card, err := l.Import([]byte(exportRuleHost))
			if err != nil {
				t.Fatal(err)
			}
			bindRuleExport(t, l, label, fields)
			if _, err := l.PackCardSources(card.ID, ""); err != errPackCardUnsupported {
				t.Fatal("unverifiable declaration accepted", err)
			}
		})
	}
}

func TestPackCardStateRoot(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Keeper"}}`))
	if err != nil {
		t.Fatal(err)
	}
	bindRuleExport(t, l, "low", `"schemaPatches":[{"path":"","node":{"type":"object","properties":{"superseded":{"type":"integer"}}}}]`)
	if _, err := l.PackCardSources(card.ID, ""); err != errPackCardUnsupported {
		t.Fatal("invented missing declaration carrier", err)
	}
	bindRuleExport(t, l, "high", `"schemaPatches":[{"path":"","node":{"type":"object","properties":{"dock":{"type":"integer","default":4}}}}],
	"dshgo":{"state":{"rules":[{"id":"ship","once":true,"when":true,"do":[{"type":"notice","text":"arrive"}]}]}}`)
	s, err := l.PackCardSources(card.ID, "")
	if err != nil || s.Definitions != 1 {
		t.Fatal("shadowed schema still contributed", err)
	}
	req := PackCardRequest{CardID: card.ID, SourceID: s.SourceID}
	p, err := l.PreviewPackCard(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil || bytes.Contains(raw, []byte("superseded")) || !bytes.Contains(raw, []byte("dock")) {
		t.Fatal("wrong schema root", err)
	}
}
