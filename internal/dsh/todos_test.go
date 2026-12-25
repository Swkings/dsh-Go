package dsh

import (
	"slices"
	"testing"
)

func TestTodosSnapshot(t *testing.T) {
	write := func(seq float64, text string) object {
		return object{"event": object{"seq": seq, "type": "todo/write", "data": object{
			"todos": []any{object{"content": text, "status": "completed"}},
		}}}
	}
	first := []any{object{"content": "read", "status": "in_progress"}}
	start := object{"event": object{"seq": 9., "type": "turn/start"}}
	for _, tt := range []struct {
		name    string
		values  object
		records []any
		want    []TodoItem
	}{
		{"host without todos", object{"goal": nil}, []any{write(5, "old"), write(8, "new")}, []TodoItem{{"new", "completed"}}},
		{"null clears even at cut", object{"todos": nil}, []any{write(8, "old")}, nil},
		{"seed", object{"todos": first}, []any{write(5, "old")}, []TodoItem{{"read", "in_progress"}}},
		{"later write", object{"todos": first}, []any{write(9, "new")}, []TodoItem{{"new", "completed"}}},
		{"later turn", object{"todos": first}, []any{start}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var events []Event
			state := transcript{emit: func(e Event) { events = append(events, e) }}
			err := state.apply(delivery{item: object{
				"type": "snapshot", "cursor": 9., "records": tt.records,
				"projections": object{"asOfSeq": 8., "values": tt.values},
			}})
			if err != nil || len(events) != 1 || events[0].Type != "snapshot" || !slices.Equal(events[0].Todos, tt.want) {
				t.Fatalf("snapshot = %+v, err = %v", events, err)
			}
		})
	}
}

func TestTodosLive(t *testing.T) {
	var events []Event
	state := transcript{emit: func(e Event) { events = append(events, e) }}
	apply := func(item object) {
		t.Helper()
		if err := state.apply(delivery{item: item}); err != nil {
			t.Fatal(err)
		}
	}
	send := func(seq float64, kind string, todos ...any) {
		apply(object{"type": "event", "event": object{"seq": seq, "type": kind, "data": object{"todos": todos}}})
	}
	apply(object{"type": "snapshot", "cursor": -1., "records": []any{}})
	send(0, "turn/start")
	send(1, "todo/write", object{"content": "read", "status": "completed"}, object{"content": "test"})
	send(2, "todo/write", object{"content": "test", "status": "in_progress"})
	send(2, "todo/write")
	send(3, "turn/end")
	edge := func(running bool) []TodoItem {
		t.Helper()
		if err := state.apply(delivery{host: &Event{Type: "status", Running: running}}); err != nil {
			t.Fatal(err)
		}
		return events[len(events)-1].Todos
	}
	edge(false)
	if !slices.Equal(events[5].Todos, events[3].Todos) {
		t.Fatal("out-of-band status erased the last todo list")
	}
	if len(edge(true)) != 0 {
		t.Fatal("early running edge showed the previous list")
	}
	send(4, "turn/start")
	send(5, "todo/write", object{"content": "finish", "status": "completed"})
	if !slices.Equal(edge(true), []TodoItem{{"finish", "completed"}}) {
		t.Fatal("late running edge erased current todos")
	}
	send(6, "todo/write")
	if len(events) != 11 {
		t.Fatalf("expected eleven events after deduplication, got %d", len(events))
	}
	if events[2].Type != "todos" || !slices.Equal(events[2].Todos, []TodoItem{{"read", "completed"}, {"test", "pending"}}) {
		t.Fatal("initial write was lost or mutated")
	}
	if !slices.Equal(events[3].Todos, []TodoItem{{"test", "in_progress"}}) {
		t.Fatal("write did not replace the entire list")
	}
	if events[4].Running || !slices.Equal(events[4].Todos, events[3].Todos) {
		t.Fatal("turn end lost the current list")
	}
	if !events[7].Running || len(events[7].Todos) != 0 || events[10].Type != "todos" || len(events[10].Todos) != 0 {
		t.Fatal("next turn or explicit empty write did not clear the list")
	}
}
