package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func TestPackCardCastDraftImages(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	raw, scene := draftMediaFixture(t, `{"spec":"chara_card_v3","spec_version":"3.0","data":{
	  "name":"Crew","assets":[{"uri":"embeded://art/scene.png","type":"background"},{"uri":"embedded://other.jpg","type":"icon"}],
	  "extensions":{"dshgo":{"v":1,"theme":{"background":"embeded://art/scene.png"},
	    "cast":[{"id":"crew","sprites":"embedded://art/scene.png","card":{"name":"Pilot","assets":[
	      {"type":"icon","uri":"embedded://other.jpg"},{"type":"emotion","uri":"__asset:art/scene.png"}]}}]}}
	}}`)
	source, err := l.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	media, err := l.PackDraftMedia(source.ID, "", 0)
	if err != nil || len(media) != 2 {
		t.Fatal("expected both safe images", err)
	}
	draft := PackDraftRequest{CardID: source.ID, PackID: "crew", PackVersion: "1", MediaIDs: []string{media[0].ID, media[1].ID}}
	d, err := l.PreviewPackDraft(draft)
	if err != nil {
		t.Fatal(err)
	}
	rawPack, err := l.ExportPackDraft(draft, d.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := l.ImportPack(t.Context(), rawPack)
	if err != nil {
		t.Fatal(err)
	}
	host, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "character", CardID: host.ID}, v.Version)
	options, err := l.PackCardSources(host.ID, "")
	if err != nil || options.CardMedia || len(options.Offers) != 3 ||
		options.Offers[0].ImageUse != "shared" || options.Offers[1].ImageUse != "cast" || options.Offers[2].Kind != "cast" {
		t.Fatal("expected two independent image choices and a cast", err)
	}
	if bytes.Contains(encoded(options), []byte("scene.png")) || bytes.Contains(encoded(options), []byte("Pilot")) ||
		bytes.Contains(encoded(options.Offers[2]), []byte("imageUse")) {
		t.Fatal("unexpected offer metadata")
	}
	req := PackCardRequest{CardID: host.ID, SourceID: options.SourceID}
	for _, o := range options.Offers {
		req.ResourceIDs = append(req.ResourceIDs, o.ID)
	}
	for i, offer := range options.Offers {
		partial := req
		partial.ResourceIDs = slices.Delete(slices.Clone(req.ResourceIDs), i, i+1)
		if _, err := l.PreviewPackCard(partial); !offer.Required || err != errPackCardSelection {
			t.Fatal("missing image or cast selection accepted", err)
		}
	}
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Images != 2 || p.Cast != 1 {
		t.Fatal("image references counted instead of selected resources", err)
	}
	out, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil || bytes.Count(out, []byte(imageURI("png", scene))) != 3 ||
		bytes.Count(out, []byte(imageURI("jpg", assets(t, raw)["other.jpg"]))) != 1 ||
		bytes.Contains(out, []byte("scene.png")) || bytes.Contains(out, []byte("other.jpg")) {
		t.Fatal("image reference was not replaced correctly", err)
	}
}

func TestPackCardCastImageSources(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	media, scene := draftMediaFixture(t, exportHost)
	portrait := assets(t, media)["other.jpg"]
	bind := func(scope PackTarget, manifest string, files map[string][]byte) string {
		t.Helper()
		raw, err := encodePack(authorObject(manifest), files)
		if err != nil {
			t.Fatal(err)
		}
		v, err := l.ImportPack(t.Context(), raw)
		if err != nil {
			t.Fatal(err)
		}
		return addBound(t, l, scope, v.Version)
	}
	origin := bind(PackTarget{Kind: "global"}, `{"formatVersion":1,"packId":"library","packVersion":"1",
	  "dshgo":{"cast":[{"id":"same","card":{"name":"Shadowed"},"sprites":"ignore"}]},
	  "resources":[{"kind":"asset","localId":"pic","path":"pic.png"},{"kind":"asset","localId":"hidden","path":"hidden.png"}],
	  "references":[{"kind":"asset","source":"self","pointer":"/cast/0/sprites","localId":"hidden"}]}`,
		map[string][]byte{"pic.png": scene, "hidden.png": cardFixture(t, "both.png")})
	scope := PackTarget{Kind: "character", CardID: host.ID}
	id := bind(scope, `{"formatVersion":1,"packId":"crew","packVersion":"1",
	  "dshgo":{"cast":[{"id":"same","card":{"name":"Pilot","assets":[{"uri":"image"}]},"sprites":"image"}]},
	  "resources":[{"kind":"asset","localId":"pic","path":"pic.jpg"}],
	  "references":[{"kind":"asset","source":"art","pointer":"/cast/0/sprites","localId":"pic"},
	                {"kind":"asset","source":"self","pointer":"/cast/0/card/assets/0/uri","localId":"pic"}]}`,
		map[string][]byte{"pic.jpg": portrait})
	if _, err := l.PackCardSources(host.ID, ""); err != errPackCardUnsupported {
		t.Fatal("unresolved alias fell back to a same-id image", err)
	}
	editBound(t, l, scope, PackEdit{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"art": origin}})
	s, err := l.PackCardSources(host.ID, "")
	if err != nil || len(s.Offers) != 3 || s.Offers[0].Scope != "global" || s.Offers[1].Scope != "character" ||
		s.Offers[0].ImageUse != "cast" || s.Offers[1].ImageUse != "cast" || s.Offers[0].ID == s.Offers[1].ID {
		t.Fatal("ambiguous image offers", err)
	}
	req := PackCardRequest{CardID: host.ID, SourceID: s.SourceID}
	for _, o := range s.Offers {
		req.ResourceIDs = append(req.ResourceIDs, o.ID)
	}
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Images != 2 {
		t.Fatal("cross-binding image identity lost", err)
	}
	out, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil || bytes.Contains(out, []byte("Shadowed")) ||
		!bytes.Contains(out, []byte(`"sprites":"`+imageURI("png", scene)+`"`)) ||
		!bytes.Contains(out, []byte(`"uri":"`+imageURI("jpg", portrait)+`"`)) {
		t.Fatal("image came from wrong pack", err)
	}
	editBound(t, l, scope, PackEdit{Kind: "setAliases", BindingID: id, Aliases: map[string]string{}})
	if _, err := l.ExportPackCard(req, p.PreviewID); err != errPackCardUnsupported {
		t.Fatal("stale alias exported", err)
	}
	// Revealing the previous cast would make a PNG with card metadata visible.
	editBound(t, l, scope, PackEdit{Kind: "setEnabled", BindingID: id, Enabled: new(false)})
	if _, err := l.PackCardSources(host.ID, ""); err != errPackCardMedia {
		t.Fatal("image with embedded character data offered", err)
	}
}
