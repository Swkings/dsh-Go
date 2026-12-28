package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
)

var errDirectorProtected = errors.New("tavern/director-protected")

type directorLine struct {
	Node      int    `json:"nodeId"`
	Role      string `json:"role"`
	Speaker   string `json:"speaker"`
	SpeakerID string `json:"speakerCharacterId,omitempty"`
	Text      string `json:"text"`
}

type directorMember struct {
	ID    string `json:"characterId"`
	Name  string `json:"name"`
	Muted bool   `json:"muted"`
}

type directorInput struct {
	registry   string
	EventNames []string               `json:"eventNames,omitempty"`
	Story      storyObject            `json:"storyProgress,omitempty"`
	Card       fields                 `json:"card"`
	Persona    Persona                `json:"persona"`
	Group      []directorMember       `json:"groupMembers,omitempty"`
	Recent     []directorLine         `json:"recent"`
	State      fields                 `json:"state"`
	Previous   string                 `json:"previousNotes"`
	Catalog    []directorCatalogEntry `json:"catalog"`
}

func (l *Library) directorCard(path string) (fields, int, error) {
	raw, err := l.currentCard(filepath.Dir(path))
	if err != nil {
		return nil, 0, err
	}
	var data fields
	if json.Unmarshal(raw, &data) != nil || data == nil {
		return nil, 0, errCard
	}
	if data["spec"] != nil {
		var inner fields
		if json.Unmarshal(data["data"], &inner) != nil || inner == nil {
			return nil, 0, errCard
		}
		data = inner
	}
	var ext struct {
		DSHGo struct {
			Director json.RawMessage
			V        json.RawMessage
			Story    json.RawMessage
			State    json.RawMessage
		}
	}
	json.Unmarshal(data["extensions"], &ext)
	var options struct {
		Every       int
		SecretSlots json.RawMessage
	}
	json.Unmarshal(ext.DSHGo.Director, &options)
	if options.Every < 1 || options.Every > 1000 {
		options.Every = 1
	}
	// Until release proofs are available, never forward a protected definition.
	if len(options.SecretSlots) > 0 && string(options.SecretSlots) != "null" {
		return nil, options.Every, errDirectorProtected
	}
	card := fields{}
	for _, key := range []string{"name", "description", "personality", "scenario", "mes_example", "creator_notes", "first_mes", "system_prompt", "post_history_instructions"} {
		if data[key] != nil {
			card[key] = data[key]
		}
	}
	for key, raw := range (fields{"story": ext.DSHGo.Story, "stateDefinition": ext.DSHGo.State, "director": ext.DSHGo.Director}) {
		if raw != nil {
			card[key] = raw
		}
	}
	if (ext.DSHGo.Story != nil || ext.DSHGo.State != nil || ext.DSHGo.Director != nil) && ext.DSHGo.V != nil {
		card["storyVersion"] = ext.DSHGo.V
	}
	return card, options.Every, nil
}

// Descendants don't invalidate a plan. Hash the complete prefix, including
// hidden edits, but send only the last twelve visible lines to the helper.
func (l *Library) directorSource(path string, t tree, leaf int) (directorInput, string, error) {
	card, _, err := l.directorCard(path)
	if err != nil {
		return directorInput{}, "", err
	}
	in := directorInput{Card: card, Persona: t[0].prompts().Persona, Recent: []directorLine{}, State: fields{}}
	in.Story = t.storyView(card, leaf)
	in.Persona.Name = t[0].user()
	if g := t[0].Group; g != nil {
		roster, err := l.roster(g)
		if err != nil {
			return directorInput{}, "", err
		}
		for _, member := range g.Members {
			in.Group = append(in.Group, directorMember{member.CharacterID, roster.cards[member.CharacterID].Name, member.Muted})
		}
	}
	var metadata fields
	json.Unmarshal(t[0].Row["chat_metadata"], &metadata)
	state := metadata
	if leaf != 0 {
		state = t[leaf].macroState()
	}
	if t[0].protected(metadata) || t[leaf].protected(state) {
		return directorInput{}, "", errDirectorProtected
	}
	if vars := state["variables"]; vars != nil {
		in.State["variables"] = vars
	}
	h := sha256.New()
	for i := leaf; i != 0; i = t[i].Parent {
		n := t[i]
		// A local append may have copied variables without the old secret ledger.
		if i != leaf && n.protected(n.macroState()) {
			return directorInput{}, "", errDirectorProtected
		}
		line := directorLine{i, n.treeRole(), n.text("name"), n.SpeakerID, n.text("mes")}
		h.Write(encoded(line))
		h.Write(encoded(n.hidden()))
		if n.visible() && len(in.Recent) < 12 {
			in.Recent = append(in.Recent, line)
		}
	}
	slices.Reverse(in.Recent)
	h.Write(encoded(in))
	// Defaults and rule bodies may disclose hidden values. The definition
	// affects local plan eligibility, but is never a director prompt.
	delete(in.Card, "stateDefinition")
	in.projectEventNames()
	return in, fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (l *Library) eligibleDirector(path string, t tree, parent int, plan *directorPlan) bool {
	if plan == nil || (plan.Source == 0 && parent != 0) {
		return false
	}
	leaf := parent
	for parent != 0 && parent != plan.Source {
		parent = t[parent].Parent
	}
	if parent != plan.Source {
		return false
	}
	in, hash, err := l.directorSource(path, t, parent)
	return err == nil && hash == plan.Hash && (in.Story == nil || sameStoryPhase(in.Story, t.storyView(in.Card, leaf)))
}
