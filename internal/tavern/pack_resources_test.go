package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func resourceBinding(t *testing.T, resources string, files ...packCodecFile) (PackBinding, decodedPack, storyObject) {
	t.Helper()
	manifest := `{"formatVersion":1,"packId":"pack","packVersion":"v1","resources":` + resources + `}`
	p, err := decodePack(packCodecZIP(t, append(files, packCodecFile{packRoot, manifest})...))
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectPack(p)
	if err != nil {
		t.Fatal(err)
	}
	binding := PackBinding{Enabled: true, BindingID: "binding", OnceEpoch: 7, PackRef: PackRef{"installed", "v1"}}
	for _, r := range packRows(p.manifest["resources"]) {
		id := r["localId"].(string)
		root := PackSource{Kind: r["kind"].(string), ResourceLocalID: id, StableID: id + "-book"}
		binding.SourceMap = append(binding.SourceMap, root)
		for _, row := range packRows(r["entries"]) {
			entry := root
			entry.EntryLocalID = row["localId"].(string)
			entry.StableID = entry.EntryLocalID + "-entry"
			binding.SourceMap = append(binding.SourceMap, entry)
		}
	}
	return binding, p, inspection
}

// Pointer order, stable ids and ST hashes from Dart remapWorldInfoBook.
func TestPackResourcesWorld(t *testing.T) {
	binding, p, saved := resourceBinding(t, `[
		{"kind":"lorebook","localId":"town","path":"a","entries":[
			{"pointer":"/entries/a~1b~0x","localId":"dock"},{"pointer":"/entries/2","localId":"harbor"}]},
		{"kind":"lorebook","localId":"story","path":"b","entries":[
			{"pointer":"/entries/2","localId":"new"},{"pointer":"/entries/3","localId":"hidden"},
			{"pointer":"/entries/1","localId":"island"}]}]`,
		packCodecFile{"a", "\uFEFF" + `{"name":"Town","entries":{"a/b~x":{"uid":12,"key":["signal"],"content":"dock","sticky":null},"2":{"uid":12,"constant":true,"content":"harbor","cooldown":2}}}`},
		packCodecFile{"b", `{"entries":[{"id":"dup","content":"old"},{"id":8,"enabled":true,"keys":["hello"],"content":"island"},{"id":"dup","enabled":true,"constant":true,"content":"new","extensions":{"sticky":2}},{"enabled":false,"id":"last","content":"absent"}]}`})
	scope := PackScope{"character", "actor"}
	r, err := resolvePackResources(scope, binding, p, saved, true, false)
	if err != nil || len(r.books) != 2 || len(r.sources) != 5 {
		t.Fatal("world sources", err)
	}
	want := []string{"harbor", "dock", "island", "new", "hidden"}
	hashes := []int64{5197323174107397, 6264546849966070, 3427708078772416, 4168624413878585, 6598528432217345}
	var n int
	for i, book := range r.books {
		id := []string{"town", "story"}[i]
		if book.id != id+"-book" || book.stName != book.id || book.source != "character" {
			t.Fatal("book identity", book.id)
		}
		for _, entry := range book.Entries {
			source := r.sources[[2]string{book.id, entry.uid}]
			if source.bindingID != "binding" || source.onceEpoch != 7 || source.installedPackID != "installed" ||
				source.packVersion != "v1" || source.resourceLocalID != id || source.entryLocalID != want[n] ||
				entry.uid != want[n]+"-entry" || entry.hash(book.stName) != hashes[n] {
				t.Fatal("entry remap", entry.uid, entry.hash(book.stName))
			}
			n++
		}
	}
	if r.books[0].Entries[0].raw.values["sticky"] != nil ||
		string(r.books[1].Entries[0].raw.values["sticky"]) != "null" ||
		string(r.books[1].Entries[1].raw.values["sticky"]) != "2" {
		t.Fatal("timer policies lost null, absence or the V3 extension")
	}
	in := worldInput{Settings: defaultWorldSettings(), MaxContext: 2048, Messages: []worldMessage{{"signal", "User"}},
		tokens: estimateWorldTokens, expand: func(s string) string { return s }, random: func() float64 { return 0 }}
	result, err := in.evaluate(t.Context(), r.books)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, hit := range result.hits {
		got = append(got, hit.uid)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"dock-entry", "harbor-entry", "new-entry"}) {
		t.Fatal("unexpected activation", got)
	}
	for i, conflict := range map[int]string{0: "", 2: "dock-entry", 3: "town-book"} {
		bad := binding
		bad.SourceMap = slices.Clone(binding.SourceMap)
		bad.SourceMap[i].StableID = conflict
		if _, err := resolvePackResources(scope, bad, p, saved, true, false); err != errPackInvalid {
			t.Fatal("missing or conflicting id", i, err)
		}
	}
}

