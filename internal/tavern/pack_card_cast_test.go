package tavern

import (
	"bytes"
	"strings"
	"testing"
)

func bindExportCast(t *testing.T, l *Library, target PackTarget, id, version, cast string) string {
	t.Helper()
	v, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot,
		`{"formatVersion":1,"packId":"` + id + `","packVersion":"` + version + `","dshgo":{"cast":` + cast + `}}`}))
	if err != nil {
		t.Fatal(err)
	}
	return addBound(t, l, target, v.Version)
}

func TestPackCardCastSelection(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	v := installedCast(t, l)
	scope := PackTarget{Kind: "character", CardID: host.ID}
	binding := addBound(t, l, scope, v)
	selectCast := func() PackCardRequest {
		t.Helper()
		options, err := l.PackCardSources(host.ID, "")
		if err != nil || options.Definitions != 1 || options.CardMedia || len(options.Offers) != 1 {
			t.Fatal("missing declaration", err)
		}
		offer := options.Offers[0]
		if offer.Kind != "cast" || !offer.Required || offer.Scope != "character" || offer.Entries != 1 ||
			offer.ID == "" || bytes.Contains(encoded(options), []byte("child")) {
			t.Fatal("unsafe cast offer")
		}
		return PackCardRequest{CardID: host.ID, SourceID: options.SourceID, ResourceIDs: []string{offer.ID}}
	}
	unmapped := selectCast()
	without := unmapped
	without.ResourceIDs = nil
	if _, err := l.PreviewPackCard(without); err != errPackCardSelection {
		t.Fatal("export without confirmation", err)
	}
	first, err := l.PreviewPackCard(unmapped)
	if err != nil || first.Cast != 1 {
		t.Fatal("unmapped declarations are already portable", err)
	}
	domain := v.Availability.DomainID
	pilot, err := l.ImportPackMember(v.Ref, "same", domain, "shelf-pilot")
	if err != nil {
		t.Fatal(err)
	}
	child, err := l.card(pilot.CharacterID)
	if err != nil {
		t.Fatal(err)
	}
	child.Name = "private-shelf-edit"
	if err := l.UpdateCard(child); err != nil {
		t.Fatal(err)
	}
	link := func(cast PackCast) {
		t.Helper()
		editBound(t, l, scope, PackEdit{Kind: "setCastImports", BindingID: binding,
			Imports: map[string]PackCastRef{"same": {cast.DomainID, cast.OperationID}}})
	}
	link(pilot)
	if raw, err := l.ExportPackCard(unmapped, first.PreviewID); err != errPackCardStale || raw != nil {
		t.Fatal("old preview survived rebinding", err)
	}
	req := selectCast()
	p, err := l.PreviewPackCard(req)
	if err != nil || p.Cast != 1 || p.Books+p.Entries+p.Images+p.Regexes != 0 {
		t.Fatal("cast counted as another resource", err)
	}
	raw, err := l.ExportPackCard(req, p.PreviewID)
	if err != nil || !bytes.Contains(raw, []byte(`"cast":[{"card":{"name":"Manifest child"},"id":"same"}]`)) {
		t.Fatal("lost original manifest", err)
	}
	for _, private := range []string{"Resource child", "private-shelf-edit", "castImports", domain, binding, pilot.CharacterID, pilot.OperationID, "dshgo_export_sources"} {
		if bytes.Contains(raw, []byte(private)) || bytes.Contains(encoded(p), []byte(private)) {
			t.Fatal("export included local authority or shelf content")
		}
	}
	if _, err := l.Import(raw); err != nil {
		t.Fatal("cannot reimport the standalone role", err)
	}
	resource, err := l.ImportPackCast(v.Ref, "same", domain, "resource")
	if err != nil {
		t.Fatal(err)
	}
	link(resource)
	if _, err := l.PackCardSources(host.ID, ""); err != errPackCardUnsupported {
		t.Fatal("standalone resource with the same id was mistaken for a member", err)
	}
	link(pilot)
	_, err = l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot,
		`{"formatVersion":1,"packId":"cast","packVersion":"two","dshgo":{"cast":[{"id":"same","card":{"name":"New"}}]}}`}))
	if err != nil {
		t.Fatal(err)
	}
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "two"})
	if _, err := l.PackCardSources(host.ID, ""); err != errPackCardUnsupported {
		t.Fatal("receipt for an older version reassigned", err)
	}
}

