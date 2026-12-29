package tavern

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// First import the original library, so both project the very same binding
// and must agree on fresh local identities as well as the execution fields.
func TestDartTavernPackCardExport(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "dart", append([]string{"run", "tool/wails_export_card.dart"}, args...)...)
		cmd.Dir = root
		if err := cmd.Run(); err != nil {
			t.Fatal("Dart card import/export failed", err)
		}
	}
	write := func(name string, raw []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	media, picture := draftMediaFixture(t, exportRuleHost)
	source := filepath.Join(dir, "source")
	wantFile := filepath.Join(dir, "dart.json")
	pack, err := decodePack(exportRulesFixture(t, picture))
	if err != nil {
		t.Fatal(err)
	}
	delete(pack.files, packRoot)
	pack.manifest["dshgo"].(storyObject)["cast"] = []any{
		authorObject(`{"id":"pilot","sprites":"scene-slot","card":{"name":"Pilot","description":"Steers the ship",
         "extensions":{"talkativeness":0.7,"depth_prompt":{"prompt":"Look to port","depth":2,"role":"system"}},
         "character_book":{"name":"Log","entries":[{"id":11,"keys":["lighthouse"],"content":"Turn east","enabled":true,
            "insertion_order":130,"position":"before_char","use_regex":false,"extensions":{"depth":2,"sticky":1}}]},
		 "assets":[{"uri":"portrait-slot","type":"icon","name":"main","ext":"jpg"}]}}`),
		authorObject(`{"id":"mate","card":{"name":"First mate","alternate_greetings":["Welcome aboard"],
		 "assets":[{"uri":"copy-slot","type":"emotion","name":"wave","ext":"png"}]}}`),
	}
	pack.manifest["resources"] = append(pack.manifest["resources"].([]any),
		authorObject(`{"localId":"portrait","kind":"asset","path":"face.jpg"}`))
	pack.files["face.jpg"] = assets(t, media)["other.jpg"]
	pack.manifest["references"] = append(pack.manifest["references"].([]any),
		authorObject(`{"kind":"asset","source":"self","pointer":"/cast/0/sprites","localId":"scene"}`),
		authorObject(`{"kind":"asset","source":"self","pointer":"/cast/0/card/assets/0/uri","localId":"portrait"}`),
		authorObject(`{"kind":"asset","source":"self","pointer":"/cast/1/card/assets/0/uri","localId":"scene"}`))
	archive, err := encodePack(pack.manifest, pack.files)
	if err != nil {
		t.Fatal(err)
	}
	run(source, write("host.json", []byte(exportRuleHost)), write("scene.dshpack", archive), wantFile)
	wantRaw, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatal(err)
	}
	l := &Library{dir: filepath.Join(dir, "migrated")}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), source)
	if err != nil || m.Cards != 2 || m.EnabledBindings != 1 {
		t.Fatal("missing Dart source", err)
	}
	if err := l.ConfirmMigration(t.Context(), m.ID, true); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Shelf()
	if err != nil || len(cards) != 2 {
		t.Fatal("expected the source card and original adoption", err)
	}
	var host string
	for _, item := range cards {
		if item.Card.Name == "Harbour" {
			host = item.Card.ID
		}
	}
	// Migration cannot transfer another library's grants. Recreate one
	// confirmed association here to compare like for like with Dart.
	scope := PackTarget{Kind: "character", CardID: host}
	view, err := l.Bindings(scope)
	if err != nil || len(view.Bindings) != 1 || len(view.Bindings[0].CastImports) != 0 {
		t.Fatal("expected the binding without the original grant", err)
	}
	b := view.Bindings[0]
	pilot, err := l.ImportPackMember(b.PackRef, "pilot", view.Token.DomainID, "local-pilot")
	if err != nil {
		t.Fatal(err)
	}
	editBound(t, l, scope, PackEdit{Kind: "setCastImports", BindingID: b.BindingID,
		Imports: map[string]PackCastRef{"pilot": {pilot.DomainID, pilot.OperationID}}})
	options, err := l.PackCardSources(host, "")
	if err != nil || len(options.Offers) != 6 || options.Offers[2].ImageUse != "shared" ||
		options.Offers[4].ImageUse != "cast" || options.Offers[5].Kind != "cast" {
		t.Fatal("missing cast selection", err)
	}
	req := PackCardRequest{CardID: host, SourceID: options.SourceID}
	for _, index := range []int{0, 1, 2, 4, 5} {
		req.ResourceIDs = append(req.ResourceIDs, options.Offers[index].ID)
	}
	preview, err := l.PreviewPackCard(req)
	if err != nil || preview.Images != 2 || preview.Entries != 1 || preview.Regexes != 1 || preview.Cast != 2 {
		t.Fatal("incorrect merged preview", err)
	}
	raw, err := l.ExportPackCard(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	want, got := authorObject(string(wantRaw)), authorObject(string(raw))
	// Unlike the original, omit its side archive of unselected manifests
	// and machine-local metadata. Everything else must be interchangeable.
	delete(want, "dshgo_export_sources")
	delete(want["data"].(storyObject), "modification_date")
	delete(got["data"].(storyObject), "modification_date")
	if !bytes.Equal(encoded(want), encoded(got)) {
		t.Fatal("standalone card differs from the Dart projection")
	}
	run(filepath.Join(dir, "fresh"), write("standalone.json", raw))
}