func TestPackResourcesRegex(t *testing.T) {
	binding, p, saved := resourceBinding(t, `[
		{"kind":"regex","localId":"list","path":"a","entries":[
			{"localId":"second","pointer":"/2"},{"localId":"first","pointer":"/1"},
			{"localId":"js","pointer":"/3"},{"localId":"off","pointer":"/4"},
			{"localId":"none","pointer":"/5"},{"localId":"late","pointer":"/6"}]},
		{"kind":"regex","localId":"solo","path":"b","entries":[{"pointer":"","localId":"other"}]}]`,
		packCodecFile{"a", "\uFEFF" + `[42,
			{"id":"preset_same","findRegex":"TOKEN","replaceString":"NEXT","placement":[0]},
			{"findRegex":"NEXT","replaceString":"WRONG","placement":[0]},
			{"findRegex":"(?=NEXT)","replaceString":"WRONG","placement":[0]},
			{"findRegex":"NEXT","replaceString":"WRONG","disabled":true,"placement":[0]},
			{"findRegex":"NEXT","replaceString":"WRONG"},
			{"findRegex":"{{late}}","substituteRegex":1,"replaceString":"LAST","placement":[0]}]`},
		packCodecFile{"b", `{"id":"preset_same","findRegex":"LAST","replaceString":"OK","placement":[0]}`})
	// A saved incompatibility takes precedence even when Go could compile
	// the expression. Conversely a Dart lookahead cannot run in RE2.
	row := packRows(saved["resources"])[0]
	checks := row["regexDiagnostics"].([]any)
	checks[2] = storyObject{"status": "incompatible", "code": "invalid-script", "message": "private"}
	checks[3] = storyObject{"status": "compatible", "code": "compiled"}
	original := bytes.Clone(p.files["a"])
	scope := PackScope{Kind: "global"}
	r, err := resolvePackResources(scope, binding, p, saved, false, true)
	if err != nil || r.resolveRegex() != nil || !slices.Equal(r.regexIDs, []string{"first-entry", "late-entry", "solo-book"}) ||
		!slices.Equal(r.issues, []string{"invalid-rule", "invalid-script", "incompatible-pattern", "disabled-rule", "missing-placement"}) {
		t.Fatal("saved diagnostics and ids", r.regexIDs, r.issues, err)
	}
	var rules regexSet
	rules.add(r.regex, true)
	expand := func(s, _ string, _ bool) string {
		if s == "{{late}}" {
			return "NEXT"
		}
		return s
	}
	for _, phase := range []regexPhase{promptOnly, displayOnly} {
		if got := rules.apply("TOKEN", regexCall{phase: phase, placement: regexUser}, expand, nil); got != "OK" {
			t.Fatal("ordered regex execution", got)
		}
	}
	if !bytes.Equal(original, p.files["a"]) {
		t.Fatal("execution ids mutated the archive")
	}
	row["regexDiagnostics"] = checks[1:]
	if current, err := resolvePackResources(scope, binding, p, saved, false, true); err != nil || current.resolveRegex() != errPackInvalid {
		t.Fatal("shifted diagnostics", err)
	}
	if r, err := resolvePackResources(scope, binding, p, saved, true, false); err != nil || len(r.regex) != 0 {
		t.Fatal("a different group member's regex was read", err)
	}
}
