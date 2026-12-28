package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const directorCardJSON = `{"spec":"chara_card_v3","data":{"name":"船长","first_mes":"天晴","extensions":{"dshgo":{"director":{"enabled":true,"every":3}},"ignored":"card-extension-private"}}}`

func directorLibrary(t *testing.T, raw, history string) (*Library, string, string) {
	t.Helper()
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.New(card.ID, "小王", history)
	if err != nil {
		t.Fatal(err)
	}
	return l, card.ID, chat.ID
}

func directorHelper(t *testing.T, serve func(http.ResponseWriter, *http.Request, directorInput)) Channel {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []Message
		}
		var input directorInput
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "planner" || len(req.Messages) != 2 ||
			r.Header.Get("Authorization") != "Bearer helper-test-key" || json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil {
			t.Error("invalid helper invocation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		serve(w, r, input)
	}))
	t.Cleanup(srv.Close)
	return Channel{Endpoint: srv.URL, Model: "planner", Key: "helper-test-key"}
}

func directorSuccess(w http.ResponseWriter, tag string) {
	result := DirectOutput{Notes: tag + " private notes", Beat: "小王决定登船。" + tag + " {{user}} beat",
		Suggestions: []DirectorSuggestion{{Text: "上船", Risk: "suggestion-risk"}, {Text: "下船"}, {Text: "等候"}},
		Events:      []DirectorEvent{{Name: "proposal", Data: "pending-event"}}, Prefetch: []DirectorReference{}}
	io.WriteString(w, directMessage(directWireCall(string(encoded(result)))))
}

func TestDirectorManualPersistenceAndPrivacy(t *testing.T) {
	history := `{"user_name":"小王","chat_metadata":{"variables":{"score":1}}}` + "\n"
	for i := 1; i <= 14; i++ {
		history += fmt.Sprintf("{\"name\":\"船长\",\"mes\":\"line-%d\"}\n", i)
	}
	history += `{"mes":"omitted-hidden","is_system":true}
{"is_user":true,"name":"小王","mes":"currently-visible","extra":{"reasoning":"omitted-private"}}`
	l, card, id := directorLibrary(t, directorCardJSON, history)
	state, err := l.Director(card, id)
	if err != nil || state.Enabled || state.Every != 3 || state.Output != nil {
		t.Fatal("card must not opt into automatic directing", err)
	}
	var calls atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		raw := string(encoded(in))
		if len(in.Recent) != 12 || in.Recent[0].Text != "line-4" || in.Recent[11].Text != "currently-visible" || in.Recent[11].Role != "user" ||
			in.Persona.Name != "小王" || string(in.State["variables"]) != `{"score":1}` ||
			strings.Contains(raw, "omitted-") || strings.Contains(raw, "card-extension-private") {
			t.Error("incorrect director input projection")
		}
		switch calls.Add(1) {
		case 1:
			if in.Previous != "" {
				t.Error("unexpected previous notes")
			}
			directorSuccess(w, "first")
		case 2:
			if in.Previous != "first private notes" {
				t.Error("missing reopened notes")
			}
			http.Error(w, "sensitive-provider-message: "+in.Previous, http.StatusServiceUnavailable)
		case 3:
			if in.Previous != "first private notes" {
				t.Error("failure removed previous notes")
			}
			directorSuccess(w, "latest")
		default:
			t.Error("unexpected retry")
		}
	})
	first, err := l.RunDirector(t.Context(), card, id, helper)
	if err != nil || first.Enabled || first.Failure != "" || first.Running || first.Stale || first.UpdatedAt == 0 ||
		first.Output == nil || first.Output.Beat != "first {{user}} beat" || len(first.Output.Suggestions) != 3 || len(first.Output.Events) != 1 {
		t.Fatal("manual result was not published", err)
	}
	reopened := &Library{dir: l.dir}
	defer reopened.Close()
	if got, err := reopened.Director(card, id); err != nil || !reflect.DeepEqual(got, first) {
		t.Fatal("local result did not survive reopen", err)
	}
	failed, err := reopened.RunDirector(t.Context(), card, id, helper)
	if err != nil || failed.Failure != "tavern/model-http-503" || !reflect.DeepEqual(failed.Output, first.Output) || failed.UpdatedAt != first.UpdatedAt {
		t.Fatal("failed attempt replaced last success", err)
	}
	path, _ := reopened.path(card, id)
	raw, err := os.ReadFile(path + ".director")
	if err != nil || bytes.Contains(raw, []byte(helper.Key)) || bytes.Contains(raw, []byte("sensitive-provider-message")) {
		t.Fatal("provider details reached local result", err)
	}
	last, err := reopened.RunDirector(t.Context(), card, id, helper)
	if err != nil || last.Output == nil || last.Output.Notes != "latest private notes" || last.Failure != "" || calls.Load() != 3 {
		t.Fatal("retry did not replace failure", err)
	}
	runs, err := reopened.AgentRuns(card, id)
	if err != nil || len(runs) != 3 || runs[0].At != last.UpdatedAt || runs[2].At != first.UpdatedAt ||
		runs[0].Kind != "director.success" || !runs[0].Committed || !runs[0].Current || runs[0].Node != 16 ||
		runs[1].Kind != "director.failure" || runs[1].Committed || runs[1].Node != 16 ||
		bytes.Contains(encoded(runs), []byte("private")) {
		t.Fatal("director audit lost a source or reported private details", err)
	}
	if raw, err := reopened.Export(card, id); err != nil || string(raw) != history {
		t.Fatal("manual call changed portable history", err)
	}
	if _, err := reopened.SetDirector(card, id, true, 2); err != nil {
		t.Fatal(err)
	}
	raw, err = reopened.Export(card, id)
	if err != nil || bytes.Contains(raw, []byte("latest")) || bytes.Contains(raw, []byte("pending-event")) || bytes.Contains(raw, []byte("suggestion-risk")) || bytes.Contains(raw, []byte(helper.Key)) {
		t.Fatal("director leaked into rewritten history", err)
	}
}

