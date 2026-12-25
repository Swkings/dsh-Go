package tavern

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/tavern/deepseek"
)

func deepSeekArchive(t *testing.T, sessions map[string]string) (*deepseek.Archive, []deepseek.Summary) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "conversations.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(file)
	add := func(path, data string) {
		t.Helper()
		out, err := w.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(out, data); err != nil {
			t.Fatal(err)
		}
	}
	add("chat_session_index.json", `[{"id":"long","updated_at":"2026-11-15T00:00:00Z"}]`)
	for id, data := range sessions {
		add("chat_sessions/"+id+".json", data)
	}
	if err = errors.Join(w.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	archive, err := deepseek.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { archive.Close() })
	list, err := archive.List(t.Context())
	if err != nil || len(list) != len(sessions) {
		t.Fatal(list, err)
	}
	return archive, list
}

const deepSeekLong = `{"title":"  小满  🌊 ","current_message_id":6,"messages":[
  {"id":1,"role":"USER","inserted_at":"2026-11-02T11:00:00Z","fragments":[{"type":"REQUEST","content":"你以后叫小满"}]},
  {"id":2,"parent_id":1,"fragments":[{"type":"THINK","content":"想一想"},{"type":"RESPONSE","content":"好，我是小满"}]},
  {"id":3,"parent_id":2,"role":"USER","fragments":[{"type":"REQUEST","content":"在吗"}]},
  {"id":4,"parent_id":3,"fragments":[{"type":"TEMPLATE_RESPONSE","content":"换个话题吧"}]},
  {"id":5,"parent_id":4,"status":"FAILED","fragments":[]},
  {"id":6,"parent_id":5,"role":"USER","fragments":[{"type":"REQUEST","content":"还在吗"}]},
  {"id":7,"parent_id":3,"fragments":[{"type":"RESPONSE","content":"在的"}]},
  {"id":8,"parent_id":6,"fragments":[{"type":"RESPONSE","content":"后续"}]},
  {"id":9,"parent_id":7,"fragments":[{"type":"RESPONSE","content":"较早"}]},
  {"id":10,"parent_id":7,"fragments":[{"type":"RESPONSE","content":"较新"}]}
]}`
const deepSeekShort = `{"messages":[{"id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"今天几号"}]}]}`

