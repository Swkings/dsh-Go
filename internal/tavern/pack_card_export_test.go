package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exportHost = `{"spec":"chara_card_v3","spec_version":"3.0","data":{
 "name":"Harbour","first_mes":"Welcome","character_book":{"entries":[{"id":"host","content":"original"}]},
 "extensions":{"vendor":9007199254740993,"regex_scripts":[{"id":"existing","findRegex":"a","replaceString":"b","placement":[1]}],
 "dshgo":{"v":1,"director":{"every":1},"state":{"schema":{"type":"object","properties":{"count":{"type":"integer"}}}}}}
}}`

func exportFixture(t *testing.T, image []byte) []byte {
	t.Helper()
	manifest := authorObject(`{
	 "formatVersion":1,"packId":"hidden-origin","packVersion":"1",
	 "dshgo":{"v":1,"theme":{"background":"replace-me"},"director":{"every":3},"tools":{"unused":"hidden-tools"}},
	 "resources":[
	   {"kind":"lorebook","localId":"world","path":"book.json","entries":[{"localId":"dock","pointer":"/entries/key~1~0"}]},
	   {"kind":"regex","localId":"rule","path":"filter.json"},
	   {"kind":"asset","localId":"scene","path":"hidden-image.png"},
	   {"kind":"asset","localId":"hidden-asset","path":"more.png"},
	   {"kind":"lorebook","localId":"hidden-book","path":"other.json","entries":[{"localId":"secret","pointer":"/entries/0"}]}
	 ],
	 "references":[{"kind":"asset","source":"self","pointer":"/theme/background","localId":"scene"}]
	}`)
	raw, err := encodePack(manifest, map[string][]byte{
		"book.json":        []byte(`{"entries":{"key/~":{"key":["port"],"position":0,"content":"Dock","sticky":2,"vendor":9007199254740993}}}`),
		"filter.json":      []byte(`{"id":"replace-rule","findRegex":"old","replaceString":"new","placement":[1]}`),
		"hidden-image.png": image, "more.png": []byte("hidden-image"),
		"other.json": []byte(`{"entries":[{"content":"hidden-book-row"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func exportSelection(t *testing.T, l *Library, card, chat string) PackCardRequest {
	t.Helper()
	options, err := l.PackCardSources(card, chat)
	if err != nil || options.SourceID == "" || options.Definitions != 1 || len(options.Offers) != 4 || options.Offers[2].Kind != "asset" || !options.Offers[2].Required {
		t.Fatal("incomplete export choices", err)
	}
	if bytes.Contains(encoded(options), []byte("hidden-")) {
		t.Fatal("private source escaped the preview")
	}
	req := PackCardRequest{CardID: card, ChatID: chat, SourceID: options.SourceID, CopyCardMedia: options.CardMedia}
	for _, item := range options.Offers[:3] {
		req.ResourceIDs = append(req.ResourceIDs, item.ID)
	}
	return req
}

func TestPackCardSelection(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.PackCardSources(card.ID, ""); err != errPackCardEmpty {
		t.Fatal(err)
	}
	_, pic := draftMediaFixture(t, exportHost)
	pack, err := l.ImportPack(t.Context(), exportFixture(t, pic))
	if err != nil {
		t.Fatal(err)
	}
	target := PackTarget{Kind: "character", CardID: card.ID}
	id := addBound(t, l, target, pack.Version)
	req := exportSelection(t, l, card.ID, "")
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Books != 1 || p.Entries != 1 || p.Regexes != 1 || p.Images != 1 || p.Definitions != 1 {
		t.Fatal("preview mismatch", err)
	}
	for _, bad := range [][]string{req.ResourceIDs[:2], {req.ResourceIDs[2], "other"}, {req.ResourceIDs[2], req.ResourceIDs[2]}} {
		copy := req
		copy.ResourceIDs = bad
		if _, err := l.PreviewPackCard(copy); err != errPackCardSelection {
			t.Fatal("unsafe selection", err)
		}
	}
	copy := req
	copy.ResourceIDs = req.ResourceIDs[2:]
	if _, err := l.ExportPackCard(copy, p.PreviewID); err != errPackCardStale {
		t.Fatal("receipt not bound to selection", err)
	}
	minimal, err := l.PreviewPackCard(copy)
	if err != nil || minimal.Books+minimal.Regexes != 0 {
		t.Fatal(err)
	}
	raw, err := l.ExportPackCard(copy, minimal.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"hidden-", card.ID, id, "Dock", "replace-me", "replace-rule", "findRegex\":\"old", "dshgo_export_sources"} {
		if bytes.Contains(raw, []byte(value)) {
			t.Fatal("released unselected contents, provenance or authority")
		}
	}
	for _, value := range []string{"original", "existing", "9007199254740993", `"every":3`, `"count":{"type":"integer"}`, imageURI("png", pic)} {
		if !bytes.Contains(raw, []byte(value)) {
			t.Fatal("lost primary declaration or required image")
		}
	}
	if _, err := l.Import(raw); err != nil {
		t.Fatal("cannot import standalone card", err)
	}
	if original, _, err := l.ExportCard(card.ID, false); err != nil || !bytes.Equal(original, []byte(exportHost)) {
		t.Fatal("primary card mutated", err)
	}
	card.Name = "changed"
	if err := l.UpdateCard(card); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ExportPackCard(req, p.PreviewID); err != errPackCardStale {
		t.Fatal("accepted stale primary card", err)
	}
	req = exportSelection(t, l, card.ID, "")
	p, err = l.PreviewPackCard(req)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: id, Enabled: &off})
	if _, err := l.ExportPackCard(req, p.PreviewID); err != errPackCardStale {
		t.Fatal("accepted stale binding", err)
	}
}

func TestPackCardScopeOrder(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host := strings.Replace(exportHost, `[{"id":"host","content":"original"}]`, `{"z":{"content":"Z"},"a":{"content":"A"}}`, 1)
	card, err := l.Import([]byte(host))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.New(card.ID, "User", "")
	if err != nil {
		t.Fatal(err)
	}
	group := initialStateGroup(t, l, card.ID, counterCard, false)
	if _, err := l.PackCardSources(card.ID, group.ID); err != errPackCardUnsupported {
		t.Fatal("group selection crossed into single-card export", err)
	}
	dir, err := l.directory(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "card.json"), []byte("\uFEFF"+host), 0600); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []PackTarget{{Kind: "global"}, {Kind: "character", CardID: card.ID}, {Kind: "chat", CardID: card.ID, ChatID: chat.ID}} {
		rule := `{"findRegex":"` + scope.Kind + `","replaceString":"x","placement":[1]}`
		if scope.Kind == "chat" {
			rule = `{"findRegex":"[","replaceString":"x","placement":[1]}`
		}
		addBound(t, l, scope, boundFixture(t, l, scope.Kind, scope.Kind, rule))
	}
	cardOnly, err := l.PackCardSources(card.ID, "")
	if err != nil || len(cardOnly.Offers) != 4 {
		t.Fatal("chat escaped card-only view", err)
	}
	s, err := l.PackCardSources(card.ID, chat.ID)
	if err != nil || s.Definitions != 0 || len(s.Offers) != 6 {
		t.Fatal("incorrect scopes", err)
	}
	req := PackCardRequest{CardID: card.ID, ChatID: chat.ID, SourceID: s.SourceID}
	for _, item := range s.Offers {
		req.ResourceIDs = append([]string{item.ID}, req.ResourceIDs...)
	}
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Books != 3 || p.Entries != 3 || p.Regexes != 3 {
		t.Fatal("wrong resource count", err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	fields, _ := v3CardData(raw)
	book, err := parseBook(fields["character_book"])
	if err != nil || len(book.Entries) != 5 {
		t.Fatal("lost ST book", err)
	}
	for i, text := range []string{"Z", "A", "global", "chat", "character"} {
		if book.Entries[i].Content != text {
			t.Fatal("wrong book order", i)
		}
	}
	scripts, _ := stateLookup(authorObject(string(raw)), []string{"data", "extensions", "regex_scripts"})
	rules := packRows(scripts)
	if len(rules) != 4 || rules[0]["findRegex"] != "global" || rules[1]["id"] != "existing" || rules[2]["findRegex"] != "character" || rules[3]["disabled"] != true {
		t.Fatal("wrong local rule order or eligibility")
	}
	// A malformed saved edit must never reach the ordered object splice.
	if err := os.WriteFile(filepath.Join(dir, "card.json"), []byte("\uFEFF\uFEFF"+host), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PackCardSources(card.ID, chat.ID); err != errPackCardUnsupported {
		t.Fatal("ambiguous object source", err)
	}
}

func TestPackCardHostImages(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	addBound(t, l, PackTarget{Kind: "global"}, boundFixture(t, l, "harbour", "port", `{"findRegex":"harbour"}`))
	host := strings.Replace(exportHost, `"name":"Harbour"`, `"name":"Harbour","assets":[{"uri":"embedded://art/scene.png"},{"uri":"__asset:art/scene.png"}]`, 1)
	archive, pic := draftMediaFixture(t, host)
	card, err := l.Import(archive)
	if err != nil {
		t.Fatal(err)
	}
	s, err := l.PackCardSources(card.ID, "")
	if err != nil || !s.CardMedia {
		t.Fatal("missing primary media consent", err)
	}
	req := PackCardRequest{CardID: card.ID, SourceID: s.SourceID, ResourceIDs: []string{s.Offers[0].ID}}
	if _, err := l.PreviewPackCard(req); err != errPackCardMedia {
		t.Fatal("bypassed consent", err)
	}
	req.CopyCardMedia = true
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Images != 1 {
		t.Fatal("same image should count once", err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil || bytes.Count(raw, []byte(imageURI("png", pic))) != 2 || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte("art/")) {
		t.Fatal("wrong image projection", err)
	}
	roundTrip, err := l.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if options, err := l.PackCardSources(roundTrip.ID, ""); err != nil || !options.CardMedia {
		t.Fatal("reimport skipped media consent", err)
	}
	for _, path := range []string{"../outside", "text.png", "missing.png"} {
		archive, _ := draftMediaFixture(t, strings.ReplaceAll(host, "art/scene.png", path))
		unsafe, err := l.Import(archive)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.PackCardSources(unsafe.ID, ""); err != errPackCardMedia {
			t.Fatal("unsafe media was offered", err)
		}
	}
}

func TestPackCardRejectUnsafeSources(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	v := boundFixture(t, l, "public", "port", `{"findRegex":"harbour"}`)
	addBound(t, l, PackTarget{Kind: "global"}, v)
	for _, bad := range []string{`"scriptGrants":{"chat":true}`, `"secretSlots":[]`, `"dshgo_export_sources":{"origin":"private"}`} {
		card, err := l.Import([]byte(strings.Replace(exportHost, `"vendor":9007199254740993`, bad, 1)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.PackCardSources(card.ID, ""); err != errPackCardUnsupported {
			t.Fatal("unsafe source was exported", err)
		}
	}
	card, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := l.ImportPack(t.Context(), exportFixture(t, cardFixture(t, "both.png")))
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "character", CardID: card.ID}, bad.Version)
	if _, err := l.PackCardSources(card.ID, ""); err != errPackCardMedia {
		t.Fatal("PNG carries another character", err)
	}
}

func TestPackCardAliasAndShadowing(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	_, pic := draftMediaFixture(t, exportHost)
	asset, err := l.ImportPack(t.Context(), exportFixture(t, pic))
	if err != nil {
		t.Fatal(err)
	}
	target := PackTarget{Kind: "global"}
	origin := addBound(t, l, target, asset.Version)
	raw, err := encodePack(authorObject(`{"formatVersion":1,"packId":"winner","packVersion":"1",
	 "dshgo":{"theme":{"background":"placeholder","title":"winner"}},
	 "references":[{"kind":"asset","source":"art","pointer":"/theme/background","localId":"scene"}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	winner, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	id := addBound(t, l, target, winner.Version)
	if _, err := l.PackCardSources(card.ID, ""); err != errPackCardUnsupported {
		t.Fatal("fell back to the shadowed theme", err)
	}
	editBound(t, l, target, PackEdit{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"art": origin}})
	s, err := l.PackCardSources(card.ID, "")
	if err != nil || s.Definitions != 2 || len(s.Offers) != 4 || !s.Offers[2].Required || s.Offers[2].ImageUse != "background" {
		t.Fatal("failed to resolve explicit alias", err)
	}
	req := PackCardRequest{CardID: card.ID, SourceID: s.SourceID, ResourceIDs: []string{s.Offers[2].ID}}
	p, err := l.PreviewPackCard(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = l.ExportPackCard(req, p.PreviewID)
	if err != nil || !bytes.Contains(raw, []byte(imageURI("png", pic))) || !bytes.Contains(raw, []byte(`"title":"winner"`)) || bytes.Contains(raw, []byte("hidden-")) {
		t.Fatal("wrong aliased image", err)
	}
}

func TestPackCardReserveLegacyIDs(t *testing.T) {
	r := cardExportResource{binding: "scope", local: "rules", pointers: []string{""}, ids: map[string]string{"": "row"}}
	plan := cardExportPlan{reserved: map[string]bool{}}
	base := plan.exportID("regex", r, 0)
	plan = cardExportPlan{reserved: map[string]bool{}}
	plan.ext = storyObject{"regex_scripts": []any{storyObject{"id": base}}}
	plan.own = storyObject{"state": storyObject{"rules": []any{storyObject{"id": base + "-1"}}}}
	plan.reserveIDs()
	if plan.exportID("regex", r, 0) != base+"-2" {
		t.Fatal("reused an existing identifier")
	}
}
