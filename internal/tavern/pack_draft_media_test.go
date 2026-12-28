package tavern

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

const mediaCard = `{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"private-card",
	"assets":[
		{"uri":"embeded://art/scene.png","type":"background","ext":"png","name":"private-scene"},
		{"uri":"__asset:art/scene.png","type":"emotion","ext":"png","name":"private-alias"},
		{"uri":"embedded://other.jpg","type":"icon","ext":"jpg","name":"private-other"},
		{"uri":"embeded://text.png","type":"icon","ext":"png","name":"private-text"},
		{"uri":"https://example.invalid/other.jpg","type":"other"},
		{"uri":"ccdefault:","type":"icon"},{"uri":"__asset:../card","type":"icon"}
	],
	"extensions":{"dshgo":{
		"v":1,"theme":{"background":"embeded://art/scene.png","fonts":{"title":"embeded://art/scene.png"}},
		"cast":[{"sprites":"embeded://art/scene.png","card":{"assets":[{"uri":"embeded://art/scene.png"}]}}],
		"future":"embeded://art/scene.png"
	}}
}}`

func draftMediaFixture(t *testing.T, declaration string) ([]byte, []byte) {
	t.Helper()
	var pic, other bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&other, img, nil); err != nil {
		t.Fatal(err)
	}
	archive := packCodecZIP(t,
		packCodecFile{"card.json", declaration},
		packCodecFile{"art/scene.png", pic.String()},
		packCodecFile{"other.jpg", other.String()},
		packCodecFile{"text.png", string(cardFixture(t, "both.png"))},
		packCodecFile{"private-unlisted.png", pic.String()},
		packCodecFile{"private.json", "private-body"})
	return archive, pic.Bytes()
}

func TestPackDraftMedia(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	raw, pic := draftMediaFixture(t, mediaCard)
	card, err := l.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	options, err := l.PackDraftMedia(card.ID, "", 0)
	if err != nil || len(options) != 2 || options[0].Kind != "background" || options[0].Format != "png" ||
		options[0].Size != len(pic) || options[1].Format != "jpg" || options[1].Kind != "icon" {
		t.Fatal("missing or unsafe media choices", err)
	}
	for _, forbidden := range []string{"private-", "art/", "other.jpg", "embeded", "text.png"} {
		if bytes.Contains(encoded(options), []byte(forbidden)) {
			t.Fatal("asset source escaped into the UI")
		}
	}
	req := PackDraftRequest{CardID: card.ID, PackID: "media", PackVersion: "1"}
	p, err := l.PreviewPackDraft(req)
	if err != nil || p.Media != 0 || p.Resources != 0 {
		t.Fatal("unexpected automatic selection", err)
	}
	req.MediaIDs = []string{options[0].ID}
	if _, err := l.ExportPackDraft(req, p.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("reused preview with different images", err)
	}
	p, err = l.PreviewPackDraft(req)
	if err != nil || p.Media != 1 || p.Resources != 1 {
		t.Fatal("missing selected image", err)
	}
	out, err := l.ExportPackDraft(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(out)
	if err != nil || len(pack.files) != 2 || !bytes.Equal(pack.files["assets/1.png"], pic) ||
		len(packRows(pack.manifest["references"])) != 3 || bytes.Contains([]byte(pack.manifestRaw), []byte("private-")) {
		t.Fatal("omitted or unreviewed data", err)
	}
	all := req
	all.MediaIDs = []string{options[1].ID, options[0].ID}
	both, err := l.PreviewPackDraft(all)
	if err != nil || both.Media != 2 || both.Resources != 2 {
		t.Fatal("two selections", err)
	}
	archive, err := l.ExportPackDraft(all, both.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	files := assets(t, archive)
	if !bytes.Equal(files["assets/1.png"], pic) || !bytes.Equal(files["assets/2.jpg"], assets(t, raw)["other.jpg"]) {
		t.Fatal("media order should follow the card, independent of checkbox order")
	}
	other, err := l.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := l.PackDraftMedia(other.ID, "", 0)
	if err != nil || len(foreign) != 2 {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{options[0].ID, options[0].ID}, {foreign[0].ID}, {"../../card"}, {"embeded://other.jpg"}} {
		stale := req
		stale.MediaIDs = bad
		if _, err := l.PreviewPackDraft(stale); !errors.Is(err, errPackDraftMedia) {
			t.Fatal("invalid selection", err)
		}
	}
	card.Description = "updated"
	if err := l.UpdateCard(card); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ExportPackDraft(req, p.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("card edit ignored", err)
	}
}

func TestPackDraftMediaMetadata(t *testing.T) {
	raw, pic := draftMediaFixture(t, mediaCard)
	images := assets(t, raw)
	jpg := images["other.jpg"]
	insert := func(marker string) []byte {
		out := append(bytes.Clone(jpg[:2]), marker...)
		return append(out, jpg[2:]...)
	}
	exif := insert("\xff\xe1\x00\x0bExif\x00\x00GPS")
	comment := insert("\xff\xfe\x00\x05GPS")
	for _, bad := range [][]byte{images["text.png"], append(pic, 'x'), pic[:len(pic)-1], exif, comment, append(jpg, 'x'), []byte("data:image/png")} {
		if plainDraftImage(bad) != "" {
			t.Fatal("accepted metadata-bearing or malformed image")
		}
	}
}

func TestPackDraftMediaOnly(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	raw, _ := draftMediaFixture(t, `{"spec":"chara_card_v3","data":{"name":"private","assets":[{"uri":"__asset:other.jpg"}]}}`)
	card, err := l.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := l.PackDraftMedia(card.ID, "", 0)
	if err != nil || len(opts) != 1 || opts[0].Kind != "other" {
		t.Fatal("expected one image", err)
	}
	req := PackDraftRequest{CardID: card.ID, PackID: "media", PackVersion: "1", MediaIDs: []string{opts[0].ID}}
	p, err := l.PreviewPackDraft(req)
	if err != nil || p.HasDefinition || p.Media != 1 {
		t.Fatal("image-only preview", err)
	}
	dir, _ := l.directory(card.ID)
	fixtureFile(t, filepath.Join(dir, "card.json"), []byte(`{"spec":"chara_card_v3","data":{"name":"private","assets":[{"uri":"__asset:private-unlisted.png"}]}}`))
	if opts, err := l.PackDraftMedia(card.ID, "", 0); err != nil || len(opts) != 0 {
		t.Fatal("edited card exposed an undeclared file", err)
	}
	if err := os.Rename(filepath.Join(dir, "card"), filepath.Join(dir, "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "other"), filepath.Join(dir, "card")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := l.PackDraftMedia(card.ID, "", 0); !errors.Is(err, errPackDraftMedia) {
		t.Fatal("linked archive", err)
	}
}
