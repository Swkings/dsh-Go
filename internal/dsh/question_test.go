package dsh

import "testing"

func TestQuestionPermissionScope(t *testing.T) {
	q := petQuestion()
	q["id"] = "dsh-go-schedule-authorization-example"
	e := Event{Type: "question", Questions: []any{q}}
	pet := func() string {
		view, _ := (pendingRequest{Event: e}).petRequest()
		return view.Kind
	}
	if e.explicitChoice(q) || pet() != "question" {
		t.Fatal("prefix alone restricted an ordinary question")
	}
	e.Purpose = scheduleAuthorization
	if !e.explicitChoice(q) || pet() != "open" {
		t.Fatal("short permission prompt offered quick answers")
	}
	ordinary := petQuestion()
	if e.explicitChoice(ordinary) {
		t.Fatal("purpose affected unrelated question")
	}
	e.Questions = append(e.Questions, ordinary)
	choice := Answer{ID: str(q["id"]), Selected: []string{"西湖"}}
	text := Answer{ID: str(ordinary["id"]), Custom: "other"}
	if !e.validQuestionChoices([]Answer{text, choice}) || e.validQuestionChoices([]Answer{choice, choice}) {
		t.Fatal("decision did not match its own question")
	}
}
