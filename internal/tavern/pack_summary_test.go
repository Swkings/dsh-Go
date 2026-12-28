package tavern

import (
	"bytes"
	"fmt"
	"slices"
	"testing"
)

func TestPackCatalogProjection(t *testing.T) {
	v := PackVersion{
		ExternalPackID: "demo", ManifestRaw: "private",
		Manifest: storyObject{"name": "   ", "dshgo": "private", "resources": []any{storyObject{"kind": "asset", "path": "image", "localId": "x"}}},
		Inspection: storyObject{"dshgo": storyObject{"issues": []any{storyObject{"code": "story_shape", "message": "private"}}},
			"resources": []any{storyObject{"localId": "x", "regexDiagnostics": []any{
				storyObject{"status": "compatible", "code": "compiled"}, storyObject{"status": "incompatible", "code": "invalid-rule", "message": "private"},
			}, "reports": []any{storyObject{"report": storyObject{"findings": []any{storyObject{"code": "cross-message-style", "message": "private"}}}}}}}},
	}
	v.describe()
	if v.Name != "demo" || !slices.Equal(v.Issues, []string{"story_shape"}) || len(v.Resources) != 1 ||
		!slices.Equal(v.Resources[0].Issues, []string{"cross-message-style", "invalid-rule"}) || bytes.Contains(encoded(v), []byte("private")) {
		t.Fatal("incorrect catalog projection")
	}
}

func TestPackLegacyDiagnosticProjection(t *testing.T) {
	// Inspection data is outside the digest of the original ZIP. The two
	// rules would compile locally, but their stored diagnostics disable them.
	raw := packCodecZIP(t,
		packCodecFile{packRoot, `{"formatVersion":1,"packId":"atlas","packVersion":"one",
			"resources":[{"kind":"regex","localId":"r","path":"rules",
			"entries":[{"pointer":"/0","localId":"a"},{"pointer":"/1","localId":"b"}]}]}`},
		packCodecFile{"rules", `[{"findRegex":"a","placement":[1]},{"findRegex":"b","placement":[1]}]`})
	pack, err := decodePack(raw)
	if err != nil {
		t.Fatal(err)
	}
	const inspection = `{
		"dshgo":{"issues":[{"code":"story_shape","message":"private"},{"code":"private_text"},{"code":"story_shape_private"}]},
		"resources":[{"localId":"r","issues":[{"code":"wi-invalid-key"},{"code":"<script>private()</script>"}],
			"reports":[{"report":{"findings":[{"code":"private text"},{"code":"macro-banned-no-effect"}]}}],
			"regexDiagnostics":[{"status":"incompatible","code":"private_pattern"},{"status":"skipped","code":"worker-start-timeout"}]}]}`
	source := legacyV5(t)
	fixtureSQL(t, source, packSchema+fmt.Sprintf(`
		INSERT INTO gameplay_packs VALUES('old','atlas');
		INSERT INTO gameplay_pack_versions VALUES('old','one',CAST(X'%x' AS TEXT),'%s',X'%x',CAST(X'%x' AS TEXT),1,0);`,
		pack.manifestRaw, pack.digest, raw, inspection))
	l := &Library{dir: t.TempDir()}
	preview, err := l.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	versions, err := l.Packs(false)
	if err != nil || len(versions) != 1 {
		t.Fatal("migration lost a valid archive", err)
	}
	v := versions[0]
	if !slices.Equal(v.Issues, []string{"story_shape", "unknown-diagnostic"}) ||
		!slices.Equal(v.Resources[0].Issues, []string{"wi-invalid-key", "unknown-diagnostic", "macro-banned-no-effect"}) ||
		bytes.Contains(encoded(versions), []byte("private")) {
		t.Error("catalog exposed inspection text or lost known codes")
	}
	replay, err := l.ImportPack(t.Context(), raw)
	if err != nil || !replay.Reused || bytes.Contains(encoded(replay), []byte("private")) {
		t.Error("re-import exposed the historical inspection", err)
	}
	target := PackTarget{Kind: "global"}
	create := PackEdit{Kind: "create", ClientKey: "pick", PackRef: &v.Ref}
	initial, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := l.PreviewBindings(target, initial.Token, []PackEdit{create})
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []PackScopeView{draft, editBound(t, l, target, create)} {
		b := view.Bindings[0]
		if b.Regexes != 0 || !slices.Equal(b.Issues, []string{"unknown-diagnostic", "worker-start-timeout"}) ||
			bytes.Contains(encoded(view), []byte("private")) {
			t.Error("binding exposed inspection text or activated a disabled rule")
		}
	}
	if got, err := l.ExportPack(v.Ref); err != nil || !bytes.Equal(got, raw) || !stateEqual(v.Inspection, storyJSON([]byte(inspection))) {
		t.Fatal("display projection modified stored evidence", err)
	}
}