func TestPackCardCastScopes(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host, err := l.Import([]byte(strings.Replace(exportHost, `"v":1`, `"v":1,"cast":[{"id":"same","card":{"name":"Own"}}]`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	room, err := l.New(host.ID, "User", "")
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "global"}, boundFixture(t, l, "global", "Dock", `{"findRegex":"a","replaceString":"b","placement":[1]}`))
	check := func(chat, scope, name string, count int) {
		t.Helper()
		opts, err := l.PackCardSources(host.ID, chat)
		if err != nil {
			t.Fatal(err)
		}
		req := PackCardRequest{CardID: host.ID, ChatID: chat, SourceID: opts.SourceID}
		for _, offer := range opts.Offers {
			if offer.Kind == "cast" && (offer.Scope != scope || offer.Entries != count || !offer.Required) {
				t.Fatal("wrong role set offered")
			}
			req.ResourceIDs = append(req.ResourceIDs, offer.ID)
		}
		p, err := l.PreviewPackCard(req)
		if err != nil || p.Cast != count {
			t.Fatal("preview counted a shadowed or host role", err)
		}
		raw, err := l.ExportPackCard(req, p.PreviewID)
		if err != nil || !bytes.Contains(raw, []byte(name)) || bytes.Count(raw, []byte(`"id":"same"`)) != 1 {
			t.Fatal("cast was not replaced as a whole", err)
		}
	}
	check("", "", "Own", 0)
	v := installedCast(t, l)
	target := PackTarget{Kind: "character", CardID: host.ID}
	id := addBound(t, l, target, v)
	bindExportCast(t, l, PackTarget{Kind: "chat", CardID: host.ID, ChatID: room.ID}, "roster", "one",
		`[{"id":"same","card":{"name":"Crew"}},{"id":"new","card":{"name":"Observer"}}]`)
	check("", "character", "Manifest child", 1)
	check(room.ID, "chat", "Crew", 2)
	child, err := l.ImportPackMember(v.Ref, "same", v.Availability.DomainID, "pilot")
	if err != nil {
		t.Fatal(err)
	}
	editBound(t, l, target, PackEdit{Kind: "setCastImports", BindingID: id,
		Imports: map[string]PackCastRef{"same": {child.DomainID, child.OperationID}}})
	if _, err := l.PackCardSources(host.ID, room.ID); err != errPackCardUnsupported {
		t.Fatal("another declaration used a shadowed receipt", err)
	}
	check("", "character", "Manifest child", 1)
}

func TestPackCardCastInvalid(t *testing.T) {
	for name, cast := range map[string]string{
		"shape":      `{}`,
		"duplicate":  `[{"id":"crew","card":{"name":"A"}},{"id":"crew","card":{"name":"B"}}]`,
		"missing-id": `[{"card":{"name":"A"}}]`,
		"not-card":   `[{"id":"crew","card":{"name":42}}]`,
		"private":    `[{"id":"crew","card":{"name":"A","description":"password=synthetic"}}]`,
		"grant":      `[{"id":"crew","card":{"name":"A","extensions":{"scriptGrants":{"chat":true}}}}]`,
		"hidden":     `[{"id":"crew","card":{"name":"A","extensions":{"dshgo":{"state":{"schema":{"x-dsh-hidden":true}}}}}}]`,
		"mapping":    `[{"id":"crew","card":{"name":"A"},"characterId":"local"}]`,
		"asset":      `[{"id":"crew","card":{"name":"A","assets":[{"uri":"embedded://host.png"}]}}]`,
		"assetGrant": `[{"id":"crew","card":{"name":"A","assets":[{"uri":"slot","grants":{"script":true}}]}}]`,
		"remote":     `[{"id":"crew","card":{"name":"A","assets":[{"uri":"https://example.invalid/pic.png"}]}}]`,
		"sprite":     `[{"id":"crew","card":{"name":"A"},"sprites":"embedded://host.png"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			c, err := l.Import([]byte(exportHost))
			if err != nil {
				t.Fatal(err)
			}
			bindExportCast(t, l, PackTarget{Kind: "global"}, "m", "one", cast)
			want := errPackCardUnsupported
			if name == "asset" || name == "sprite" || name == "remote" {
				want = errPackCardMedia
			}
			if _, err := l.PackCardSources(c.ID, ""); err != want {
				t.Fatal("invalid cast offered", err)
			}
		})
	}
}
