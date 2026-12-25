package tavern

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecentSelectedLine(t *testing.T) {
	history := "\ufeff{}\r\n" + `{"mes":"earlier"}
{"mes":"<style>stylesheet</style><script>code</script># <b>Harbor</b>   [你好](discard)\n**船** &amp; {{incglobalvar::count}}","swipes":["unselected","pristine"],"swipe_id":1}
{"mes":"hidden","is_system":true}
{"mes":"system-text","extra":{"dshgo":{"chatJsonl":{"version":1,"role":"system","hidden":false}}}}`
	l, card, chat := searchChat(t, history)
	path, _ := l.path(card, chat.ID)
	const want = "Harbor 你好 船 & {{incglobalvar::count}}"
	check := func() {
		t.Helper()
		for _, query := range []string{"阿南", "  hARBor 你好 ", "船 &", ""} {
			rows, err := l.Recent(t.Context(), query)
			if err != nil || len(rows) != 1 || rows[0].Preview != want || rows[0].ChatID != chat.ID || rows[0].CardID != card {
				t.Fatalf("%q: %+v %v", query, rows, err)
			}
		}
		for _, query := range []string{"earlier", "hidden", "system-text", "unselected", "pristine", "stylesheet", "code", "discard"} {
			if rows, err := l.Recent(t.Context(), query); err != nil || rows == nil || len(rows) != 0 {
				t.Fatalf("unexpected match for %q: %+v %v", query, rows, err)
			}
		}
		if globals, err := l.globalVars(); err != nil || len(globals) != 0 {
			t.Fatal("executed preview macro", err)
		}
	}
	check()
	if _, err := os.Stat(path + ".tree"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("query created a tree", err)
	}
	tree, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	last := len(tree) - 1
	tree[last].System = true
	tree[last].Row["is_system"] = encoded(true)
	tree[last-1].Row["extra"] = encoded(map[string]any{"dshgo": map[string]any{"chatJsonl": map[string]any{"version": 1, "role": "character", "hidden": false}}})
	before := encoded(tree)
	if err := save(path+".tree", before); err != nil {
		t.Fatal(err)
	}
	check()
	if after, err := os.ReadFile(path + ".tree"); err != nil || !bytes.Equal(before, after) {
		t.Fatal("query changed the selection or metadata", err)
	}
	if _, err := l.Change(card, chat.ID, chat.Branches[1].Choices[0].Node, "select", ""); err != nil {
		t.Fatal(err)
	}
	if rows, err := l.Recent(t.Context(), "unselected"); err != nil || len(rows) != 1 || rows[0].Preview != "unselected" {
		t.Fatal(rows, err)
	}
	if rows, err := l.Recent(t.Context(), "harbor"); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestRecentGroupNameAndCurrentHost(t *testing.T) {
	l := Library{dir: t.TempDir()}
	host, err := l.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.NewGroup(host.ID, "", Group{Title: "Sea Crew", Activation: "manual", MaxSpeakersPerTurn: 1}, false)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := l.path(host.ID, chat.ID)
	tree, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	tree[0].Title = "航海日志"
	if err = save(path+".tree", encoded(tree)); err != nil {
		t.Fatal(err)
	}
	host.Name = "Émile"
	if err = l.UpdateCard(host); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"émile", "crew", "航海"} {
		rows, err := l.Recent(t.Context(), query)
		if err != nil || len(rows) != 1 || rows[0].Name != "Sea Crew" || rows[0].Title != "航海日志" || rows[0].Preview != "" {
			t.Fatal(query, rows, err)
		}
	}
	if old, err := l.Recent(t.Context(), "阿南"); err != nil || len(old) != 0 {
		t.Fatal(old, err)
	}
}

func TestRecentGlobalLimitAndFullSearch(t *testing.T) {
	l := Library{dir: t.TempDir()}
	if rows, err := l.Recent(t.Context(), ""); err != nil || rows == nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	var want []string
	for _, name := range []string{"Captain", "Guest"} {
		card, err := l.Import([]byte(`{"name":"` + name + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 6; i++ {
			line := "marker " + strings.Repeat("a", 1192) + "🐋tail"
			c, err := l.New(card.ID, "", "{}\n"+string(encoded(messageRow(name, line, false))))
			if err != nil {
				t.Fatal(err)
			}
			path, _ := l.path(card.ID, c.ID)
			at := time.Unix(int64(1000+i), 0)
			if err = os.Chtimes(path+".jsonl", at, at); err != nil {
				t.Fatal(err)
			}
			want = append(want, c.ID)
		}
	}
	var ordered []string
	for i := 5; i >= 0; i-- {
		pair := []string{want[i], want[i+6]}
		slices.Sort(pair)
		ordered = append(ordered, pair...)
	}
	for _, q := range []string{" \t", "TAIL"} {
		rows, err := l.Recent(t.Context(), q)
		n := 12
		if q != "TAIL" {
			n = 8
		}
		if err != nil || len(rows) != n {
			t.Fatal(len(rows), err)
		}
		for i, row := range rows {
			if row.ChatID != ordered[i] || row.UpdatedAt != int64(1005-i/2)*1000 || utf16Length(row.Preview) != 1199 {
				t.Fatalf("unexpected item %d: %s %d %d", i, row.ChatID, row.UpdatedAt, utf16Length(row.Preview))
			}
		}
	}
}

func TestRecentCancellationAndLimitBeforeReading(t *testing.T) {
	l, card, chat := searchChat(t, "{}\n"+`{"mes":"old"}`)
	path, _ := l.path(card, chat.ID)
	if err := save(path+".tree", []byte("broken")); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1, 0)
	if err := os.Chtimes(path+".tree", old, old); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if _, err := l.New(card, "", "{}"); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := l.Recent(t.Context(), ""); err != nil || len(rows) != 8 {
		t.Fatal(rows, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.Recent(ctx, "old"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := l.Recent(t.Context(), "old"); !errors.Is(err, errNode) {
		t.Fatal("must not fall back to the original", err)
	}
}

func TestRecentConcurrentCardEdits(t *testing.T) {
	l, id, _ := searchChat(t, "{}")
	if _, err := l.New(id, "", "{}"); err != nil {
		t.Fatal(err)
	}
	card, err := l.card(id)
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		for i := range 12 {
			card.Name = []string{"First", "Second"}[i%2]
			if err := l.UpdateCard(card); err != nil {
				finished <- err
				return
			}
		}
		finished <- nil
	}()
	for range 12 {
		rows, err := l.Recent(t.Context(), "")
		if err != nil || len(rows) != 2 || rows[0].Name != rows[1].Name {
			t.Errorf("inconsistent name within one scan: %v %v", rows, err)
			break
		}
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if rows, err := l.Recent(t.Context(), "second"); err != nil || len(rows) != 2 {
		t.Fatal("stale card name", rows, err)
	}
}

func TestRecentRejectsInvalidRoot(t *testing.T) {
	l, card, chat := searchChat(t, "{}\n"+`{"mes":"unselected"}`)
	path, _ := l.path(card, chat.ID)
	for _, header := range []node{{Row: fields{}, Next: -1}, {Deleted: true, Row: fields{}, Next: 1}, {Next: 1}} {
		if err := save(path+".tree", encoded(tree{header, {Row: fields{"mes": encoded("unselected")}}})); err != nil {
			t.Fatal(err)
		}
		if rows, err := l.Recent(t.Context(), ""); !errors.Is(err, errNode) {
			t.Fatal("invalid root produced a preview", rows, err)
		}
	}
}
