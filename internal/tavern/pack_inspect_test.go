package tavern

import (
	"errors"
	"slices"
	"testing"
)

func TestPackResourceMappings(t *testing.T) {
	for _, test := range []struct {
		kind, data string
		pointers   []string
		valid      bool
	}{
		{"lorebook", `{"entries":[{"id":7},{"id":7},{"id":"paused","enabled":false}]}`, []string{"/entries/1", "/entries/2"}, true},
		{"lorebook", `{"entries":[{"id":7},{"id":7}]}`, []string{"/entries/0"}, false},
		{"lorebook", `{"entries":{"a/b~c":{}}}`, []string{"/entries/a~1b~0c"}, true},
		{"lorebook", `{"entries":{"a/b~c":{}}}`, []string{"/entries/a/b~c"}, false},
		{"lorebook", `{"entries":[]}`, []string{"/entries/0"}, false},
		{"regex", `[42,{"findRegex":false},{"findRegex":"a","replaceString":"b"}]`, []string{"/1", "/2"}, true},
		{"regex", `[42,{}]`, []string{"/0", "/1"}, false},
		{"regex", `[{}]`, nil, false},
		{"regex", `{"findRegex":"/[/g","replaceString":""}`, nil, true},
		{"regex", `{}`, []string{""}, true},
		{"regex", `{}`, []string{"/0"}, false},
		{"regex", `42`, nil, false},
		{"regex", `{broken`, nil, false},
		{"castCard", `{"spec":"chara_card_v3","spec_version":"3.9","data":{"name":"Stored only"}}`, nil, true},
		{"castCard", `{"name":"Unwrapped"}`, nil, false},
		{"castCard", `{"spec":"chara_card_v2","spec_version":"2.0","data":{"name":"Legacy"}}`, nil, false},
		{"asset", "\xff", nil, true},
	} {
		var mappings []any
		for _, p := range test.pointers {
			mappings = append(mappings, storyObject{"pointer": p})
		}
		resource := storyObject{"path": "r", "localId": "r", "kind": test.kind, "entries": mappings}
		pack := decodedPack{manifest: storyObject{"resources": []any{resource}}, files: map[string][]byte{"r": []byte(test.data)}}
		_, err := inspectPack(pack)
		if (err == nil) != test.valid || err != nil && !errors.Is(err, errPackInvalid) {
			t.Errorf("%s %s %v: %v", test.kind, test.data, test.pointers, err)
		}
	}
}

func TestPackInspectionDoesNotRunEffects(t *testing.T) {
	pack := decodedPack{
		manifest: storyObject{
			"dshgo":     storyObject{"director": storyObject{"secretSlots": []any{}, "eventRules": storyObject{"v": 2}}},
			"resources": []any{storyObject{"path": "r", "localId": "r", "kind": "regex", "entries": []any{storyObject{"pointer": "/1"}, storyObject{"pointer": "/2"}, storyObject{"pointer": "/3"}}}},
		},
		files: map[string][]byte{"r": []byte(`[42,{"findRegex":false},{"findRegex":"/[/g","replaceString":""},{"findRegex":"{{incvar::x}}","substituteRegex":1,"replaceString":"ok"}]`)},
	}
	inspection, err := inspectPack(pack)
	if err != nil {
		t.Fatal(err)
	}
	rows := packRows(packRows(inspection["resources"])[0]["regexDiagnostics"])
	if len(rows) != 4 || rows[0]["path"] != "$[0]" || rows[1]["path"] != "$[1]" || rows[2]["path"] != "$[2].findRegex" || rows[3]["status"] != "deferred" {
		t.Fatal(rows)
	}
	version := PackVersion{Manifest: pack.manifest, Inspection: inspection}
	version.describe()
	if !slices.Equal(version.Resources[0].Issues, []string{"invalid-rule", "invalid-script", "unsupported-pattern"}) || !slices.Equal(version.Issues, []string{"card_events_version", "director_protected"}) {
		t.Fatal(version)
	}
}
