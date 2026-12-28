package tavern

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

func TestLegacyPackConfigDigest(t *testing.T) {
	raw := `{"\ue000":"<>&\u2028","𐀀":true,"a":[1,1.0,-0.0,9007199254740993,1.25,1e-7,0.000001,1e+21]}`
	// Dart sorts UTF-16 code units and keeps the decimal point on doubles.
	canonical := `{"a":[1,1.0,-0.0,9007199254740993,1.25,1e-7,0.000001,1e+21],"𐀀":true,"` + "\ue000" + `":"<>&` + "\u2028" + `"}`
	if legacyConfigDigest(storyJSON([]byte(raw)).(storyObject)) != sha256.Sum256([]byte(canonical)) {
		t.Fatal("Dart configuration digest changed")
	}
}

func legacyConfigExample() (storyObject, []any) {
	host := storyObject{"v": 1, "story": storyObject{"outline": "private-shadowed"}}
	card := storyObject{"kind": "card", "characterId": "c", "roles": []any{"host"}, "rawPresent": true, "raw": host}
	extensions := storyObject{"dshgo": host, "other": "private-extension"}
	book := storyObject{"kind": "lorebook", "resourceLocalId": "world", "stableId": "book"}
	entry := storyObject{"kind": "lorebook", "resourceLocalId": "world", "entryLocalId": "a/b~", "stableId": "entry",
		"wiPolicyEpoch": 1, "wiPolicy": storyObject{"sticky": 2}}
	mapping := []any{maps.Clone(book), maps.Clone(entry)}
	for _, row := range mapping {
		row.(storyObject)["bindingId"] = "b"
	}
	ref := storyObject{"installedPackId": "p", "packVersion": "one"}
	binding := storyObject{"bindingId": "b", "packRef": ref, "enabled": true, "removed": false, "versionRemoved": false,
		"available": true, "aliases": storyObject{}, "digest": "private-digest", "sourceMap": []any{book, entry}}
	scopes := []any{
		storyObject{"scope": "global", "targetId": nil, "bindings": []any{}},
		storyObject{"scope": "character", "targetId": "c", "bindings": []any{binding}},
		storyObject{"scope": "chat", "targetId": "room", "bindings": []any{}},
	}
	owner := storyObject{"kind": "pack", "scope": "character", "targetId": "c", "bindingId": "b", "packRef": ref}
	source := maps.Clone(owner)
	story := storyObject{"acts": []any{storyObject{"id": "dock"}}, "tension": []any{json.Number("1.0")}}
	maps.Copy(source, storyObject{"roles": []any{"definition"}, "enabled": true, "available": true, "removed": false,
		"aliases": storyObject{}, "digest": "private-digest", "rawPresent": true, "raw": storyObject{"v": 1, "story": story}})
	facts := []any{
		storyObject{"path": "/story", "present": true, "executable": true, "source": owner, "issues": []any{}},
		storyObject{"path": "/state", "present": false, "compositionEligible": true, "rules": []any{}, "issues": []any{}},
		storyObject{"path": "/director/eventRules", "present": false, "compositionEligible": true, "registries": []any{}, "issues": []any{}},
		storyObject{"path": "/director/secretSlots", "present": false, "issues": []any{}},
		storyObject{"path": "/references", "items": []any{}, "issues": []any{}},
	}
	return storyObject{
		"v": 1, "hostCharacterId": "c", "chatId": "room", "isGroup": false, "rosterCharacterIds": []any{},
		"cards":    storyObject{"c": storyObject{"present": true, "extensionsPresent": true, "extensions": extensions}},
		"bindings": storyObject{"scopes": scopes}, "sources": []any{card, source}, "effective": storyObject{"story": story},
		"definitions": facts, "fieldSources": []any{storyObject{"path": "/story", "sourcePath": "/story", "winner": owner}},
		"conflicts": []any{},
	}, mapping
}

