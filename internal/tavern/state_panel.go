package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
)

type StateSnapshot struct {
	NodeID                 int           `json:"nodeId"`
	Revision               string        `json:"revision"`
	Legacy                 bool          `json:"legacy"`
	Initialized            bool          `json:"initialized"`
	ValueExists            bool          `json:"valueExists"`
	InitialValuesAvailable bool          `json:"initialValuesAvailable"`
	CanAutomate            bool          `json:"canAutomate"`
	AutomaticEnabled       bool          `json:"automaticEnabled"`
	Writable               bool          `json:"writable"`
	ValueJSON              string        `json:"valueJSON"`
	Values                 any           `json:"values"`
	InitialValues          any           `json:"initialValues"`
	Schema                 any           `json:"schema"`
	HiddenPaths            []string      `json:"hiddenPaths"`
	PinPaths               []string      `json:"pinPaths"`
	Changes                []storyObject `json:"changes"`
	Effects                []storyObject `json:"effects"`
	Issues                 []storyObject `json:"issues"`
}

var (
	errStateStale     = errors.New("tavern/state-stale")
	errStateProtected = errors.New("tavern/state-protected")
	errStateInvalid   = errors.New("tavern/state-invalid")
)

type stateView struct {
	StateSnapshot
	path       string
	t          tree
	definition storyObject
	config     *packStateConfig
	saved      fields
}

