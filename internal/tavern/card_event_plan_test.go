package tavern

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

const eventDirector = `"director":{"eventRules":{"v":1,"rules":[
    {"id":"private-rules","name":"proposal","once":true,"when":true,"do":[
        {"type":"notice","text":"local notice"},
        {"type":"unlock","id":"island","kind":"achievement","title":"island found"},
        {"type":"prompt","text":"next {{user}}"}]},
    {"id":"guarded","name":"proposal","when":true,"expect":[{"path":"/day","exists":true,"value":2}],
        "do":[{"type":"state","ops":[{"op":"add","path":"/day","value":1,"why":"event"}]}]}
]}}`

func eventCardJSON() string {
	return strings.Replace(stateTurnCard, `"v":1,`, `"v":1,`+eventDirector+",", 1)
}

func planCardEvent(t *testing.T, l *Library, card, id string) {
	t.Helper()
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		raw := string(encoded(in))
		for _, private := range []string{"private-rules", "eventRules", "local notice", "/day", "island found", "dshgoDirectorEventRuntime", "next {{user}}"} {
			if strings.Contains(raw, private) {
				t.Error("private registry data in planner input", private)
			}
		}
		if !slices.Equal(in.EventNames, []string{"proposal"}) {
			t.Error("missing or duplicated names", in.EventNames)
		}
		directorSuccess(w, "plan")
	})
	if _, err := l.RunDirector(t.Context(), card, id, helper); err != nil {
		t.Fatal(err)
	}
}

func TestCardEventPlanBinding(t *testing.T) {
	l, card, id := directorLibrary(t, eventCardJSON(), "")
	planCardEvent(t, l, card, id)
	path, _ := l.path(card, id)
	data, _, err := l.directorCard(path)
	if err != nil {
		t.Fatal(err)
	}
	d := cardEvents(data)
	record, err := readDirector(path)
	if err != nil || record.Latest == nil {
		t.Fatal("no saved proposal", err)
	}
	plan := record.Latest
	proposals, issue := d.authorize(plan)
	if issue != nil || len(proposals) != 1 || proposals[0].id != plan.ID+":event:0" || proposals[0].data != "pending-event" {
		t.Fatal(proposals, issue)
	}
	for _, change := range []func(*directorPlan){
		func(p *directorPlan) { p.EventDigest = "" },
		func(p *directorPlan) { p.ID += "changed" },
		func(p *directorPlan) { p.Source++ },
		func(p *directorPlan) { p.Hash += "changed" },
		func(p *directorPlan) { p.UpdatedAt++ },
		func(p *directorPlan) { p.Output.Events[0].Name = "changed" },
		func(p *directorPlan) { p.Output.Events[0].Data = "changed" },
	} {
		copy := *plan
		out := *plan.Output
		out.Events = slices.Clone(out.Events)
		copy.Output = &out
		change(&copy)
		if got, issue := d.authorize(&copy); len(got) != 0 || issue["code"] != "director_event_capability_unavailable" {
			t.Fatal("dispatched changed plan", got)
		}
	}
	d.handlers = d.handlers[1:]
	if got, issue := d.authorize(plan); len(got) != 0 || issue == nil {
		t.Fatal("handler set changed")
	}
}

func TestCardEventUnsupportedVersion(t *testing.T) {
	card := `{"name":"X","extensions":{"dshgo":{"v":2,` + eventDirector + `}}}`
	l, c, id := directorLibrary(t, card, "")
	path, _ := l.path(c, id)
	nodes, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	in, _, err := l.directorSource(path, nodes, nodes.leaf())
	if err != nil || in.registry != "" || len(in.EventNames) > 0 || strings.Contains(string(encoded(in)), "eventRules") {
		t.Fatal("unsupported version exposed", err)
	}
}

func TestCardEventMalformedDirector(t *testing.T) {
	for _, config := range []string{
		strings.Replace(eventDirector, `"director"`, `"Director"`, 1),
		strings.Replace(eventDirector, `"eventRules"`, `"EventRules"`, 1),
		`"director":[{"eventRules":{"prompt":"private-rules"}}]`,
	} {
		l, card, id := directorLibrary(t, `{"name":"X","extensions":{"dshgo":{`+config+`}}}`, "")
		path, _ := l.path(card, id)
		tr, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		input, _, err := l.directorSource(path, tr, tr.leaf())
		if err != nil || len(input.EventNames) > 0 || input.registry != "" || strings.Contains(string(encoded(input)), "private-rules") {
			t.Errorf("unexpected event authority or data sent for %.22s", config)
		}
	}
}

func TestCardEventSecretKeyCannotBeShadowed(t *testing.T) {
	const raw = `{"name":"X","extensions":{"dshgo":{"director":{"secretSlots":[{"id":"hidden"}],"SecretSlots":null}}}}`
	l, card, id := directorLibrary(t, raw, "")
	if _, err := l.SetDirector(card, id, true, 10); err != errDirectorProtected {
		t.Fatal("shadowed secret slots", err)
	}
}
