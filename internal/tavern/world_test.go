package tavern

import (
	"bytes"
	"strings"
	"testing"
)

func TestWorldChatScope(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	c, err := lib.Import(cardFixture(t, "v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(c.ID, "游客", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := lib.New(c.ID, "游客", "")
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"name":"新书","entries":{"1":{"key":["灯塔"],"content":"欢迎 {{user}}","position":1,"extension":{"x":1}}}}`)
	id, err := lib.ImportBook(raw)
	if err != nil {
		t.Fatal(err)
	}
	if exported, err := lib.ExportBook(c.ID, id); err != nil || !bytes.Equal(raw, exported) {
		t.Fatal("changed export", err)
	}
	if _, err := lib.ImportBook([]byte(`{"entries":null}`)); err == nil {
		t.Fatal("invalid entry accepted")
	}
	if err = lib.UseBook(c.ID, chat.ID, id, true); err != nil {
		t.Fatal(err)
	}
	prompt := func(chat Chat) string {
		t.Helper()
		reopened := Library{dir: lib.dir}
		path, err := reopened.path(c.ID, chat.ID)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		_, books, err := reopened.loadBooks(c.ID, tree, false)
		if err != nil {
			t.Fatal(err)
		}
		var text []string
		turn := newMacros(macroCard{Card: c}, chat.User)
		messages, _, err := turn.worldPrompt(t.Context(), tree, chat, "灯塔", books)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range messages {
			text = append(text, m.Content)
		}
		return strings.Join(text, "\n")
	}
	if got := prompt(chat); !strings.Contains(got, "世界书正文") || !strings.Contains(got, "欢迎 游客") || strings.Contains(got, "@@depth") {
		t.Error(got)
	}
	if got := prompt(other); strings.Contains(got, "欢迎 游客") {
		t.Error("enabled on unrelated chat")
	}
	for _, book := range []string{id, embeddedBook} {
		if err = lib.UseBook(c.ID, chat.ID, book, false); err != nil {
			t.Fatal(err)
		}
	}
	if got := prompt(chat); strings.Contains(got, "欢迎 游客") || strings.Contains(got, "世界书正文") {
		t.Error("disabled content", got)
	}
}

func TestWorldDepthAndDisabled(t *testing.T) {
	b, err := parseBook([]byte(`{"entries":[{"keys":["dock"],"enabled":true,"insertion_order":20,"content":"Insert","extensions":{"position":4,"role":1,"depth":1}},{"keys":["dock"],"content":"Hidden","enabled":false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	turn := newMacros(macroCard{Card: Card{Name: "Keeper"}}, "Guest")
	messages, _, err := turn.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{User: "Guest"}, "dock", []worldBook{b})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 || messages[1] != (Message{"user", "Insert"}) || strings.Contains(messages[0].Content, "Hidden") {
		t.Fatal(messages)
	}
}
