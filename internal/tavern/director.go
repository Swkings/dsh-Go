package tavern

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

type DirectorState struct {
	LegacyEventPrompts       int    `json:"legacyEventPrompts"`
	PackStateEventsAvailable bool   `json:"packStateEventsAvailable"`
	PackStateEventsEnabled   bool   `json:"packStateEventsEnabled"`
	PackStateEventsRegistry  string `json:"packStateEventsRegistry"`
	PackPromptsAvailable     bool   `json:"packPromptsAvailable"`
	PackPromptsEnabled       bool   `json:"packPromptsEnabled"`
	PackPromptsRegistry      string `json:"packPromptsRegistry"`

	MemoryEnabled bool `json:"memoryEnabled"`
	MemoryCount   int  `json:"memoryCount"`

	Secrets   map[string]any `json:"secrets,omitempty"`
	Events    map[string]any `json:"events,omitempty"`
	Story     map[string]any `json:"story,omitempty"`
	Enabled   bool           `json:"enabled"`
	Every     int            `json:"every"`
	Running   bool           `json:"running"`
	Stale     bool           `json:"stale"`
	UpdatedAt int64          `json:"updatedAt"`
	Output    *DirectOutput  `json:"output,omitempty"`
	Failure   string         `json:"failure,omitempty"`
}

type directorSettings struct {
	Enabled bool
	Every   int
	Count   int
}

type directorPlan struct {
	MemoryRevision uint64 `json:",omitempty"`
	EventDigest    string `json:",omitempty"`
	ID             string
	Source         int
	Hash           string
	UpdatedAt      int64
	Output         *DirectOutput
	Allowed        []DirectorReference
}

// The helper finishes independently of message commits. In particular it
// must never replace the tree being edited, or enter a portable chat export.
type directorRecord struct {
	Latest  *directorPlan
	Failure string
	Runs    []AgentRun `json:",omitempty"`
}

func readDirector(path string) (directorRecord, error) {
	var state directorRecord
	raw, err := os.ReadFile(path + ".director")
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil || json.Unmarshal(raw, &state) != nil {
		return directorRecord{}, errShelfStorage
	}
	if p := state.Latest; p != nil && (p.Output == nil || p.ID == "") {
		return directorRecord{}, errShelfStorage
	}
	return state, nil
}

func (t tree) leaf() int {
	i := 0
	for t[i].Next != 0 {
		i = t[i].Next
	}
	return i
}

func (l *Library) Director(cardID, id string) (DirectorState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return DirectorState{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return DirectorState{}, err
	}
	return l.directorState(path, t)
}

func (l *Library) directorState(path string, t tree) (DirectorState, error) {
	record, err := readDirector(path)
	if err != nil {
		return DirectorState{}, err
	}
	s := DirectorState{Running: len(l.directors[path]) > 0, Failure: record.Failure}
	if memory := t[0].Memories; memory != nil {
		s.MemoryEnabled, s.MemoryCount = memory.Enabled, t.memoryCount(time.Now().UnixMilli())
	}
	if l.directorSaveErrors[path] {
		s.Failure = errShelfStorage.Error()
	}
	host, err := l.hostGameplay(path, t)
	if err != nil && !errors.Is(err, errDirectorProtected) {
		return DirectorState{}, err
	}
	s.Secrets, err = l.secretPanel(path, t, err != nil || host.story != nil && host.story.protected)
	if err != nil {
		return DirectorState{}, err
	}
	s.Every = host.every
	if cfg := t[0].Director; cfg != nil {
		s.Enabled, s.Every = cfg.Enabled, cfg.Every
	}
	s.Story = t.storyPanel(host.card, s.Enabled)
	s.Events = t.eventPanel(host)
	s.PackStateEventsRegistry = host.events.stateRegistry(t, t.leaf())
	s.PackStateEventsAvailable = s.PackStateEventsRegistry != ""
	if s.PackStateEventsAvailable && host.events.composition.native != nil {
		s.LegacyEventPrompts = len(t.legacyEventRows(t.leaf()))
	}
	if grant := t[0].PackStateGrant; grant != nil {
		s.PackStateEventsEnabled = !s.PackStateEventsAvailable || grant.Registry == s.PackStateEventsRegistry
	}
	s.PackPromptsRegistry = host.events.promptRegistry(t, t.leaf())
	s.PackPromptsAvailable = s.PackPromptsRegistry != ""
	if grant := t[0].PackPromptGrant; grant != nil {
		// A protected branch can still revoke the chat-wide permission.
		s.PackPromptsEnabled = !s.PackPromptsAvailable || grant.Registry == s.PackPromptsRegistry
	}
	if plan := record.Latest; plan != nil {
		// A stale branch is reviewable. A plan from an earlier memory
		// permission must not expose its notes through the panel again.
		if plan.MemoryRevision != t[0].Memories.revision() {
			s.Stale = true
			return s, nil
		}
		s.Output, s.UpdatedAt = plan.Output, plan.UpdatedAt
		_, eligible := l.eligibleDirector(path, t, t.leaf(), plan)
		s.Stale = !eligible
	}
	return s, nil
}

func (l *Library) SetDirector(cardID, id string, enabled bool, every int) (DirectorState, error) {
	if every < 1 || every > 1000 {
		return DirectorState{}, errors.New("tavern/director-cadence")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return DirectorState{}, errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return DirectorState{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return DirectorState{}, err
	}
	if enabled {
		if _, _, err := l.directorSource(path, t, t.leaf()); err != nil {
			return DirectorState{}, err
		}
	}
	cfg := t[0].Director
	if cfg == nil {
		cfg = &directorSettings{}
		t[0].Director = cfg
	}
	cfg.Enabled, cfg.Every = enabled, every
	if err = save(path+".tree", encoded(t)); err != nil {
		return DirectorState{}, errShelfStorage
	}
	l.stopDirector(path)
	return l.directorState(path, t)
}

func (l *Library) RunDirector(ctx context.Context, cardID, id string, channel Channel) (DirectorState, error) {
	job, err := l.manualDirector(ctx, cardID, id, channel)
	if err != nil {
		return DirectorState{}, err
	}
	select {
	case <-ctx.Done():
		return DirectorState{}, ctx.Err()
	case <-job.done:
		if job.err != nil {
			return DirectorState{}, job.err
		}
		return l.Director(cardID, id)
	}
}

func (l *Library) manualDirector(ctx context.Context, cardID, id string, channel Channel) (*directorJob, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	if l.busy[id] || len(l.directors[path]) != 0 {
		return nil, errShelfBusy
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	return l.enqueueDirector(ctx, path, cardID, t, channel)
}
