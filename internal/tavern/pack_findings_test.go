package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func inspectPackFixture(t *testing.T, kind, body string, pointers ...string) ([]string, []storyObject) {
	t.Helper()
	var entries []any
	for _, pointer := range pointers {
		entries = append(entries, storyObject{"pointer": pointer})
	}
	resource := storyObject{"kind": kind, "path": "source", "localId": "id"}
	if len(entries) != 0 {
		resource["entries"] = entries
	}
	pack := decodedPack{
		manifest: storyObject{"resources": []any{resource}},
		files:    map[string][]byte{"source": []byte(body)},
	}
	inspection, err := inspectPack(pack)
	if err != nil {
		t.Fatal(err)
	}
	v := PackVersion{Manifest: pack.manifest, Inspection: inspection}
	v.describe()
	row := packRows(inspection["resources"])[0]
	if row["reports"] != nil || bytes.Contains(encoded(inspection), []byte("private")) || bytes.Contains(encoded(v), []byte("private")) {
		t.Fatal("native inspection fabricated a report or copied a source value")
	}
	return v.Resources[0].Issues, packRows(row["regexDiagnostics"])
}

// These source positions and code sequences are from the original Dart
// importGameplayPack reports, followed by incompatible standalone checks.
func TestPackFindingsDart(t *testing.T) {
	const display = `<script>private</script><img onerror='oops'><a href='javascript:test'>x</a>`
	scripts := []string{"embedded-script-not-executed", "event-script-not-executed", "javascript-url-not-executed"}
	codes, checks := inspectPackFixture(t, "lorebook", `{"entries":{"a/b~c":{
		"key":[7," foo "," /[/g ","/a/g","<CHAR>"],"keysecondary":["/(/","{{user}}"],
		"content":"@@additional_keys /[/g,/x/\n@@@exclude_keys /(/,z\n`+display+`"}}}`, "/entries/a~1b~0c")
	want := slices.Concat([]string{"wi-invalid-key"}, scripts, []string{"incompatible-pattern", "runtime-check"})
	const path = `$.entries["a/b~c"]`
	if !slices.Equal(codes, want) || len(checks) != 8 || checks[0]["path"] != path+".key[2]" ||
		checks[1]["status"] != "compatible" || checks[2]["status"] != "deferred" ||
		checks[3]["conditional"] != true || checks[4]["path"] != path+".keysecondary[1]" ||
		checks[6]["keyIndex"] != 1 || checks[7]["line"] != 2 || checks[7]["decorator"] != "exclude_keys" ||
		checks[7]["fallback"] != true || checks[7]["path"] != path+".content" {
		t.Fatal(codes, checks)
	}

	codes, checks = inspectPackFixture(t, "castCard", `{"spec":"chara_card_v3","spec_version":"3.0","data":{
		"name":"Keeper","description":"`+display+`","extensions":{"tavern_helper":{
		"scripts":[{"type":"folder","children":[{"content":"private"}]}],"variables":{"x":42}},
		"regex_scripts":[null,{"findRegex":"/[/g","replaceString":""},{"findRegex":"{{user}}","replaceString":"","substituteRegex":1}]},
		"character_book":{"entries":[{"id":7,"keys":["[","/foo/z","{{anything}}"],"secondary_keys":["("],
		"use_regex":true,"content":"@@additional_keys a,(\r\n@@exclude_keys zz\n`+display+`"},
		{"id":7,"keys":["ok"],"enabled":true,"extensions":{"automation_id":"private","vectorized":true}}]}}}`)
	want = slices.Concat(scripts, []string{"invalid-rule", "helper-script-not-executed", "helper-variables-not-applied",
		"wi-regex-exclude-ignored", "wi-shadowed-entry", "wi-vector-activation-unavailable", "wi-automation-unavailable",
		"incompatible-pattern", "runtime-check", "invalid-literal"})
	if !slices.Equal(codes, want) || len(checks) != 9 || checks[1]["path"] != "$.data.extensions.regex_scripts[1].findRegex" ||
		checks[4]["code"] != "invalid-literal" || checks[6]["path"] != "$.data.character_book.entries[0].secondary_keys[0]" ||
		checks[8]["line"] != 1 || checks[8]["keyIndex"] != 1 {
		t.Fatal(codes, checks)
	}

	codes, _ = inspectPackFixture(t, "regex", `[42,{"findRegex":false,"replaceString":""},{"findRegex":"/[/g","replaceString":""},
		{"findRegex":"{{user}}","substituteRegex":1,"replaceString":"`+display+`","markdownOnly":true}]`, "/1", "/2", "/3")
	want = slices.Concat([]string{"invalid-script", "incompatible-pattern"}, scripts, []string{"runtime-check", "invalid-rule"})
	if !slices.Equal(codes, want) {
		t.Fatal(codes)
	}
}

func TestPackFindingsBoundaries(t *testing.T) {
	codes, checks := inspectPackFixture(t, "castCard", `{"spec":"chara_card_v3","spec_version":"3.0","data":{
		"name":"N","first_mes":"<!-- <script>private</script> --><script type='application/json'>{}</script>",
		"extensions":{"TavernHelper_scripts":[{"src":"https://private.invalid/test"}],"regex_scripts":{}},
		"character_book":{"entries":[42]}}}`)
	if !slices.Equal(codes, []string{"invalid-rule-list", "helper-script-not-executed", "wi-invalid-entry", "invalid-world-book"}) ||
		len(checks) != 1 || checks[0]["status"] != "skipped" {
		t.Fatal(codes, checks)
	}
	codes, checks = inspectPackFixture(t, "lorebook", `{"entries":[{"id":1,"enabled":true,
		"keys":["/a/z","/a/iim","/a/b/","plain","/a\\/b/g"],"content":"body\n@@additional_keys /(/"}]}`, "/entries/0")
	if len(codes) != 0 || len(checks) != 1 || checks[0]["path"] != "$.entries[0].keys[4]" {
		t.Fatal("native literal boundaries", codes, checks)
	}
	codes, _ = inspectPackFixture(t, "regex", `{"findRegex":"a","replaceString":"<script>private</script>","promptOnly":true}`)
	if len(codes) != 0 {
		t.Fatal("a prompt replacement is not a display script", codes)
	}
}
