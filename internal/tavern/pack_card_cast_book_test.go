package tavern

import (
	"bytes"
	"testing"
)

func TestPackCardCastBook(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host, err := l.Import([]byte(exportHost))
	if err != nil {
		t.Fatal(err)
	}
	const members = `[{"id":"crew","card":{"name":"Pilot",
 "extensions":{"fav":false,"talkativeness":"0.75","world":"","regex_scripts":[],"depth_prompt":{"prompt":"member depth","depth":2,"role":1}},
 "character_book":{"name":"Private log","description":"Pilot's notes","scan_depth":9,"token_budget":500,"recursive_scanning":true,"extensions":{},
 "entries":[{"id":7,"keys":["red"],"secondary_keys":["light"],"content":"member east","enabled":true,"insertion_order":130,
 "case_sensitive":false,"position":"before_char","extensions":{"triggers":["normal"],"position":0,"depth":2,"sticky":1}},
 {"id":"host","content":"member west","enabled":false,"priority":1,"use_regex":false,"extensions":{}}]}}},
 {"id":"mate","card":{"name":"Mate","character_book":{"entries":[{"id":7,"content":"other member"}]}}}]`
	scope := PackTarget{Kind: "character", CardID: host.ID}
	binding := bindExportCast(t, l, scope, "ship", "one", members)
	view, err := l.Bindings(scope)
	if err != nil {
		t.Fatal(err)
	}
	cast, err := l.ImportPackMember(view.Bindings[0].PackRef, "crew", view.Token.DomainID, "adopt")
	if err != nil {
		t.Fatal(err)
	}
	child, err := l.card(cast.CharacterID)
	if err != nil || child.Talkativeness != 0.75 {
		t.Fatal("lost original talkativeness", err)
	}
	child.Name = "local rename"
	if err := l.UpdateCard(child); err != nil {
		t.Fatal(err)
	}
	editBound(t, l, scope, PackEdit{Kind: "setCastImports", BindingID: binding, Imports: map[string]PackCastRef{"crew": {cast.DomainID, cast.OperationID}}})
	options, err := l.PackCardSources(host.ID, "")
	if err != nil || len(options.Offers) != 1 || options.Offers[0].Kind != "cast" || !options.Offers[0].Required || options.Offers[0].Entries != 2 {
		t.Fatal("member books must not appear as separate resources", err)
	}
	req := PackCardRequest{CardID: host.ID, SourceID: options.SourceID, ResourceIDs: []string{options.Offers[0].ID}}
	preview, err := l.PreviewPackCard(req)
	if err != nil || preview.Cast != 2 || preview.Books != 0 || preview.Entries != 0 || bytes.Contains(encoded([]any{options, preview}), []byte("member")) {
		t.Fatal("wrong preview", err)
	}
	out, err := l.ExportPackCard(req, preview.PreviewID)
	if err != nil || bytes.Contains(out, []byte("local rename")) || bytes.Contains(out, []byte(binding)) {
		t.Fatal("exported local state", err)
	}
	data := authorObject(string(out))["data"].(storyObject)
	original := authorObject(exportHost)["data"].(storyObject)
	got, _ := stateLookup(data, []string{"extensions", "dshgo", "cast"})
	if !stateEqual(got, storyJSON([]byte(members))) || !stateEqual(data["character_book"], original["character_book"]) {
		t.Fatal("book, IDs, order or member settings changed")
	}
}

func TestPackCardCastBookRefuses(t *testing.T) {
	for name, field := range map[string]string{
		"book-link":       `"extensions":{"world":"local name"}`,
		"helper":          `"extensions":{"tavern_helper":{"scripts":[]}}`,
		"regex":           `"extensions":{"regex_scripts":[{"findRegex":"x","replaceString":"y"}]}`,
		"arbitrary":       `"extensions":{"vendor":{"history":"shelf"}}`,
		"wrong-depth":     `"extensions":{"depth_prompt":{"prompt":"x","depth":4.5}}`,
		"script":          `"extensions":{"depth_prompt":{"prompt":"<script>synthetic</script>"}}`,
		"depth-secret":    `"extensions":{"depth_prompt":{"prompt":"password=synthetic"}}`,
		"depth-private":   `"extensions":{"depth_prompt":{"prompt":"x","variables":{}}}`,
		"book-settings":   `"character_book":{"entries":[],"extensions":{"path":"private"}}`,
		"malformed":       `"character_book":{"entries":["bad"]}`,
		"map":             `"character_book":{"entries":{"key":{"content":"old"}}}`,
		"duplicate":       `"character_book":{"entries":[{"id":1},{"id":"1"}]}`,
		"grant":           `"character_book":{"entries":[{"extensions":{"permissions":[]}}]}`,
		"auto":            `"character_book":{"entries":[{"extensions":{"automation_id":"tool"}}]}`,
		"payload":         `"character_book":{"entries":[{"extensions":{"sticky":{"history":true}}}]}`,
		"secret":          `"character_book":{"entries":[{"enabled":false,"content":"password=synthetic"}]}`,
		"event":           `"character_book":{"entries":[{"content":"<div onclick='synthetic'>a</div>"}]}`,
		"unsupported-key": `"character_book":{"entries":[{"keys":["["],"use_regex":true}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			c, err := l.Import([]byte(exportHost))
			if err != nil {
				t.Fatal(err)
			}
			bindExportCast(t, l, PackTarget{Kind: "global"}, "cast", "v", `[{"id":"ok","card":{"name":"OK"}},{"id":"bad","card":{"name":"B",`+field+`}}]`)
			if view, err := l.PackCardSources(c.ID, ""); err != errPackCardUnsupported || len(view.Offers) != 0 {
				t.Fatal("unsafe or partially exported cast", err)
			}
		})
	}
}
