package tavern

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestPackBindingPolicy(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	const book = `[{"kind":"lorebook","localId":"book","path":"wi","entries":[
		{"localId":"main","pointer":"/entries/a~1b~0"},{"localId":"empty","pointer":"/entries/empty"}]}]`
	install := func(version, fields string) PackVersion {
		return installBindingPack(t, s, version, book, packCodecFile{"wi", `{"entries":{"a/b~":{` + fields + `},"empty":{}}}`})
	}
	first := install("one", `"sticky":2,"cooldown":4,"delay":1`)
	install("content", `"content":"changed","sticky":2,"cooldown":4,"delay":null`)
	install("changed", `"sticky":3,"cooldown":4`)
	installBindingPack(t, s, "missing", `[{"kind":"lorebook","localId":"book","path":"wi","entries":[
		{"localId":"empty","pointer":"/entries/empty"}]}]`, packCodecFile{"wi", `{"entries":{"empty":{}}}`})
	scope := PackScope{Kind: "global"}
	token := PackRevision{DomainID: first.Availability.DomainID}
	update := func(op string, edits ...PackEdit) PackReceipt {
		t.Helper()
		result, err := s.updateScope(scope, token, op, edits, false)
		if err != nil {
			t.Fatal(op, err)
		}
		if got, err := s.scope(scope); err != nil || !reflect.DeepEqual(got, result.Snapshot) {
			t.Fatal("policy readback", op, got, err)
		}
		token = result.Snapshot.Token
		return result
	}
	created := update("create", PackEdit{Kind: "create", ClientKey: "book", PackRef: &first.Ref, Enabled: new(false)})
	b := created.Snapshot.Bindings[0]
	if len(b.SourceMap) != 3 || b.SourceMap[0].WIPolicy != nil || b.SourceMap[1].WIPolicyEpoch != 1 ||
		b.SourceMap[1].WIPolicy["sticky"] != json.Number("2") || b.SourceMap[1].WIPolicy["cooldown"] != json.Number("4") ||
		b.SourceMap[2].WIPolicy == nil || len(b.SourceMap[2].WIPolicy) != 0 || !bytes.Contains(encoded(created), []byte(`"wiPolicy":{}`)) {
		t.Fatal("initial source policies", b.SourceMap)
	}
	selectVersion := func(version string) PackEdit {
		return PackEdit{Kind: "selectVersion", BindingID: b.BindingID, PackVersion: version}
	}
	reset := PackEdit{Kind: "resetOnce", BindingID: b.BindingID}
	beforeDelay := token
	delay := update("delay", selectVersion("content"))
	if len(delay.ResourceChanges) != 1 || delay.ResourceChanges[0]["change"] != "delay_changed" ||
		string(encoded(delay.ResourceChanges[0]["before"])) != `{"delay":1}` ||
		string(encoded(delay.ResourceChanges[0]["after"])) != `{"delay":null}` {
		t.Fatal("delay is independent of sticky and cooldown", delay.ResourceChanges)
	}
	conflict := func() {
		t.Helper()
		if _, err := s.updateScope(scope, token, "conflict", []PackEdit{selectVersion("changed")}, false); err != errPackTimerPolicy {
			t.Fatal("in-epoch policy change", err)
		}
	}
	conflict()
	absent := update("absent", selectVersion("missing"))
	if len(absent.ResourceChanges) != 1 || absent.ResourceChanges[0]["change"] != "removed" ||
		absent.ResourceChanges[0]["stableId"] != b.SourceMap[1].StableID || !reflect.DeepEqual(absent.Snapshot.Bindings[0].SourceMap, b.SourceMap) {
		t.Fatal("absent entry lost its identity", absent)
	}
	conflict()
	resetMissing := update("reset", reset)
	sources := resetMissing.Snapshot.Bindings[0].SourceMap
	if len(resetMissing.ResourceChanges) != 3 || sources[1].WIPolicyEpoch != 1 || sources[2].WIPolicyEpoch != 2 {
		t.Fatal("reset while absent", resetMissing)
	}
	for _, row := range resetMissing.ResourceChanges {
		if row["change"] != "identity_changed" || row["beforeEpoch"] != 1 || row["afterEpoch"] != 2 {
			t.Fatal("epoch change", row)
		}
	}
	returned := update("return", selectVersion("changed"))
	entry := returned.Snapshot.Bindings[0].SourceMap[1]
	if len(returned.ResourceChanges) != 1 || returned.ResourceChanges[0]["newIdentity"] != false ||
		entry.StableID != b.SourceMap[1].StableID || entry.WIPolicyEpoch != 2 || entry.WIPolicy["sticky"] != json.Number("3") {
		t.Fatal("returning entry assigned a new identity", returned)
	}
	batch := update("switch-reset", selectVersion("content"), reset)
	entry = batch.Snapshot.Bindings[0].SourceMap[1]
	if entry.WIPolicyEpoch != 3 || entry.WIPolicy["sticky"] != json.Number("2") {
		t.Fatal("policy checked before final epoch", batch)
	}
	if replay, err := s.updateScope(scope, beforeDelay, "delay", []PackEdit{selectVersion("content")}, false); err != nil ||
		!bytes.Equal(encoded(replay), encoded(delay)) {
		t.Fatal("recalculated historical diff", replay, err)
	}
}

func TestPackBindingArrayPolicy(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	v := installBindingPack(t, s, "array", `[{"kind":"lorebook","localId":"book","path":"wi","entries":[
		{"localId":"prior","pointer":"/entries/0"},{"localId":"\uFEFFentry","pointer":"/entries/1"}]}]`,
		packCodecFile{"wi", `{"entries":[{"id":1,"extensions":{"sticky":1}},{"id":1,"extensions":{"sticky":7}}]}`})
	result, err := s.updateScope(PackScope{Kind: "character", TargetID: "actor"},
		PackRevision{DomainID: v.Availability.DomainID}, "create",
		[]PackEdit{{Kind: "create", ClientKey: "book", PackRef: &v.Ref}}, false)
	if err != nil {
		t.Fatal(err)
	}
	src := result.Snapshot.Bindings[0].SourceMap
	if len(src) != 3 || src[1].WIPolicy != nil || src[2].EntryLocalID != "\uFEFFentry" ||
		string(encoded(src[2].WIPolicy)) != `{"cooldown":null,"sticky":7}` {
		t.Fatal("effective V3 entry and explicit nulls", src)
	}
}
