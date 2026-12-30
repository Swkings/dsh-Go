package dsh

import (
	"slices"
	"strings"
)

const scheduleAuthorization = "schedule-authorization"

func (e Event) explicitChoice(q object) bool {
	return obj(q["intent"])["kind"] == "approval" ||
		e.Purpose == scheduleAuthorization && strings.HasPrefix(str(q["id"]), "dsh-go-schedule-authorization-")
}

// Bind a permission answer to a single option on this pending Host question.
// Neither arbitrary text nor a choice from another question can grant it.
func (e Event) validQuestionChoices(answers []Answer) bool {
	for _, item := range e.Questions {
		q := obj(item)
		if !e.explicitChoice(q) {
			continue
		}
		if len(answers) != len(e.Questions) {
			return false
		}
		found := false
		for _, answer := range answers {
			if answer.ID != str(q["id"]) {
				continue
			}
			if found || answer.Custom != "" || len(answer.Selected) != 1 {
				return false
			}
			if !slices.ContainsFunc(list(q["options"]), func(option any) bool {
				return obj(option)["label"] == answer.Selected[0]
			}) {
				return false
			}
			found = true
		}
		if !found {
			return false
		}
	}
	return true
}
