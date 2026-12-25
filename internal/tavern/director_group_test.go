package tavern

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type directorGroupRound struct {
	lib                    *Library
	host, id               string
	main, helper           Channel
	alpha, beta            string
	plans, replies, recent atomic.Int32
}

// Exercise both wire formats. The helper also voices Beta, so the model
// name alone cannot distinguish a planning call from an actor's reply.
func newDirectorGroupRound(t *testing.T, limit int, duplicate bool, failAt int32) *directorGroupRound {
	t.Helper()
	lib, host, chat := groupTurnFixture(t, "director")
	group := chat.Group
	group.MaxSpeakersPerTurn = limit
	if _, err := lib.SetGroup(host, chat.ID, *group); err != nil {
		t.Fatal(err)
	}
	g := &directorGroupRound{lib: lib, host: host, id: chat.ID, alpha: group.Members[0].CharacterID, beta: group.Members[1].CharacterID}
	events := []DirectorEvent{
		{Name: "group.speaker", Data: "not JSON"},
		{Name: "other", Data: string(encoded(map[string]string{"characterId": g.alpha}))},
	}
	ids := []string{"unknown", group.Members[2].CharacterID, g.beta}
	if duplicate {
		ids = append(ids, g.beta)
	}
	for _, id := range append(ids, g.alpha) {
		events = append(events, DirectorEvent{Name: "group.speaker", Data: string(encoded(map[string]string{"characterId": id}))})
	}
	args := DirectOutput{Suggestions: []DirectorSuggestion{{Text: "a"}, {Text: "b"}, {Text: "c"}}, Prefetch: []DirectorReference{}, Events: events}
	response := directMessage(directWireCall(string(encoded(args))))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []Message
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.Tools) != 0 {
			var input directorInput
			if req.Model != "helper" || len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil ||
				len(input.Group) != 3 || len(input.Recent) == 0 {
				t.Error("director did not receive the group and history on the helper channel")
			}
			g.recent.Store(int32(len(input.Recent)))
			g.plans.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, response)
			return
		}
		if g.replies.Add(1) == failAt {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"RAW\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	t.Cleanup(lib.Close)
	g.main = Channel{Endpoint: server.URL, Model: "main"}
	g.helper = Channel{Endpoint: server.URL, Model: "helper"}
	chat, err := lib.GroupSend(t.Context(), host, chat.ID, "source", "", g.main, g.helper, func(GroupProgress) {})
	if err != nil || !slices.Equal(chat.Messages, []Message{{"user", "source"}}) || g.replies.Load() != 0 || g.plans.Load() != 0 {
		t.Fatal("no plan must only persist the user", chat.Messages, err)
	}
	state, err := lib.RunDirector(t.Context(), host, chat.ID, g.helper)
	if err != nil || state.Output == nil || state.Stale || state.Enabled || !slices.Equal(state.Output.Events, events) || g.plans.Load() != 1 {
		t.Fatal("manual proposal", state, err)
	}
	return g
}

func (g *directorGroupRound) send(t *testing.T, explicit string, want ...string) {
	t.Helper()
	chat, err := g.lib.GroupSend(t.Context(), g.host, g.id, "", explicit, g.main, g.helper, func(GroupProgress) {})
	if err != nil {
		t.Fatal(err)
	}
	var speakers []string
	for _, branch := range chat.Branches {
		if branch.SpeakerID != "" {
			speakers = append(speakers, branch.SpeakerID)
		}
	}
	if !slices.Equal(speakers, want) || g.replies.Load() != int32(len(want)) {
		t.Fatal("speakers", speakers, "calls", g.replies.Load(), "want", want)
	}
}

func TestDirectorGroupExplicitAndFiltering(t *testing.T) {
	g := newDirectorGroupRound(t, 3, true, 0)
	// Alpha has exactly one proposal. Explicitly naming Alpha must leave
	// that proposal available, while Beta's two proposals yield one reply.
	g.send(t, g.alpha, g.alpha)
	g.send(t, "", g.alpha, g.beta, g.alpha)
	if g.plans.Load() != 1 {
		t.Fatal("automatic planning was disabled")
	}
}

func TestDirectorGroupLimitAndConsumption(t *testing.T) {
	g := newDirectorGroupRound(t, 1, false, 0)
	g.send(t, "", g.beta)
	g.lib = &Library{dir: g.lib.dir}
	t.Cleanup(g.lib.Close)
	g.send(t, "", g.beta, g.alpha)
	g.send(t, "", g.beta, g.alpha)
}

func TestDirectorGroupPartialFailure(t *testing.T) {
	g := newDirectorGroupRound(t, 3, false, 2)
	if _, err := g.lib.SetDirector(g.host, g.id, true, 1); err != nil {
		t.Fatal(err)
	}
	_, err := g.lib.GroupSend(t.Context(), g.host, g.id, "", "", g.main, g.helper, func(GroupProgress) {})
	if err == nil || err.Error() != "tavern/model-http-401" {
		t.Fatal(err)
	}
	state, err := g.lib.Director(g.host, g.id)
	if err != nil || state.Running || g.plans.Load() != 1 {
		t.Fatal("partial round advanced the director", state, err)
	}
	chat, err := g.lib.Open(g.host, g.id)
	if err != nil || len(chat.Branches) != 2 || chat.Branches[1].SpeakerID != g.beta {
		t.Fatal(chat.Branches, err)
	}
	if _, err = g.lib.SetDirector(g.host, g.id, false, 1); err != nil {
		t.Fatal(err)
	}
	chat, err = g.lib.GroupSend(t.Context(), g.host, g.id, "", "", g.main, g.helper, func(GroupProgress) {})
	if err != nil || len(chat.Branches) != 3 || chat.Branches[2].SpeakerID != g.alpha || g.replies.Load() != 3 {
		t.Fatal("only the failed actor should retry", chat.Branches, err)
	}
}

func TestDirectorGroupAutoOnceAfterBatch(t *testing.T) {
	g := newDirectorGroupRound(t, 3, false, 0)
	if _, err := g.lib.SetDirector(g.host, g.id, true, 1); err != nil {
		t.Fatal(err)
	}
	g.send(t, "", g.beta, g.alpha)
	deadline := time.Now().Add(3 * time.Second)
	for {
		state, err := g.lib.Director(g.host, g.id)
		if err != nil || state.Failure != "" || time.Now().After(deadline) {
			t.Fatal(state, err)
		}
		if !state.Running {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if g.plans.Load() != 2 || g.recent.Load() != 3 {
		t.Fatal("expected one follow-up with both replies", g.plans.Load(), g.recent.Load())
	}
}