func TestDirectorSourceEditsAndVisibility(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, `{"user_name":"小王"}
{"is_user":true,"name":"小王","mes":"start"}
{"name":"船长","mes":"original"}`)
	var calls atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		if calls.Add(1) == 2 && (in.Previous != "" || len(in.Recent) != 1 || in.Recent[0].Text != "edited") {
			t.Error("stale or hidden context sent")
		}
		directorSuccess(w, "source")
	})
	if _, err := l.RunDirector(t.Context(), card, id, helper); err != nil {
		t.Fatal(err)
	}
	check := func(want bool, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		got, err := l.Director(card, id)
		if err != nil || got.Output == nil || got.Stale != want {
			t.Fatalf("want stale=%v: %v", want, err)
		}
	}
	_, err := l.Change(card, id, 2, "branch", "other")
	check(true, err)
	_, err = l.Change(card, id, 2, "select", "")
	check(false, err)
	_, err = l.SetHidden(card, id, 2, true)
	check(true, err)
	_, err = l.SetHidden(card, id, 2, false)
	check(false, err)
	_, err = l.Change(card, id, 1, "edit", "edited")
	check(true, err)
	if _, err = l.SetHidden(card, id, 2, true); err != nil {
		t.Fatal(err)
	}
	got, err := l.RunDirector(t.Context(), card, id, helper)
	if err != nil || got.Stale || calls.Load() != 2 {
		t.Fatal("hidden source could not be replanned", err)
	}
}

func TestDirectorProtected(t *testing.T) {
	helper := directorHelper(t, func(http.ResponseWriter, *http.Request, directorInput) { t.Error("protected content reached helper") })
	protected := strings.Replace(directorCardJSON, `"every":3`, `"secretSlots":{"private":"not-released"}`, 1)
	l, card, id := directorLibrary(t, protected, "")
	if _, err := l.SetDirector(card, id, true, 1); !errors.Is(err, errDirectorProtected) {
		t.Fatal("accepted protected card", err)
	}
	if _, err := l.RunDirector(t.Context(), card, id, helper); !errors.Is(err, errDirectorProtected) {
		t.Fatal("manual bypassed protected card", err)
	}
	l, card, id = directorLibrary(t, directorCardJSON, `{"user_name":"小王"}
{"mes":"row","extra":{"dshgo":{"tavernState":{"dshgoSecretRuntime":{"private":"not-released"}}}}}`)
	if _, err := l.RunDirector(t.Context(), card, id, helper); !errors.Is(err, errDirectorProtected) {
		t.Fatal("manual bypassed protected runtime", err)
	}
}

func TestDirectorOmitsStateDefinition(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "")
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		if in.Card["stateDefinition"] != nil || bytes.Contains(encoded(in), []byte("quiet")) {
			t.Error("director received hidden state defaults")
		}
		directorSuccess(w, "visible")
	})
	result, err := l.RunDirector(t.Context(), card, id, helper)
	if err != nil || result.Stale || result.Output == nil {
		t.Fatal("state-bearing cards must retain a usable plan", err)
	}
}