func TestDeepSeekImportTree(t *testing.T) {
	a, list := deepSeekArchive(t, map[string]string{"long": deepSeekLong, "short": deepSeekShort})
	l := Library{dir: t.TempDir()}
	profile, err := l.SavePersona(Persona{Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.SetDefaultPersona(profile.ID); err != nil {
		t.Fatal(err)
	}
	found, err := l.DeepSeekImported(list)
	if err != nil || len(found) != 0 {
		t.Fatal(found, err)
	}
	result, err := l.ImportDeepSeek(t.Context(), a, []deepseek.Summary{list[1], list[0], list[0]})
	if err != nil || len(result) != 2 || result[0].SessionID != "short" || result[1].SessionID != "long" {
		t.Fatal(result, err)
	}
	reopened := Library{dir: l.dir}
	item := result[1]
	found, err = reopened.DeepSeekImported(list[:1])
	if err != nil || len(found) != 1 || found["long"] != item {
		t.Fatal(found, err)
	}
	if short, err := reopened.card(result[0].CardID); err != nil || short.Name != "DeepSeek 对话" {
		t.Fatal(short, err)
	}
	card, err := reopened.card(item.CardID)
	if err != nil || card.Name != "小满 🌊" || card.Description != "" || card.Greeting != "" || !strings.Contains(card.System, "接着最后一条") {
		t.Fatal(card, err)
	}
	if raw, format, err := l.ExportCard(item.CardID, true); err != nil || format != "json" || !bytes.Contains(raw, []byte(`"spec":"chara_card_v2"`)) {
		t.Fatal(format, err)
	}
	chat, err := reopened.Open(item.CardID, item.ChatID)
	want := []Message{{"user", "你以后叫小满"}, {"assistant", "好，我是小满"}, {"user", "在吗"}, {"user", "还在吗"}}
	if err != nil || chat.Title != card.Name || chat.User != "Ada" || !slices.Equal(chat.Messages, want) || len(chat.Continuations) != 1 || chat.Continuations[0].Preview != "后续" {
		t.Fatal(chat, err)
	}
	nodes, err := reopened.Tree(item.CardID, item.ChatID)
	if err != nil || len(nodes) != 9 || nodes[0].Speaker != "Ada" || nodes[0].At != "2026-11-02T11:00:00Z" || nodes[1].SpeakerID != item.CardID ||
		!nodes[3].Hidden || !nodes[3].Current || nodes[4].Current || !nodes[5].Current || nodes[5].Parent != nodes[3].Node {
		t.Fatal(nodes, err)
	}
	shelf, err := reopened.Shelf()
	if err != nil || len(shelf) != 2 {
		t.Fatal(shelf, err)
	}
	for _, entry := range shelf {
		if entry.Card.ID == item.CardID && entry.Chats[0].UpdatedAt != time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC).UnixMilli() {
			t.Fatal(entry)
		}
	}
	raw, err := reopened.Original(item.CardID, item.ChatID)
	if err != nil || !bytes.Contains(raw, []byte(`"reasoning":"想一想"`)) || !bytes.Contains(raw, []byte(`"sessionId":"long"`)) {
		t.Fatal(string(raw), err)
	}
	changed, err := reopened.Change(item.CardID, item.ChatID, nodes[4].Node, "select", "")
	if err != nil || changed.Messages[len(changed.Messages)-1].Content != "较新" {
		t.Fatal(changed, err)
	}
	if again, err := reopened.Original(item.CardID, item.ChatID); err != nil || !bytes.Equal(again, raw) {
		t.Fatal("changed original", err)
	}
}

func TestDeepSeekImportEmptySelection(t *testing.T) {
	a, list := deepSeekArchive(t, map[string]string{"selected": `{"current_message_id":1,"messages":[
		{"id":1,"status":"FAILED"},{"id":2,"parent_id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"另一次提问"}]},
		{"id":3,"parent_id":2,"fragments":[{"type":"RESPONSE","content":"后来的回答"}]}
	]}`})
	l := Library{dir: t.TempDir()}
	items, err := l.ImportDeepSeek(t.Context(), a, list)
	if err != nil {
		t.Fatal(err)
	}
	item := items[0]
	chat, err := l.Open(item.CardID, item.ChatID)
	if err != nil || len(chat.Messages) != 0 || len(chat.Continuations) != 1 {
		t.Fatal(chat, err)
	}
	got, err := l.Change(item.CardID, item.ChatID, chat.Continuations[0].Node, "select", "")
	if err != nil || len(got.Messages) != 2 || got.Messages[1].Content != "后来的回答" {
		t.Fatal(got, err)
	}
}

func TestDeepSeekImportRollbackAndConcurrency(t *testing.T) {
	a, list := deepSeekArchive(t, map[string]string{"long": deepSeekLong, "short": deepSeekShort})
	b, _ := deepSeekArchive(t, map[string]string{"long": deepSeekLong, "short": strings.Replace(deepSeekShort, "今天", "昨天", 1)})
	l := Library{dir: t.TempDir()}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.ImportDeepSeek(ctx, a, list); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := l.ImportDeepSeek(t.Context(), b, list); !errors.Is(err, deepseek.ErrChanged) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(l.dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	var wg sync.WaitGroup
	results := make([][]DeepSeekImported, 2)
	for i := range results {
		wg.Go(func() {
			got, err := l.ImportDeepSeek(t.Context(), a, list)
			if err != nil {
				t.Error(err)
			}
			results[i] = got
		})
	}
	wg.Wait()
	if !slices.Equal(results[0], results[1]) || len(results[0]) != 2 {
		t.Fatal(results)
	}
	if shelf, err := l.Shelf(); err != nil || len(shelf) != 2 {
		t.Fatal(shelf, err)
	}
	item := results[0][0]
	if err := l.DeleteChat(item.CardID, item.ChatID); err != nil {
		t.Fatal(err)
	}
	found, err := l.DeepSeekImported(list)
	if err != nil || len(found) != 1 || found["short"] != results[0][1] {
		t.Fatal(found, err)
	}
	again, err := l.ImportDeepSeek(t.Context(), a, list)
	if err != nil || again[0].CardID == item.CardID || again[0].ChatID == item.ChatID || again[1] != results[0][1] {
		t.Fatal(again, err)
	}
	if err = l.DeleteCharacter(again[0].CardID); err != nil {
		t.Fatal(err)
	}
	found, err = l.DeepSeekImported(list)
	if err != nil || len(found) != 1 || found["short"] != again[1] {
		t.Fatal(found, err)
	}
}

func TestDeepSeekExcerptBoundaries(t *testing.T) {
	for _, offset := range []int{38, 39, 40} {
		title := strings.Repeat("鲸", offset)
		body := strings.Repeat("鲸", 3960+offset)
		suffix := "🌊尾"
		session := `{"title":"` + title + suffix + `","messages":[
			{"id":1,"fragments":[{"type":"TEMPLATE_RESPONSE","content":"hidden"}]},
			{"id":2,"parent_id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"` + body + suffix + `"}]},
			{"id":3,"parent_id":2,"fragments":[{"type":"RESPONSE","content":"` + body + suffix + `"}]},
			{"id":4,"parent_id":3,"role":"USER","fragments":[{"type":"REQUEST","content":"` + strings.Repeat("a", 66000) + `"}]}
		]}`
		a, list := deepSeekArchive(t, map[string]string{"one": session})
		l := Library{dir: t.TempDir()}
		items, err := l.ImportDeepSeek(t.Context(), a, list)
		if err != nil {
			t.Fatal(err)
		}
		item := items[0]
		card, err := l.card(item.CardID)
		kept := ""
		if offset == 38 {
			kept = "🌊"
		}
		opening := body + kept + "…"
		if err != nil || card.Name != title+kept || card.Description != "这段对话最开始的内容，一直作为设定保留：\n\n用户："+opening+"\n\n你："+opening {
			t.Fatal("bad UTF-16 boundary", offset, err)
		}
		chat, err := l.Open(item.CardID, item.ChatID)
		if err != nil || chat.Title != title+suffix || chat.Messages[0].Content != body+suffix {
			t.Fatal("truncated original", offset, err)
		}
	}
}

func TestDeepSeekRecognizesMigratedSession(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `UPDATE chats SET metadata='{"dshgo":{"deepseek":{"version":1,"sessionId":"long"}}}' WHERE id='story'`)
	lib := Library{dir: t.TempDir()}
	preview, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	a, list := deepSeekArchive(t, map[string]string{"long": deepSeekLong})
	items, err := lib.ImportDeepSeek(t.Context(), a, list)
	want := DeepSeekImported{"long", legacyID("card", "card"), legacyID("chat", "story")}
	if err != nil || len(items) != 1 || items[0] != want {
		t.Fatal(items, err)
	}
	if current, err := lib.Open(want.CardID, want.ChatID); err != nil || current.Title != "出航" || current.Messages[0].Content != "借船" {
		t.Fatal("replaced migrated chat", err)
	}
}
