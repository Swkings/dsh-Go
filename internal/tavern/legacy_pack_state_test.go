package tavern

import (
	"bytes"
	"fmt"
	"maps"
	"testing"
)

// Same required integer root as gameplay_state_engine_test.dart. The
// schema's default must not repair missing fields in a historical value.
func legacyStateArchive(t *testing.T, version string) []byte {
	t.Helper()
	manifest := fmt.Sprintf(`{"formatVersion":1,"packId":"count","packVersion":%q,
		"schemaPatches":[{"path":"","node":{"type":"object","required":["n"],
		"properties":{"n":{"type":"integer","default":1,"description":"private-hint"}}}}]}`, version)
	return packCodecZIP(t, packCodecFile{packRoot, manifest})
}

func legacyStateFixture(t *testing.T, raw []byte, change func(storyObject)) (string, string) {
	t.Helper()
	p, err := decodePack(raw)
	if err != nil {
		t.Fatal(err)
	}
	x, _ := legacyConfigExample()
	x["hostCharacterId"], x["chatId"] = "card", "story"
	x["cards"] = storyObject{"card": storyObject{"present": true, "extensionsPresent": false, "extensions": nil}}
	scopes := packRows(x["bindings"].(storyObject)["scopes"])
	scopes[1]["targetId"], scopes[2]["targetId"] = "card", "story"
	row := packRows(scopes[1]["bindings"])[0]
	row["sourceMap"], row["digest"], row["bindingRevision"], row["onceEpoch"] = []any{}, p.digest, 1, 1
	sources := packRows(x["sources"])
	sources[0]["characterId"], sources[0]["raw"], sources[0]["rawPresent"] = "card", nil, false
	maps.Copy(sources[1], storyObject{"targetId": "card", "digest": p.digest, "inspection": storyObject{},
		"raw": nil, "rawPresent": false, "schemaPatches": p.manifest["schemaPatches"]})
	owner := packRows(x["fieldSources"])[0]["winner"].(storyObject)
	owner["targetId"] = "card"
	x["fieldSources"] = []any{storyObject{"path": "/state/schema", "winner": owner, "sourcePath": "/schemaPatches/0/node", "shadowed": []any{}}}
	x["effective"] = storyObject{"state": storyObject{"schema": storyCopy(packRows(p.manifest["schemaPatches"])[0]["node"])}}
	facts := legacyConfigFacts(x)
	facts["/story"]["present"], facts["/story"]["executable"], facts["/references"]["present"] = false, false, false
	facts["/story"]["source"] = storyObject{"kind": "card", "characterId": "card"}
	facts["/state"]["present"], facts["/state"]["executable"] = true, true
	for _, path := range []string{"/director/every", "/tools", "/components/custom", "/dice/skills"} {
		x["definitions"] = append(x["definitions"].([]any), storyObject{"path": path, "present": false, "issues": []any{}})
	}
	if change != nil {
		change(x)
	}
	id := fmt.Sprintf("%x", legacyConfigDigest(storyCopy(x).(storyObject)))
	vector := storyObject{"v": 1, "identity": x, "sources": x["sources"]}
	defs := storyObject{"v": 1}
	for _, key := range []string{"effective", "definitions", "fieldSources", "conflicts"} {
		defs[key] = x[key]
	}
	source := legacyV5(t)
	fixtureSQL(t, source, packSchema+packBindingSchema+fmt.Sprintf(`
		INSERT INTO gameplay_packs VALUES('p','count');
		INSERT INTO gameplay_pack_versions VALUES('p','one',CAST(X'%x' AS TEXT),'%s',X'%x','{}',1,0);
		INSERT INTO gameplay_scopes VALUES('character','card',1);
		INSERT INTO gameplay_bindings VALUES('b','character','card',1,'p','one',1,0,0,1,'{}','{}');
		CREATE TABLE gameplay_effective_configs(config_id TEXT PRIMARY KEY,source_vector_json TEXT,
			effective_definitions_json TEXT,source_map_json TEXT);
		INSERT INTO gameplay_effective_configs VALUES('%s',CAST(X'%x' AS TEXT),CAST(X'%x' AS TEXT),'[]');
		INSERT INTO node_states(node_id,full_json) VALUES
			('root','{"dshgoPackDefinitionConfigId":"%s","messageVariables":{"dshgo":{"n":7}}}'),
			('a','{"dshgoPackDefinitionConfigId":"%s","messageVariables":{"dshgo":{}}}');
		INSERT INTO node_states(node_id,delta_json) VALUES ('a1','[]'),('b','[]'),('b1','[]');
		UPDATE nodes SET extra='{"dshgo":{"stateEffects":[{"type":"notice","text":"private-effect"}]}}' WHERE id='b1';`,
		p.manifestRaw, p.digest, raw, id, encoded(vector), encoded(defs), id, id))
	return source, id
}

