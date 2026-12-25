package tavern

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestGroupPlans(t *testing.T) {
	g := Group{Activation: "natural", MaxSpeakersPerTurn: 3}
	r := groupRoster{Group: &g, cards: map[string]macroCard{}}
	for i, name := range []string{"Aster Shared Shared", "Beryl Shared", "Cormorant", "D"} {
		id := string(rune('A' + i))
		r.cards[id] = macroCard{Card: Card{ID: id, Name: name}}
		g.Members = append(g.Members, GroupMember{CharacterID: id, Muted: i == 3})
	}
	history := tree{{Row: fields{}}}
	leaf, draws := 0, 0
	check := func(input, explicit, expect string, drawCount int) {
		t.Helper()
		plan, err := r.plan(history, leaf, input, explicit, func() float64 { draws++; return .75 })
		var ids string
		for _, m := range plan {
			ids += m.CharacterID
		}
		if err != nil || ids != expect || draws != drawCount {
			t.Fatalf("%s %q: %v, draws %d, %v", g.Activation, input, ids, draws, err)
		}
	}
	check("(Cormorant) Beryl shared! SHARED.", "", "CBA", 6)
	leaf = history.append(leaf, messageRow(r.cards["A"].Name, "shared ASTER cormorant", false))
	history[leaf].SpeakerID = "A"
	check("", "", "BC", 11)
	check("你好，鲸鱼！", "", "C", 18)
	g.Activation = "listOrder"
	g.MaxSpeakersPerTurn = 2
	check("go", "", "AB", 18)
	check("", "", "AB", 18)
	g.Activation = "manual"
	check("only me", "", "", 18)
	check("", "D", "D", 18)
	g.Activation = "director"
	if _, err := r.plan(history, leaf, "input", "", nil); err == nil || err.Error() != "tavern/group-director-unavailable" {
		t.Fatal(err)
	}
	check("", "A", "A", 18)
	g.Activation = "randomPool"
	for i, id := range []string{"C", "B", "A", "C", "C"} {
		text := ""
		if i == 0 || i == 4 {
			text = "new user"
			leaf = history.append(leaf, messageRow("User", text, true))
		}
		check(text, "", id, 19+i)
		leaf = history.append(leaf, messageRow(r.cards[id].Name, "reply", false))
		history[leaf].SpeakerID = id
	}
}

