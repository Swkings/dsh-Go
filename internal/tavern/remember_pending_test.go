package tavern

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// Native remember validates UTF-16 units, not encoded bytes or runes.
func TestRememberPendingArguments(t *testing.T) {
	text, key := strings.Repeat("🌊", 2048), strings.Repeat("🏠", 64)
	keys := slices.Repeat([]string{key}, 16)
	call := func(body string, words []string) []byte { return encoded(storyObject{"text": body, "keywords": words}) }
	if got, ok := parseRememberCandidate(call(text, keys)); !ok || got.text != text || !slices.Equal(got.keywords, keys) {
		t.Fatal("Dart length boundary or duplicate keywords changed")
	}
	if got, ok := parseRememberCandidate([]byte(`{"keywords":["  "],"text":"\n"}`)); !ok || got.text != "\n" || got.keywords[0] != "  " {
		t.Fatal("trimmed a literal")
	}
	for _, raw := range [][]byte{
		call("password=", keys), call(text, []string{"password="}),
		call("", keys), call(text+"x", keys), call(text, append(keys, key)), call(text, []string{key + "x"}), call(text, []string{}), call(text, []string{""}),
		[]byte(`{"text":"x"}`), []byte(`{"text":null,"keywords":["y"]}`), []byte(`{"text":"x","keywords":[1]}`),
		[]byte(`{"Text":"x","keywords":["y"]}`), []byte(`{"text":"x","keywords":["y"],"enabled":true}`),
		[]byte(`{"text":"x","text":"y","keywords":["z"]}`), []byte(`{"text":"x","keywords":["z"]} {}`),
	} {
		if _, ok := parseRememberCandidate(raw); ok {
			t.Fatal("invalid proposal accepted")
		}
	}
}

func readRememberPanel(t *testing.T, l *Library, card, id string) RememberPanel {
	t.Helper()
	out, err := l.Remember(card, id)
	if err != nil || out.Revision == "" {
		t.Fatal("unavailable proposal manager", err)
	}
	return out
}

// Mirror the model's final transaction without making an extra model call.
func stageRememberReply(t *testing.T, l *Library, card, id string, n int) int {
	t.Helper()
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	source := doc.append(doc.leaf(), messageRow("Guide", "reply", false))
	doc.stageRemember(source, slices.Repeat([]rememberCandidate{{text: "private-fact", keywords: []string{"private-key"}}}, n))
	if doc.rememberCount() != n || save(path+".tree", encoded(doc)) != nil {
		t.Fatal("reply and candidates did not persist together")
	}
	return source
}

func TestRememberPendingDecisions(t *testing.T) {
	l, card, id := directorLibrary(t, `{"spec":"chara_card_v3","data":{"name":"Guide"}}`, "")
	panel := func() RememberPanel { return readRememberPanel(t, l, card, id) }
	initial := panel()
	if initial.Enabled || len(initial.Proposals)+len(initial.Facts) != 0 {
		t.Fatal("collection enabled on an empty chat")
	}
	if err := l.SetRemember(card, id, true, initial.Revision); err != nil {
		t.Fatal(err)
	}
	if err := l.SetRemember(card, id, false, initial.Revision); err != errRememberStale {
		t.Fatal("stale collection change", err)
	}
	source := stageRememberReply(t, l, card, id, 3)
	if source != 1 {
		t.Fatal("expected empty chat before reply")
	}
	l.Close()
	l = &Library{dir: l.dir}
	t.Cleanup(l.Close)
	p := panel()
	if !p.Enabled || len(p.Proposals) != 3 || len(p.Facts) != 0 || p.Proposals[0].Source != source {
		t.Fatal("lost proposals")
	}
	first, second := p.Proposals[0].ID, p.Proposals[1].ID
	if first == second || first == "" {
		t.Fatal("same body was not independently reviewable")
	}
	if _, err := l.SetDirectorMemory(card, id, true); err != errDirectorMemoryUnavailable {
		t.Fatal("pending proposals counted as facts", err)
	}
	if err := l.DecideRemember(card, id, first, "reject", p.Revision); err != nil {
		t.Fatal(err)
	}
	if err := l.DecideRemember(card, id, second, "accept", p.Revision); err != errRememberStale {
		t.Fatal("stale preview changed another proposal", err)
	}
	if err := l.DecideRemember(card, id, first, "accept", panel().Revision); err != errRememberUnavailable {
		t.Fatal("rejected proposal revived", err)
	}
	if err := l.DecideRemember(card, id, second, "accept", panel().Revision); err != nil {
		t.Fatal(err)
	}
	p = panel()
	if len(p.Proposals) != 1 || len(p.Facts) != 1 || p.Facts[0].ID != second || p.Facts[0].Text != "private-fact" ||
		!slices.Equal(p.Facts[0].Keywords, []string{"private-key"}) {
		t.Fatal("accept affected a sibling or lost text")
	}
	header, err := l.Director(card, id)
	if err != nil || header.MemoryEnabled || header.MemoryCount != 1 {
		t.Fatal("accept enabled memory reading", err)
	}
	chat, err := l.Open(card, id)
	if err != nil {
		t.Fatal(err)
	}
	original, err := l.Original(card, id)
	if err != nil {
		t.Fatal(err)
	}
	export, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{encoded(header), encoded(chat), original, export} {
		if bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte(second)) || bytes.Contains(raw, []byte(p.Proposals[0].ID)) {
			t.Fatal("memory or proposal appeared outside its manager")
		}
	}
	if _, err = l.SetDirectorMemory(card, id, true); err != nil {
		t.Fatal(err)
	}
	if err = l.DecideRemember(card, id, p.Proposals[0].ID, "accept", p.Revision); err != errRememberStale {
		t.Fatal("read grant changed under approval", err)
	}
	if err = l.SetRemember(card, id, false, panel().Revision); err != nil {
		t.Fatal(err)
	}
	p = panel()
	if p.Enabled || len(p.Proposals) > 0 || len(p.Facts) != 1 {
		t.Fatal("turning off collection changed a separate permission")
	}
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil || len(doc.withRemembered(nil, source, 0)) != 1 {
		t.Fatal("confirmed fact not available to authorized path", err)
	}
	if err = l.DecideRemember(card, id, second, "forget", p.Revision); err != nil {
		t.Fatal(err)
	}
	after, err := l.Director(card, id)
	if err != nil || after.MemoryCount != 0 || !after.MemoryEnabled {
		t.Fatal("forget changed reading grant or retained fact", err)
	}
	if err = l.SetRemember(card, id, true, panel().Revision); err != nil {
		t.Fatal(err)
	}
	p = panel()
	if len(p.Proposals)+len(p.Facts) != 0 {
		t.Fatal("re-enabled collection revived private rows")
	}
}