func TestLegacyPackStateAdoption(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	raw := legacyStateArchive(t, "one")
	installed, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	source, id := legacyStateFixture(t, raw, nil)
	p, err := l.Preview(t.Context(), source)
	if err != nil || p.Bindings != 1 || p.EnabledBindings != 1 {
		t.Fatal("missing binding", err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, chat := legacyID("card", "card"), legacyID("chat", "story")
	check := func(writable bool) StateSnapshot {
		t.Helper()
		v := stateRead(t, l, card, chat)
		if v.Writable != writable || v.CanAutomate != writable || !stateEqual(v.Values, storyObject{"n": 7}) ||
			bytes.Contains(encoded(v), []byte("private-")) || len(v.Effects) != 0 {
			t.Fatal("archived state lost, exposed or incorrectly admitted", writable)
		}
		return v
	}
	check(false)
	path, err := l.path(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	s := doc[0].PackStates[id]
	if s.LegacyVersion != "one" || len(s.Bindings) != 1 || s.Bindings[0].InstalledPackID != installed.Version.Ref.InstalledPackID {
		t.Fatal("wrong remapped identity")
	}
	missing := 0
	for i, n := range doc {
		if stateEqual(storyJSON(n.macroState()["messageVariables"]), storyObject{"dshgo": storyObject{}}) {
			missing++
			if _, ok := doc.savedPackState(i); ok {
				t.Fatal("valid sibling authorized a missing required field")
			}
		}
	}
	if missing != 2 {
		t.Fatal("lost the incomplete branch")
	}
	leaf := doc.leaf()
	for _, key := range []string{eventKey, storyKey, packRuntimeKey, "dshgoStateRuntime", "dshgoSecretRuntime"} {
		saved := doc.storyState(leaf)
		saved[key] = encoded(storyObject{})
		row := doc[leaf].Row["extra"]
		if err := doc[leaf].putMacroState(saved); err != nil {
			t.Fatal(err)
		}
		if _, ok := doc.savedPackState(leaf); ok {
			t.Fatal("unexpected runtime accepted", key)
		}
		doc[leaf].Row["extra"] = row
	}
	s.LegacyVersion = "two"
	doc[0].PackStates[id] = s
	if _, ok := doc.savedPackState(leaf); ok {
		t.Fatal("altered private snapshot trusted")
	}
	out, err := l.Export(card, chat)
	if err != nil || bytes.Contains(out, []byte("private-hint")) || bytes.Contains(out, []byte(s.LegacyCheck)) {
		t.Fatal("exported private projection", err)
	}
	portable, err := parseTree(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := portable.savedPackState(portable.leaf()); ok {
		t.Fatal("trusted portable reference")
	}
	on := true
	target := PackTarget{Kind: "character", CardID: card}
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: "b", Enabled: &on})
	check(true)
	if _, err = l.ImportPack(t.Context(), legacyStateArchive(t, "two")); err != nil {
		t.Fatal(err)
	}
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: "b", PackVersion: "two"})
	check(false)
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: "b", PackVersion: "one"})
	v := check(true)
	edit, err := l.SetStateValue(card, chat, v.Revision, "/n", "8")
	if err != nil || !edit.Applied || !stateEqual(edit.Snapshot.Values, storyObject{"n": 8}) {
		t.Fatal("failed native adoption", err)
	}
	doc, err = readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	if cur, ok := doc.savedPackState(doc.leaf()); !ok || cur == nil || cur.id == id || cur.snapshot.LegacyCheck != "" {
		t.Fatal("local edit kept legacy authority")
	}
}