func TestLegacyPackConfigRead(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	identity, mapping := legacyConfigExample()
	sum := legacyConfigDigest(storyCopy(identity).(storyObject))
	id := hex.EncodeToString(sum[:])
	chat := oldChat{id: "room", character: "c"}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(ref string, target oldChat, group bool) {
		t.Helper()
		got, ok, err := readLegacyPackConfig(t.Context(), db, ref, target, group)
		if err != nil || ok || got.Story != nil || got.Sources != [32]byte{} {
			t.Fatal("unverified history was not left unresolved", err)
		}
	}
	reject(id, chat, false)
	exec(`CREATE TABLE gameplay_effective_configs(config_id TEXT PRIMARY KEY,source_vector_json TEXT,
		effective_definitions_json TEXT,source_map_json TEXT)`)
	reject(id, chat, false)
	vector := storyObject{"v": 1, "identity": identity, "sources": identity["sources"]}
	definitions := storyObject{"v": 1}
	for _, key := range []string{"effective", "definitions", "fieldSources", "conflicts"} {
		definitions[key] = identity[key]
	}
	exec("INSERT INTO gameplay_effective_configs VALUES(?,?,?,?)", id, string(encoded(vector)), string(encoded(definitions)), string(encoded(mapping)))
	got, ok, err := readLegacyPackConfig(t.Context(), db, id, chat, false)
	if err != nil || !ok || got.Sources != sum || !bytes.Equal(got.Story, []byte(`{"acts":[{"id":"dock"}],"tension":[1.0]}`)) ||
		bytes.Contains(encoded(got), []byte("private-")) {
		t.Fatal("unexpected story projection", err)
	}
	reject(id, oldChat{id: chat.id, character: "other"}, false)
	reject(id, oldChat{id: "other", character: chat.character}, false)
	reject(id, chat, true)
	for _, edit := range []string{
		`source_vector_json=json_set(source_vector_json,'$.v',2)`,
		`source_vector_json=json_set(source_vector_json,'$.identity.cards.c.extensions.other','changed')`,
		`source_vector_json=json_set(source_vector_json,'$.sources[0].characterId','changed')`,
		`effective_definitions_json=json_set(effective_definitions_json,'$.v',2)`,
		`effective_definitions_json=json_set(effective_definitions_json,'$.effective.story.tension[0]',2)`,
		`effective_definitions_json=json_set(effective_definitions_json,'$.definitions[0].path','changed')`,
		`effective_definitions_json=json_set(effective_definitions_json,'$.fieldSources[0].path','changed')`,
		`effective_definitions_json=json_set(effective_definitions_json,'$.conflicts[0]','changed')`,
		`source_map_json=json_set(source_map_json,'$[1].wiPolicy.sticky',3)`,
		`source_map_json=source_map_json||'[]'`,
		`source_vector_json=cast(source_vector_json as blob)`,
	} {
		exec("SAVEPOINT edit")
		exec("UPDATE gameplay_effective_configs SET " + edit)
		reject(id, chat, false)
		exec("ROLLBACK TO edit")
		exec("RELEASE edit")
	}
	exec("UPDATE gameplay_effective_configs SET config_id=upper(config_id)")
	reject(strings.ToUpper(id), chat, false)
}

func TestLegacyPackConfigHost(t *testing.T) {
	identity, mapping := legacyConfigExample()
	sources := packRows(identity["sources"])
	scopes := packRows(identity["bindings"].(storyObject)["scopes"])
	packRows(scopes[1]["bindings"])[0]["enabled"] = false
	sources[1]["enabled"] = false
	owner := storyObject{"kind": "card", "characterId": "c"}
	packRows(identity["fieldSources"])[0]["winner"] = owner
	packRows(identity["definitions"])[0]["source"] = owner
	identity["effective"] = sources[0]["raw"]
	if !bytes.Equal(legacyConfigStory(identity, mapping), []byte(`{"outline":"private-shadowed"}`)) {
		t.Fatal("disabled pack replaced the host's story")
	}
}

func TestLegacyPackConfigDeclarations(t *testing.T) {
	for _, test := range []string{"secret", "event", "state", "schema", "version", "owner", "diagnostic", "inspection", "reference", "conflict", "annotation", "mapping", "order"} {
		t.Run(test, func(t *testing.T) {
			identity, mapping := legacyConfigExample()
			cards := packRows(identity["sources"])
			host := cards[0]["raw"].(storyObject)
			switch test {
			case "secret":
				host["director"] = storyObject{"secretSlots": []any{"hidden"}}
			case "event":
				host["director"] = storyObject{"eventRules": storyObject{}}
			case "state":
				host["state"] = nil
			case "schema":
				cards[1]["schemaPatches"] = []any{storyObject{"path": ""}}
			case "version":
				cards[1]["raw"].(storyObject)["v"] = 2
			case "owner":
				packRows(identity["fieldSources"])[0]["winner"] = storyObject{"kind": "card", "characterId": "c"}
			case "diagnostic":
				packRows(identity["definitions"])[0]["issues"] = []any{storyObject{"diagnostic": "private"}}
			case "inspection":
				cards[1]["inspection"] = storyObject{"dshgo": storyObject{"issues": []any{storyObject{"code": "invalid"}}}}
			case "reference":
				packRows(identity["definitions"])[4]["items"] = []any{storyObject{"kind": "event"}}
			case "conflict":
				identity["conflicts"] = []any{storyObject{"code": "not_composed"}}
			case "annotation":
				identity["effective"].(storyObject)["story"].(storyObject)["private-annotation"] = 1
			case "mapping":
				mapping[0].(storyObject)["bindingId"] = "other"
			case "order":
				mapping[0], mapping[1] = mapping[1], mapping[0]
			}
			if legacyConfigStory(identity, mapping) != nil {
				t.Fatal("incompatible declaration resolved")
			}
		})
	}
}