func stateRows(items []any) []storyObject {
	rows := make([]storyObject, 0, len(items))
	for _, v := range items {
		if row, ok := v.(storyObject); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func (v *stateView) refuse(code string) {
	v.Writable = false
	v.Issues = append(v.Issues, storyObject{"kind": "state", "code": code, "path": ""})
}

func (l *Library) State(cardID, id string) (StateSnapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, err := l.readState(cardID, id)
	return v.StateSnapshot, err
}

func (l *Library) readState(cardID, id string) (stateView, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return stateView{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return stateView{}, errShelfStorage
	}
	card, _, err := l.directorCard(path)
	if err != nil && !errors.Is(err, errDirectorProtected) {
		return stateView{}, errShelfStorage
	}
	leaf := t.leaf()
	v := stateView{t: t, path: path, saved: t.storyState(leaf)}
	v.NodeID = leaf
	v.HiddenPaths, v.PinPaths = []string{}, []string{}
	v.Changes, v.Effects, v.Issues = []storyObject{}, []storyObject{}, []storyObject{}
	// Never reinterpret an inaccessible historical definition as a plain
	// variables map. The user must not be offered an unrelated write.
	if err != nil || t.protectedBranch(leaf) {
		v.refuse("state-protected")
		return v, nil
	}
	// A previously opened editor can outlive a change to another binding
	// scope. Recheck the current sources on both reads and writes.
	packs, sources, err := l.packDefinitions(path)
	if err != nil {
		return stateView{}, err
	}
	for _, source := range sources {
		if source.protected() {
			v.refuse("state-protected")
			return v, nil
		}
	}
	previous, known := t.savedPackState(leaf)
	v.config = t.currentPackState(card, packs, sources).onBranch(t, v.saved)
	eventState := !known && v.config == nil && t.eventHostState(leaf, card, v.saved)
	if !known && !eventState && (v.config != nil || card["stateDefinition"] != nil || !t.acceptsPackStory(leaf) && !t.onlyPackEvents(leaf)) {
		v.refuse("gameplay_state_unavailable")
		return v, nil
	}
	v.Revision = fmt.Sprintf("%x", sha256.Sum256(encoded([]any{cardID, id, card, t, packs.digest()})))
	v.Writable = leaf != 0
	accepted := v.config == nil || v.config.permits(previous, v.saved, false)
	var extra struct {
		DSHGo struct{ StateChanges, StateEffects, StateIssues []any }
	}
	// A new definition cannot classify old notices or diagnostics when
	// neither a verified snapshot nor an adoptable state is available.
	if previous != nil && previous.snapshot.LegacyCheck == "" || previous == nil && accepted {
		json.Unmarshal(t[leaf].Row["extra"], &extra)
	}
	v.Changes = stateRows(extra.DSHGo.StateChanges)
	v.Effects = stateRows(extra.DSHGo.StateEffects)
	v.Issues = stateRows(extra.DSHGo.StateIssues)
	if leaf == 0 {
		v.refuse("empty-path")
	}
	if v.config != nil {
		// Show the definition that produced the value, but admit writes
		// only after the current definition accepts that same saved value.
		if previous != nil {
			v.definition = previous.definition()
		} else if v.config.id != "" {
			v.definition = v.config.definition()
		} else {
			v.refuse("gameplay_state_unavailable")
			return v, nil
		}
		if !accepted {
			v.refuse("gameplay_state_unavailable")
		}
	} else {
		v.definition, _ = storyJSON(card["stateDefinition"]).(storyObject)
		if raw := card["stateDefinition"]; raw != nil && string(raw) != "null" && v.definition == nil {
			v.refuse("state_shape")
			return v, nil
		}
		if version := card["storyVersion"]; card["stateDefinition"] != nil && version != nil && !storyVersionOne(storyJSON(version)) {
			v.refuse("state_version")
			return v, nil
		}
	}
	if _, ok := v.definition["schema"]; ok {
		v.readDefined()
		if v.config != nil || eventState {
			v.projectPackState()
		}
		v.CanAutomate = v.Writable
		v.AutomaticEnabled = v.CanAutomate && !t[0].StateDisabled
	} else {
		v.Legacy = true
		state := t[leaf].macroState()
		if leaf == 0 {
			json.Unmarshal(t[0].Row["chat_metadata"], &state)
		}
		v.Values = storyObject{}
		if raw, ok := state["variables"]; ok {
			v.ValueExists = true
			v.Values = storyJSON(raw)
			if _, ok := v.Values.(storyObject); !ok {
				v.refuse("legacy-variables-shape")
			}
		}
	}
	v.Initialized = v.ValueExists
	// WebView numbers lose integer precision before the editor sees them.
	// Preserve the complete subtree even when editing a sibling field.
	if v.ValueExists {
		v.ValueJSON = string(encoded(v.Values))
	} else if v.InitialValuesAvailable {
		v.ValueJSON = string(encoded(v.InitialValues))
	}
	return v, nil
}

func (v *stateView) readDefined() {
	v.Schema = v.definition["schema"]
	var compiler stateSchemaCompiler
	root := compiler.compile(v.Schema, "/schema", 0)
	v.Issues = append(v.Issues, stateRows(compiler.issues)...)
	if compiler.limit != nil {
		v.Issues = append(v.Issues, compiler.limit)
		v.Writable = false
		return
	}
	if root.blocked {
		v.Writable = false
		return
	}
	if raw := v.saved["messageVariables"]; raw != nil {
		vars, ok := storyJSON(raw).(storyObject)
		if !ok {
			v.refuse("message-variables-shape")
			return
		}
		v.Values, v.ValueExists = vars["dshgo"]
	}
	if raw := v.saved["dshgoStateRuntime"]; raw != nil {
		if issue := stateRuntimeIssue(storyJSON(raw)); issue != nil {
			v.Writable = false
			v.Issues = append(v.Issues, issue)
		}
	}
	values, exists := v.Values, v.ValueExists
	if exists {
		v.Issues = append(v.Issues, stateRows(root.validate(values, "", nil))...)
	} else if v.config == nil {
		initial, available, issues := stateInitial(root, v.definition)
		v.Issues = append(v.Issues, stateRows(issues)...)
		if available && validStoryLedger(v.saved["dshgoStateRuntime"]) {
			v.InitialValues, v.InitialValuesAvailable = initial, true
			values, exists = initial, true
		}
	}
	hidden, pins, issues := statePaths(root, v.definition, values, exists)
	v.HiddenPaths = append(v.HiddenPaths, hidden...)
	v.PinPaths = append(v.PinPaths, pins...)
	v.Issues = append(v.Issues, stateRows(issues)...)
}

func (l *Library) SetStateEnabled(cardID, id, revision string, enabled bool) (StateSnapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return StateSnapshot{}, errShelfBusy
	}
	v, err := l.readState(cardID, id)
	if err != nil {
		return StateSnapshot{}, err
	}
	if !v.CanAutomate {
		return StateSnapshot{}, errStateProtected
	}
	if v.Revision != revision {
		return StateSnapshot{}, errStateStale
	}
	if enabled == v.AutomaticEnabled {
		return v.StateSnapshot, nil
	}
	v.t[0].StateDisabled = !enabled
	v.t[0].Revision++
	if err = v.store(); err != nil {
		return StateSnapshot{}, err
	}
	next, err := l.readState(cardID, id)
	return next.StateSnapshot, err
}
