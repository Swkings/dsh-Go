package tavern

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPackCodecManifest(t *testing.T) {
	// The codec owns declarations only. Several resources may refer to the
	// same file, and each has an independent space of entry ids and pointers.
	manifest := storyObject{
		"formatVersion": 1, "packId": " ", "packVersion": "\uFEFFone",
		"schemaPatches": []any{nil}, "references": []any{}, "future": nil,
	}
	var resources []any
	for _, kind := range []string{"lorebook", "regex", "castCard", "quickReplies", "asset", "opaque"} {
		resource := storyObject{"localId": "\uFEFF" + kind, "kind": kind, "path": "assets/blob"}
		if kind == "regex" || kind == "lorebook" {
			resource["entries"] = []any{
				storyObject{"localId": "one", "pointer": ""},
				storyObject{"localId": "two", "pointer": "/absent"},
			}
		}
		resources = append(resources, resource)
	}
	manifest["resources"] = resources
	asset := []byte{0, 255, 1}
	out, err := encodePack(manifest, map[string][]byte{"assets/blob": asset})
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodePack(out)
	if err != nil || !stateEqual(p.manifest, manifest) || !bytes.Equal(p.files["assets/blob"], asset) {
		t.Fatal("opaque declarations changed", err)
	}
}

func TestPackCodecRejectsInvalidManifest(t *testing.T) {
	for _, raw := range []string{
		"", "[]", "null", packCodecRoot + "{}", "\uFEFF\uFEFF" + packCodecRoot,
		`{"formatVersion":1,"packId":"` + "\xff" + `","packVersion":"1"}`,
	} {
		if _, err := decodePack(packCodecZIP(t, packCodecFile{packRoot, raw})); err != errPackInvalid {
			t.Errorf("accepted malformed manifest %q", raw)
		}
	}
	if _, err := decodePack(packCodecZIP(t, packCodecFile{"nested/pack.json", packCodecRoot})); err != errPackInvalid {
		t.Fatal("accepted a nested manifest")
	}
	data := map[string][]byte{"file": {}}
	floating := storyJSON([]byte(packCodecRoot)).(storyObject)
	floating["formatVersion"] = 1.0
	if _, err := encodePack(floating, data); err != errPackInvalid {
		t.Fatal("floating format version was coerced to an integer")
	}
	reject := func(key string, value any) {
		t.Helper()
		manifest := storyJSON([]byte(packCodecRoot)).(storyObject)
		manifest[key] = value
		if _, err := encodePack(manifest, data); err != errPackInvalid {
			t.Errorf("encoded invalid %s = %v", key, value)
		}
		raw := packCodecZIP(t, packCodecFile{packRoot, string(encoded(manifest))}, packCodecFile{"file", ""})
		if _, err := decodePack(raw); err != errPackInvalid {
			t.Errorf("decoded invalid %s = %v", key, value)
		}
	}
	for _, version := range []any{nil, "1", 2, json.Number("1.0"), json.Number("1e0")} {
		reject("formatVersion", version)
	}
	for _, key := range []string{"packId", "packVersion"} {
		reject(key, "")
		reject(key, 1)
	}
	for _, key := range []string{"schemaPatches", "references", "resources"} {
		reject(key, nil)
		reject(key, storyObject{})
	}
	resource := storyObject{"localId": "a", "kind": "regex", "path": "file"}
	reject("resources", []any{nil})
	reject("resources", []any{resource, resource})
	for key, value := range (storyObject{"localId": "", "kind": "other", "path": "File"}) {
		invalid := storyCopy(resource).(storyObject)
		invalid[key] = value
		reject("resources", []any{invalid})
	}
	entry := storyObject{"localId": "id", "pointer": "/1"}
	for _, entries := range []any{
		nil, storyObject{}, []any{nil},
		[]any{storyObject{"localId": "", "pointer": "/1"}},
		[]any{storyObject{"localId": "id", "pointer": nil}},
		[]any{entry, storyObject{"localId": "id", "pointer": "/2"}},
		[]any{entry, storyObject{"localId": "id2", "pointer": "/1"}},
	} {
		resource["entries"] = entries
		reject("resources", []any{resource})
	}
	resource["kind"], resource["entries"] = "opaque", []any{}
	reject("resources", []any{resource})
}
