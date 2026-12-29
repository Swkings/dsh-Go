package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type packEventSnapshot struct {
	Sources    [32]byte
	Bindings   []packEventDeclaration
	HostState  json.RawMessage `json:",omitempty"`
	HostEvents json.RawMessage `json:",omitempty"`
	HostStory  json.RawMessage `json:",omitempty"`
}

type packEventDeclaration struct {
	InstalledPackID, BindingID string
	OnceEpoch                  int
	EventRules                 json.RawMessage `json:",omitempty"`
	Story                      json.RawMessage `json:",omitempty"`
}

// Capture the registry before branch filtering. A bad ledger can exclude
// handlers for this invocation but cannot change the saved definition.
func (c packEventComposition) snapshot(packs directorPacks, sources []packDefinitionSource) packEventSnapshot {
	if len(c.handlers) == 0 {
		return packEventSnapshot{}
	}
	s := packEventSnapshot{Sources: packs.digest()}
	if c.hostState != nil {
		s.HostState = encoded(c.hostState)
	}
	if c.hostEvents != nil {
		s.HostEvents = encoded(c.hostEvents)
	}
	if c.hostStory != nil {
		s.HostStory = encoded(c.hostStory)
	}
	active := activePackRules(packs, sources)
	storyBinding := eventStoryBinding(active, sources)
	for _, src := range sources {
		p, ok := active[src.bindingID]
		if !ok {
			continue
		}
		own, _ := src.manifest["dshgo"].(storyObject)
		director, _ := own["director"].(storyObject)
		row := packEventDeclaration{InstalledPackID: p.installedPackID, BindingID: p.bindingID, OnceEpoch: p.onceEpoch}
		if raw, declared := director["eventRules"]; declared {
			row.EventRules = encoded(raw)
		}
		if c.storyFromPack && src.bindingID == storyBinding {
			row.Story = encoded(own["story"])
		}
		if row.EventRules == nil && row.Story == nil {
			continue
		}
		s.Bindings = append(s.Bindings, row)
	}
	return s
}

func (s packEventSnapshot) configID() string {
	if len(s.Bindings) == 0 {
		return ""
	}
	return fmt.Sprintf("go-event-v1-%x", sha256.Sum256(encoded(s)))
}

func (s packEventSnapshot) adopt(t tree, saved fields) {
	id := s.configID()
	if id == "" {
		return
	}
	if t[0].PackEvents == nil {
		t[0].PackEvents = map[string]packEventSnapshot{}
	}
	t[0].PackEvents[id] = s
	saved[packConfigKey] = encoded(id)
}

// Restore the historical declaration, never a capability for the next
// turn. No live catalog or portable event payload supplies missing rules.
func (t tree) savedPackEvents(leaf int) (*packEventComposition, bool) {
	raw := t.storyState(leaf)[packConfigKey]
	if raw == nil {
		return nil, true
	}
	var id string
	if json.Unmarshal(raw, &id) != nil || id == "" {
		return nil, false
	}
	if _, mixed := t[0].PackStates[id]; mixed {
		state, valid := t.savedPackState(leaf)
		if !valid || state.events == nil {
			return nil, false
		}
		return &state.nativeEvents().composition, true
	}
	s, found := t[0].PackEvents[id]
	if !found || s.configID() != id {
		return nil, false
	}
	var scope PackSnapshot
	seen := map[string]bool{}
	sources := make([]packDefinitionSource, 0, len(s.Bindings))
	for _, row := range s.Bindings {
		if row.BindingID == "" || seen[row.BindingID] || row.InstalledPackID == "" || row.OnceEpoch < 0 {
			return nil, false
		}
		seen[row.BindingID] = true
		scope.Bindings = append(scope.Bindings, PackBinding{
			BindingID: row.BindingID, PackRef: PackRef{InstalledPackID: row.InstalledPackID}, OnceEpoch: row.OnceEpoch, Enabled: true,
		})
		own := storyObject{}
		if row.EventRules != nil {
			own["director"] = storyObject{"eventRules": storyJSON(row.EventRules)}
		}
		if row.Story != nil {
			own["story"] = storyJSON(row.Story)
		}
		if len(own) == 0 {
			return nil, false
		}
		sources = append(sources, packDefinitionSource{row.BindingID, storyObject{"dshgo": own}})
	}
	host := storyObject{}
	if s.HostState != nil {
		host["state"] = storyJSON(s.HostState)
	}
	if s.HostEvents != nil {
		host["director"] = storyObject{"eventRules": storyJSON(s.HostEvents)}
	}
	if s.HostStory != nil {
		host["story"] = storyJSON(s.HostStory)
	}
	c := composePackEvents(host, directorPacks{scope}, sources)
	if len(c.handlers) == 0 {
		return nil, false
	}
	return &c, true
}

func (t tree) onlyPackEvents(leaf int) bool {
	c, ok := t.savedPackEvents(leaf)
	if !ok || c == nil || c.hostState != nil || c.legacy.defined || c.story != nil || t.protectedBranch(leaf) {
		return false
	}
	c.checkEventState(t.storyState(leaf), true)
	return len(c.handlers) != 0
}
