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
	packs      directorPacks
	packStory  *packStoryConfig
	EventMap   []eventTarget          `json:"eventMap,omitempty"`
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

func (l *Library) cardDefinitions(dir string) (fields, fields, error) {
	raw, err := l.currentCard(dir)
	if err != nil {
		return nil, nil, err
	}
	var data fields
	if json.Unmarshal(raw, &data) != nil || data == nil {
		return nil, nil, errCard
	}
	if data["spec"] != nil {
		var inner fields
		if json.Unmarshal(data["data"], &inner) != nil || inner == nil {
			return nil, nil, errCard
		}
		data = inner
	}
	// Executable extension names are case-sensitive. Struct decoding
	// would allow a foreign "Director" property to opt into event rules.
	var ext, own fields
	json.Unmarshal(data["extensions"], &ext)
	json.Unmarshal(ext["dshgo"], &own)
	return data, own, nil
}

func (l *Library) directorCard(path string) (fields, int, error) {
	data, own, err := l.cardDefinitions(filepath.Dir(path))
	if err != nil {
		return nil, 0, err
	}
	return projectDirectorCard(data, own)
}

func projectDirectorCard(data, own fields) (fields, int, error) {
	var options fields
	json.Unmarshal(own["director"], &options)
	var every int
	if json.Unmarshal(options["every"], &every) != nil || every < 1 || every > 1000 {
		every = 1
	}
	// Until release proofs are available, never forward a protected definition.
	if slots := options["secretSlots"]; slots != nil && string(slots) != "null" {
		return nil, every, errDirectorProtected
	}
	card := fields{}
	for _, key := range []string{"name", "description", "personality", "scenario", "mes_example", "creator_notes", "first_mes", "system_prompt", "post_history_instructions"} {
		if data[key] != nil {
			card[key] = data[key]
		}
	}
	for key, raw := range (fields{"story": own["story"], "stateDefinition": own["state"], "director": own["director"]}) {
		if raw != nil {
			card[key] = raw
		}
	}
	if (own["story"] != nil || own["state"] != nil || own["director"] != nil) && own["v"] != nil {
		card["storyVersion"] = own["v"]
	}
	return card, every, nil
}

// Hash the complete prefix, including hidden edits, but send only the
// last twelve visible lines to the helper.
func (l *Library) directorSource(path string, t tree, leaf int) (directorInput, string, error) {
	host, err := l.hostGameplay(path, t)
	if err != nil {
		return directorInput{}, "", err
	}
	cfg, card := host.story, host.card
	if cfg != nil && cfg.protected {
		return directorInput{}, "", errDirectorProtected
	}
	in := directorInput{Card: card, Persona: t[0].prompts().Persona, Recent: []directorLine{}, State: fields{}}
	// Planning sees the admitted definition, whereas the panel explains the
	// archived one. Keep the definition and its identity off the wire.
	in.packStory = cfg.forBranch(t, leaf)
	in.Story = t.storyView(card, leaf, in.packStory)
	if in.packStory != nil && !in.packStory.fallback {
		// Explicit null also supersedes the host. Hash the projected input
		// so a plan based on the retired story cannot supply prior notes.
		delete(in.Card, "story")
	}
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
	if memory := t[0].Memories; memory != nil && memory.Revision != 0 {
		// Revoking and regranting must never revive a plan or its notes.
		h.Write(encoded([]any{"directorMemory", memory.Revision, memory.Enabled}))
	}
	// Same-node edits do not change the transcript. Fingerprint the saved
	// value here, never in the input sent to the director.
	saved := t.storyState(leaf)
	var vars fields
	json.Unmarshal(saved["messageVariables"], &vars)
	if value, config := vars["dshgo"], saved[packConfigKey]; value != nil || config != nil {
		h.Write(encoded([]any{value != nil, value, config != nil, config}))
	}
	if in.packStory != nil {
		h.Write(encoded(in.packStory.id))
	}
	in.packs = host.packs
	if len(in.packs) != 0 {
		digest := in.packs.digest()
		h.Write(digest[:])
	}
	// Defaults and rule bodies may disclose hidden values. The definition
	// affects local plan eligibility, but is never a director prompt.
	delete(in.Card, "stateDefinition")
	in.projectEventNames()
	in.projectPackEvents(host.events, t, leaf)
	if len(in.EventMap) > 0 {
		h.Write([]byte(in.registry))
	}
	return in, fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (l *Library) eligibleDirector(path string, t tree, parent int, plan *directorPlan) (directorPacks, bool) {
	if plan == nil || (plan.Source == 0 && parent != 0) {
		return nil, false
	}
	leaf := parent
	for parent != 0 && parent != plan.Source {
		// directorSource checks the original prefix. Undo can restore a
		// protected descendant without changing that prefix or its hash.
		n := t[parent]
		if n.protected(n.macroState()) {
			return nil, false
		}
		parent = n.Parent
	}
	if parent != plan.Source {
		return nil, false
	}
	in, hash, err := l.directorSource(path, t, parent)
	return in.packs, err == nil && hash == plan.Hash && sameStoryPhase(in.Story, t.storyView(in.Card, leaf, in.packStory))
}
