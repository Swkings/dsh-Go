package tavern

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDartTavernAuthorDraftMedia(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	source, result := filepath.Join(dir, "dart"), filepath.Join(dir, "expected.dshpack")
	// Change history deliberately excludes nested card/asset manifests.
	doc := authorObject(mediaCard)
	member, _ := stateLookup(doc, []string{"data", "extensions", "dshgo", "cast", "0"})
	delete(member.(storyObject), "card")
	raw, pic := draftMediaFixture(t, string(encoded(doc)))
	fixtureFile(t, result+".charx", raw)
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_author_draft.dart", source, result, result+".charx")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart media: %v\n%s", err, output)
	}
	expected, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodePack(expected)
	if err != nil {
		t.Fatal(err)
	}
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), source)
	if err != nil || m.Drafts != 2 || m.SelectableDrafts != 1 {
		t.Fatal("missing media drafts", m, err)
	}
	if err = l.ConfirmMigrationWithHistory(t.Context(), m.ID, false, true); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 {
		t.Fatal(err)
	}
	id := shelf[0].Card.ID
	drafts, err := l.PackAuthorDrafts(id)
	if err != nil || len(drafts) != 2 {
		t.Fatal("missing imported revisions", err)
	}
	if drafts[0].Revision+drafts[1].Revision != 3 {
		t.Fatal("expected original and edited drafts")
	}
	for _, draft := range drafts {
		options, err := l.PackDraftMedia(id, draft.ID, draft.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if draft.Revision == 1 {
			if len(options) != 0 {
				t.Fatal("accepted outdated authority")
			}
			continue
		}
		if len(options) != 2 {
			t.Fatal("current authority not recognized", len(options))
		}
		req := PackDraftRequest{CardID: id, DraftID: draft.ID, DraftRevision: draft.Revision, SelectChanges: true,
			PackID: "media", PackVersion: "1", MediaIDs: []string{options[0].ID}}
		p, err := l.PreviewPackDraft(req)
		if err != nil || p.AppliedChanges == nil || *p.AppliedChanges != 0 || p.Media != 1 {
			t.Fatal("baseline with current media", err)
		}
		out, err := l.ExportPackDraft(req, p.PreviewID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodePack(out)
		if err != nil || len(got.files) != 2 || !stateEqual(got.manifest, want.manifest) ||
			!bytes.Equal(got.files["assets/1.png"], want.files["assets/1.png"]) || bytes.Contains([]byte(got.manifestRaw), []byte("private-")) {
			t.Fatal("disagrees with original media export", err)
		}
		rows := dartPackCatalog(t, root, filepath.Join(dir, "installed"), out)
		if len(rows) != 1 || rows[0].Digest != got.digest || !bytes.Equal(rows[0].Resources["asset-1"], pic) {
			t.Fatal("Go pack not preserved in Dart catalog")
		}
		path, _ := l.directory(id)
		changed := bytes.Clone(pic)
		changed[len(changed)-1] ^= 1
		fixtureFile(t, filepath.Join(path, "resources", "art", "scene.png"), changed)
		if _, err := l.ExportPackDraft(req, p.PreviewID); !errors.Is(err, errPackDraftStale) {
			t.Fatal("changed media accepted", err)
		}
	}
	// A matching card and files alone do not authorize the source if the
	// stored revision belongs to a different authority domain.
	fixtureSQL(t, source, "UPDATE authoring_domain SET domain_id='different'")
	fresh := &Library{dir: t.TempDir()}
	t.Cleanup(fresh.Close)
	again, err := fresh.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.Confirm(t.Context(), again.ID); err != nil {
		t.Fatal(err)
	}
	list, err := fresh.PackAuthorDrafts(id)
	if err != nil || len(list) != 2 {
		t.Fatal("authority affected ordinary draft migration", err)
	}
	for _, draft := range list {
		if options, err := fresh.PackDraftMedia(id, draft.ID, draft.Revision); err != nil || len(options) != 0 {
			t.Fatal("accepted foreign authority", err)
		}
	}
}
