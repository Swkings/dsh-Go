package dsh

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Bare /plan does not steer a model and /goal with no objective only reads
// state. Both still exercise real command IDs, plan changes and durable logs.
func TestEngineCommands(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan Event, 32)
	watch := func() context.CancelFunc {
		observe, stop := context.WithCancel(ctx)
		go func() {
			_ = c.Watch(observe, id, func(e Event) {
				select {
				case events <- e:
				case <-observe.Done():
				}
			})
		}()
		return stop
	}
	wait := func(kind string) Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-ctx.Done():
				t.Fatal("no command event", kind)
			}
		}
	}
	stop := watch()
	defer stop()
	wait("snapshot")
	all, err := c.Commands(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plan", "goal", "compact", "permission", "feedback"} {
		i := slices.IndexFunc(all, func(c CommandInfo) bool { return c.Name == name })
		if i < 0 || all[i].Skill || all[i].Description == "" || all[i].DefinitionID == "" || all[i].TakesInput != (name != "compact") {
			t.Fatal("missing command descriptor", name)
		}
	}

	var live []Message
	seen := map[string]bool{}
	for _, test := range []struct{ line, kind string }{
		{"/plan", "success"}, {"/plan off", "success"}, {"/goal", "success"}, {"/goal edit", "error"},
	} {
		result, err := c.ExecuteCommand(ctx, id, test.line)
		if err != nil || result.Kind != test.kind || result.CommandID == "" || seen[result.CommandID] || result.Text == "" {
			t.Fatal("command did not settle as expected", test.line)
		}
		seen[result.CommandID] = true
		start, end := wait("append").Message, wait("append").Message
		if start == nil || end == nil || start.Role != "command" || end.Role != "command" || start.Seq >= end.Seq ||
			start.CommandID != result.CommandID || start.Text != test.line || start.CommandKind != "" ||
			end.CommandID != result.CommandID || end.Text != result.Text || end.CommandKind != result.Kind {
			t.Fatal("command log disagrees with the HTTP receipt", test.line)
		}
		live = append(live, *start, *end)
	}
	if _, err := c.ExecuteCommand(ctx, id, "/unknown-command-probe"); !errors.Is(err, errCommandMissing) {
		t.Fatal("missing command reported success")
	}
	stop()

	stopReplay := watch()
	defer stopReplay()
	snapshot := wait("snapshot")
	if !reflect.DeepEqual(snapshot.Messages, live) {
		t.Fatal("snapshot lost command IDs, order or content")
	}
	// The first page ends between a run and its done record. UI consumers
	// need the original sequence numbers on both sides of that boundary.
	page, err := c.History(ctx, id, live[len(live)-1].Seq)
	if err != nil || !reflect.DeepEqual(page.Messages, live[:len(live)-1]) {
		t.Fatal("command history failed to preserve an unfinished row at the page boundary")
	}
}