func TestLegacyPackStateDisabledBinding(t *testing.T) {
	// Both rows point at the same archive. Only the original active binding
	// can adopt the saved value, and the disabled row still needs evidence.
	for _, change := range []string{"none", "order", "enabled", "revision", "declaration", "owner", "ledger"} {
		t.Run(change, func(t *testing.T) {
			dir, _ := legacyStateFixture(t, legacyStateArchive(t, "one"), func(x storyObject) {
				scope := packRows(x["bindings"].(storyObject)["scopes"])[1]
				binding := maps.Clone(packRows(scope["bindings"])[0])
				source := maps.Clone(packRows(x["sources"])[1])
				for _, row := range []storyObject{binding, source} {
					row["bindingId"], row["enabled"] = "off", false
				}
				scope["bindings"] = append(scope["bindings"].([]any), binding)
				x["sources"] = append(x["sources"].([]any), source)
				switch change {
				case "revision":
					binding["bindingRevision"] = 2
				case "declaration":
					source["schemaPatches"] = []any{}
				case "owner":
					packRows(x["fieldSources"])[0]["winner"].(storyObject)["bindingId"] = "off"
				}
			})
			fixtureSQL(t, dir, `INSERT INTO gameplay_bindings VALUES('off','character','card',1,'p','one',0,0,1,1,'{}','{}')`)
			switch change {
			case "order":
				fixtureSQL(t, dir, `UPDATE gameplay_bindings SET sort_order=2 WHERE binding_id='b'`)
			case "enabled":
				fixtureSQL(t, dir, `UPDATE gameplay_bindings SET enabled=1 WHERE binding_id='off'`)
			case "ledger":
				fixtureSQL(t, dir, `UPDATE node_states SET full_json=json_set(full_json,'$.dshgoPackRuntime',
					json('{"v":1,"bindings":{"off":{"installedPackId":"p","onceEpoch":1,"rules":["unknown"]}}}')) WHERE node_id='root'`)
			}
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			p, err := l.Preview(t.Context(), dir)
			if err != nil || p.Bindings != 2 {
				t.Fatal("missing source bindings", err)
			}
			if err := l.ConfirmMigration(t.Context(), p.ID, true); err != nil {
				t.Fatal(err)
			}
			card, chat := legacyID("card", "card"), legacyID("chat", "story")
			v := stateRead(t, l, card, chat)
			if change != "none" {
				if v.Writable || v.CanAutomate || v.ValueExists {
					t.Fatal("unverified source admitted")
				}
				return
			}
			if !v.Writable || !v.CanAutomate || !stateEqual(v.Values, storyObject{"n": 7}) {
				t.Fatal("disabled sibling prevented adoption")
			}
			target := PackTarget{Kind: "character", CardID: card}
			off, on := false, true
			editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: "b", Enabled: &off})
			editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: "off", Enabled: &on})
			if v = stateRead(t, l, card, chat); v.Writable || v.CanAutomate || !stateEqual(v.Values, storyObject{"n": 7}) {
				t.Fatal("disabled sibling borrowed the original binding's authority")
			}
		})
	}
}

func TestLegacyPackStateSourceMismatch(t *testing.T) {
	for name, change := range map[string]func(storyObject){
		"epoch": func(x storyObject) {
			scopes := packRows(x["bindings"].(storyObject)["scopes"])
			packRows(scopes[1]["bindings"])[0]["onceEpoch"] = 2
		},
		"patch": func(x storyObject) {
			packRows(packRows(x["sources"])[1]["schemaPatches"])[0]["node"] = storyObject{"type": "object"}
		},
		"effective": func(x storyObject) {
			x["effective"] = storyObject{"state": storyObject{"schema": storyObject{"type": "object"}}}
		},
		"event":  func(x storyObject) { legacyConfigFacts(x)["/director/eventRules"]["present"] = true },
		"secret": func(x storyObject) { legacyConfigFacts(x)["/director/secretSlots"]["present"] = true },
		"owner":  func(x storyObject) { packRows(x["fieldSources"])[0]["sourcePath"] = "/state/schema" },
	} {
		t.Run(name, func(t *testing.T) {
			source, _ := legacyStateFixture(t, legacyStateArchive(t, "one"), change)
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			p, err := l.Preview(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			if err = l.ConfirmMigration(t.Context(), p.ID, true); err != nil {
				t.Fatal(err)
			}
			v := stateRead(t, l, legacyID("card", "card"), legacyID("chat", "story"))
			if v.Writable || v.CanAutomate || v.ValueExists || !bytes.Contains(encoded(v.Issues), []byte("gameplay_state_unavailable")) {
				t.Fatal("unverified source restored")
			}
		})
	}
}