func TestRememberPendingSourceLifetime(t *testing.T) {
	for _, op := range []string{"edit", "delete", "undo"} {
		t.Run(op, func(t *testing.T) {
			l, card, id := directorLibrary(t, directorCardJSON, "")
			panel := func() RememberPanel { return readRememberPanel(t, l, card, id) }
			if err := l.SetRemember(card, id, true, panel().Revision); err != nil {
				t.Fatal(err)
			}
			source := stageRememberReply(t, l, card, id, 2)
			p := panel()
			if err := l.DecideRemember(card, id, p.Proposals[0].ID, "accept", p.Revision); err != nil {
				t.Fatal(err)
			}
			p = panel()
			pending := p.Proposals[0].ID
			if _, err := l.Change(card, id, source, "branch", "new answer"); err != nil {
				t.Fatal(err)
			}
			off := panel()
			if len(off.Proposals)+len(off.Facts) != 0 {
				t.Fatal("private content crossed branches")
			}
			if err := l.DecideRemember(card, id, pending, "accept", off.Revision); err != errRememberUnavailable {
				t.Fatal("accepted inactive branch", err)
			}
			if _, err := l.Change(card, id, source, "select", ""); err != nil {
				t.Fatal(err)
			}
			if err := l.DecideRemember(card, id, pending, "accept", p.Revision); err != errRememberStale {
				t.Fatal("replayed decision after branch switch", err)
			}
			if _, err := l.Change(card, id, source, "name", "renamed"); err != nil {
				t.Fatal(err)
			}
			p = panel()
			if len(p.Proposals) != 1 || len(p.Facts) != 1 {
				t.Fatal("branch rename invalidated the body")
			}
			var err error
			switch op {
			case "edit":
				_, err = l.Change(card, id, source, "edit", "reply")
			case "delete":
				_, err = l.DeleteMessage(card, id, source)
			case "undo":
				batch, e := l.DeleteFrom(card, id, 1)
				if e != nil {
					t.Fatal(e)
				}
				_, err = l.UndoDeleteFrom(card, id, batch.Token)
			}
			if err != nil {
				t.Fatal(err)
			}
			next := panel()
			if len(next.Proposals)+len(next.Facts) != 0 {
				t.Fatal("source revision did not invalidate both records")
			}
			if err = l.DecideRemember(card, id, pending, "accept", next.Revision); err != errRememberUnavailable {
				t.Fatal("invalidated proposal revived", err)
			}
		})
	}
}

func TestRememberPendingIsolation(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "{}\n"+`{"mes":"text","extra":{"dshgo":{"remember":{"enabled":true},"tavernState":{"variables":{"remember":true}}}}}`)
	p := readRememberPanel(t, l, card, id)
	if p.Enabled {
		t.Fatal("portable data granted collection")
	}
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	proposals := []rememberCandidate{{text: "new", keywords: []string{"new"}}}
	doc.stageRemember(doc.leaf(), proposals)
	if doc[0].Remember != nil {
		t.Fatal("disabled proposal constructed")
	}
	doc[0].Remember = &rememberCollection{Enabled: true}
	doc[0].Memories = &directorMemories{BookID: "old", Facts: []directorMemory{{ID: "old", Source: doc.leaf(), Entry: []byte(`{"content":"old-fact","key":["old-key"]}`)}}}
	user := doc.append(doc.leaf(), messageRow("user", "input", true))
	doc.stageRemember(user, proposals)
	source := doc.append(user, messageRow("Guide", "reply", false))
	doc.stageRemember(1, proposals)
	doc[source].ProtectedState = true
	doc.stageRemember(source, proposals)
	if len(doc[0].Remember.Pending) != 0 {
		t.Fatal("nonfinal or protected source used")
	}
	doc[source].ProtectedState = false
	doc.stageRemember(source, proposals)
	if save(path+".tree", encoded(doc)) != nil {
		t.Fatal("save fixture")
	}
	p = readRememberPanel(t, l, card, id)
	if len(p.Proposals) != 1 || len(p.Facts) != 0 || bytes.Contains(encoded(p), []byte("old-")) {
		t.Fatal("migrated fact reached proposal manager")
	}
	if err = l.DecideRemember(card, id, "old", "forget", p.Revision); err != errRememberUnavailable {
		t.Fatal("old fact managed without authority", err)
	}
	if err = l.DecideRemember(card, id, p.Proposals[0].ID, "accept", p.Revision); err != nil {
		t.Fatal(err)
	}
	if len(readRememberPanel(t, l, card, id).Facts) != 1 {
		t.Fatal("new fact not independently managed")
	}
	if info, err := l.Director(card, id); err != nil || info.MemoryCount != 2 {
		t.Fatal("old fact was overwritten", err)
	}
}