func TestGroupTurnHTTP(t *testing.T) {
	lib, host, chat := groupTurnFixture(t, "listOrder")
	id := chat.ID
	ctx := t.Context()
	p, err := lib.ImportPreset("Group", []byte(`{
		"main_prompt":"MAIN {{char}} {{model}} {{lastGenerationType}}",
		"new_group_chat_prompt":"NEW {{group}}",
		"group_nudge_prompt":"NEXT {{char}};ALL {{charIfNotGroup}};ACTIVE {{groupNotMuted}}"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetPrompts(host, id, PromptChoice{PresetID: p.ID}); err != nil {
		t.Fatal(err)
	}
	type request struct {
		Model    string
		Messages []Message
	}
	observed := make(chan request, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "/"+req.Model+"/chat/completions" {
			t.Error("wrong model endpoint")
		}
		if req.Model == "helper" && r.Header.Get("Authorization") != "" {
			t.Error("helper inherited primary credentials")
		}
		observed <- req
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"RAW\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	main, helper := Channel{Model: "main", Endpoint: server.URL + "/main", Key: "test"}, Channel{Model: "helper", Endpoint: server.URL + "/helper"}
	if _, err = lib.Generate(ctx, host, id, "bad", main, nil); err == nil || err.Error() != "tavern/group-requires-send" {
		t.Fatal(err)
	}
	var progress []GroupProgress
	result, err := lib.GroupSend(ctx, host, id, "Q {{char}} {{incvar::q}}", "", main, helper, func(e GroupProgress) {
		progress = append(progress, e)
		if e.Name == "Beta" && e.Delta == "" && e.Completed == 1 {
			got, err := lib.Open(host, id)
			if err != nil || len(got.Messages) != 2 || got.Messages[1].Content != "Alpha_SAVED" {
				t.Fatal("first character not saved before next request", err)
			}
			if _, err = lib.GroupSend(ctx, host, id, "busy", "", main, helper, nil); err == nil || err.Error() != "tavern/chat-busy" {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Messages, []Message{{"user", "Q Alpha 1"}, {"assistant", "Alpha_SAVED"}, {"assistant", "Beta_SAVED"}}) {
		t.Fatal(result.Messages)
	}
	if len(progress) != 6 {
		t.Fatal(progress)
	}
	for i, name := range []string{"Alpha", "Beta"} {
		member := chat.Group.Members[i]
		if view := result.Branches[i+1].Display; view == nil || *view != name+"_"+name+"_VIEW" {
			t.Fatal("wrong actor display regex", result.Branches)
		}
		if result.Branches[i+1].SpeakerID != member.CharacterID {
			t.Fatal("missing speaker")
		}
		for j, delta := range []string{"", "RAW", ""} {
			want := GroupProgress{CharacterID: member.CharacterID, Name: name, UserSaved: true, Delta: delta, Total: 2, Completed: i + j/2}
			if progress[i*3+j] != want {
				t.Fatal(progress)
			}
		}
		req := <-observed
		body := string(encoded(req.Messages))
		for _, part := range []string{"WI_Alpha", "WI_Beta", "WI_Muted", "DESC_" + name, "MAIN " + name + " " + member.ModelRole + " normal", "NEW Alpha, Beta, Muted", "NEXT " + name + ";ALL Alpha, Beta, Muted;ACTIVE Alpha, Beta"} {
			if !strings.Contains(body, part) {
				t.Fatalf("missing %s in %s", part, body)
			}
		}
		if strings.Contains(body, "DO_NOT_USE_HOST") || strings.Count(body, "Q Alpha 1") != 1 || req.Model != member.ModelRole {
			t.Fatal(body)
		}
		if i == 1 && !slices.Contains(req.Messages, Message{"assistant", "Alpha: Alpha_SAVED"}) {
			t.Fatal(req.Messages)
		}
	}
	if _, err = lib.Regenerate(ctx, host, id, result.Branches[2].Node, main, nil); err == nil || err.Error() != "tavern/group-requires-send" {
		t.Fatal(err)
	}
	retry, err := lib.GroupRegenerate(ctx, host, id, result.Branches[2].Node, main, helper, func(string) {})
	if err != nil || len(retry.Messages) != 3 || len(retry.Branches[2].Choices) != 2 || retry.Branches[2].SpeakerID != result.Branches[2].SpeakerID {
		t.Fatal("wrong branch", err)
	}
	if req := <-observed; req.Model != "helper" || !strings.Contains(string(encoded(req.Messages)), "MAIN Beta helper regenerate") {
		t.Fatal(req)
	}
}

func TestGroupTurnManual(t *testing.T) {
	lib, host, chat := groupTurnFixture(t, "manual")
	ctx := t.Context()
	got, err := lib.GroupSend(ctx, host, chat.ID, "only user", "", Channel{}, Channel{}, nil)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].Content != "only user" {
		t.Fatal(got.Messages, err)
	}
	if _, err = lib.GroupSend(ctx, host, chat.ID, "not saved", host, Channel{}, Channel{}, nil); !errors.Is(err, errGroupSpeaker) {
		t.Fatal(err)
	}
	main, prompts := promptModel(t)
	muted := chat.Group.Members[2].CharacterID
	got, err = lib.GroupSend(ctx, host, chat.ID, "", muted, main, Channel{}, func(e GroupProgress) {
		if e.UserSaved || e.Name != "Muted" || e.Total != 1 {
			t.Fatal(e)
		}
	})
	if err != nil || len(got.Messages) != 2 || got.Branches[1].SpeakerID != muted {
		t.Fatal(got.Messages, err)
	}
	if req := <-prompts; !strings.Contains(req[0].Content, "DESC_Muted") {
		t.Fatal(req)
	}
}

func TestGroupTurnInterruption(t *testing.T) {
	for _, mode := range []string{"first", "later", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			lib, host, chat := groupTurnFixture(t, "listOrder")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "first" || mode == "later" && strings.HasPrefix(r.URL.Path, "/fail") {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"RAW\"}}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			channel := Channel{Endpoint: server.URL, Model: "main"}
			helper := Channel{Endpoint: server.URL + "/fail", Model: "helper"}
			completed := 0
			_, err := lib.GroupSend(ctx, host, chat.ID, "Q", "", channel, helper, func(p GroupProgress) {
				if p.Name == "Beta" && p.Delta != "" {
					cancel()
				}
				completed = p.Completed
			})
			if err == nil || mode == "cancel" && !errors.Is(err, context.Canceled) || mode != "cancel" && err.Error() != "tavern/model-http-401" {
				t.Fatal(err)
			}
			want := []Message{{"user", "Q"}}
			if mode != "first" {
				want = append(want, Message{"assistant", "Alpha_SAVED"})
			}
			got, err := lib.Open(host, chat.ID)
			if err != nil || !slices.Equal(got.Messages, want) || completed != len(want)-1 {
				t.Fatal(got.Messages, err, completed)
			}
		})
	}
}

func TestGroupTurnMissingModel(t *testing.T) {
	lib, host, chat := groupTurnFixture(t, "listOrder")
	ctx := t.Context()
	var frames []GroupProgress
	_, err := lib.GroupSend(ctx, host, chat.ID, "Q", "", Channel{}, Channel{}, func(p GroupProgress) { frames = append(frames, p) })
	if err == nil || err.Error() != "tavern/group-model" || len(frames) != 1 || !frames[0].UserSaved || frames[0].Completed != 0 {
		t.Fatal(err, frames)
	}
	main, prompts := promptModel(t)
	got, err := lib.GroupSend(ctx, host, chat.ID, "", chat.Group.Members[0].CharacterID, main, Channel{}, func(p GroupProgress) {
		if p.UserSaved {
			t.Fatal("empty input appended a second user message")
		}
	})
	if err != nil || !slices.Equal(got.Messages, []Message{{"user", "Q"}, {"assistant", "next"}}) {
		t.Fatal(err, got.Messages)
	}
	<-prompts
}
