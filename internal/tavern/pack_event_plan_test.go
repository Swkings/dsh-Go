package tavern

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func planPackEvent(t *testing.T, l *Library, card, chat string, targets int, pick func([]eventTarget) []DirectorEvent) *directorPlan {
	t.Helper()
	return planSourceEvents(t, l, card, chat, nil, targets, pick)
}

func planSourceEvents(t *testing.T, l *Library, card, chat string, names []string, targets int, pick func([]eventTarget) []DirectorEvent) *directorPlan {
	t.Helper()
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		body := string(encoded(in))
		for _, private := range []string{"private-", "eventRules", "installedPackId", "bindingId", "go-event-v1-", "pack-events-v2-", "dshgoPackRuntime", "next {{user}}"} {
			if strings.Contains(body, private) {
				t.Error("private event information in planner request", private)
			}
		}
		if !slices.Equal(in.EventNames, names) || len(in.EventMap) != targets {
			t.Error("unexpected pack registry", len(in.EventNames), len(in.EventMap))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		wires := map[string]bool{}
		for _, target := range in.EventMap {
			if target.Name != "bell" || !strings.HasPrefix(target.WireName, "dshgo.pack.event:") || wires[target.WireName] {
				t.Error("invalid, duplicate or unqualified name")
			}
			wires[target.WireName] = true
		}
		result := DirectOutput{Beat: "plan", Suggestions: []DirectorSuggestion{{Text: "A"}, {Text: "B"}, {Text: "C"}}, Events: pick(in.EventMap), Prefetch: []DirectorReference{}}
		io.WriteString(w, directMessage(directWireCall(string(encoded(result)))))
	})
	if _, err := l.RunDirector(t.Context(), card, chat, helper); err != nil {
		t.Fatal(err)
	}
	path, _ := l.path(card, chat)
	record, err := readDirector(path)
	if err != nil || record.Latest == nil || record.Latest.EventDigest == "" {
		t.Fatal("missing saved plan", err)
	}
	return record.Latest
}

func TestPackEventPlanBinding(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	version := turnStoryPack(t, l, "bell", "1", localPackEvents)
	target := PackTarget{Kind: "character", CardID: card}
	addBound(t, l, PackTarget{Kind: "global"}, version)
	id := addBound(t, l, target, version)
	plan := planPackEvent(t, l, card, chat, 2, func(items []eventTarget) []DirectorEvent {
		return []DirectorEvent{{Name: items[1].WireName, Data: "inert"}}
	})
	path, _ := l.path(card, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	input, hash, err := l.directorSource(path, doc, doc.leaf())
	if err != nil || plan.Hash != hash || plan.EventDigest != plan.eventDigest(input.registry) {
		t.Fatal("inconsistent capture", err)
	}
	if doc.storyState(doc.leaf())[packRuntimeKey] != nil || doc.storyState(doc.leaf())[packConfigKey] != nil {
		t.Fatal("planning executed an event")
	}
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: id})
	next, nextHash, err := l.directorSource(path, doc, doc.leaf())
	if err != nil || nextHash == hash || next.registry == input.registry || plan.EventDigest == plan.eventDigest(next.registry) || len(next.EventMap) != 1 {
		t.Fatal("plan retained authority after source withdrawal", err)
	}
}
