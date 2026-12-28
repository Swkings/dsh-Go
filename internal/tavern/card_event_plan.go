package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func cardEvents(card fields) eventDefinition {
	var director fields
	json.Unmarshal(card["director"], &director)
	var version any = 1
	if v := card["storyVersion"]; v != nil {
		version = storyJSON(v)
	}
	return parseEventDefinition(storyJSON(director["eventRules"]), version)
}

// Only names are model input. Conditions, expectations, literal actions and
// their private identifiers participate in local eligibility via the card hash.
func (in *directorInput) projectEventNames() {
	var director fields
	if json.Unmarshal(in.Card["director"], &director) != nil || director == nil {
		delete(in.Card, "director")
		return
	}
	d := cardEvents(in.Card)
	for key := range director {
		if strings.EqualFold(key, "eventRules") || strings.EqualFold(key, "secretSlots") {
			delete(director, key)
		}
	}
	in.Card["director"] = encoded(director)
	if !d.executable {
		return
	}
	in.registry = d.registryID()
	for _, h := range d.handlers {
		if !slices.Contains(in.EventNames, h.name) {
			in.EventNames = append(in.EventNames, h.name)
		}
	}
}

func (d eventDefinition) registryID() string {
	ids := make([]string, 0, len(d.handlers))
	for _, h := range d.handlers {
		ids = append(ids, h.id)
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{d.fingerprint, ids})))
}

// A plan and its proposal list are one private atomic record. Bind proposals
// at publication, never backfill authorization from an old plan on read.
func (p *directorPlan) eventDigest(registry string) string {
	if registry == "" || len(p.Output.Events) == 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{
		1, registry, p.ID, p.Source, p.Hash, p.UpdatedAt, p.Output.Events,
	})))
}

func (d eventDefinition) authorize(plan *directorPlan) ([]eventProposal, storyObject) {
	if plan == nil || !d.executable || len(plan.Output.Events) == 0 {
		return nil, nil
	}
	return plan.authorizeEvents(d.registryID())
}

func (plan *directorPlan) authorizeEvents(registry string) ([]eventProposal, storyObject) {
	if registry == "" || plan.EventDigest != plan.eventDigest(registry) {
		return nil, storyIssue("director_event_capability_unavailable", "", "The stored plan does not match the admitted events.")
	}
	proposals := make([]eventProposal, len(plan.Output.Events))
	for i, event := range plan.Output.Events {
		proposals[i] = eventProposal{id: fmt.Sprintf("%s:event:%d", plan.ID, i), runID: plan.ID, name: event.Name, data: event.Data}
	}
	return proposals, nil
}
