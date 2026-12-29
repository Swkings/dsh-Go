// SPDX-FileCopyrightText: 2026 DeepSeek
// SPDX-License-Identifier: MIT
// Adapted from deliverables.dart and app/lib/state/artifacts.dart. See THIRD_PARTY_NOTICES.md.
package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// Reads may legitimately target files outside the current workspace. Recheck
// the declared or inferred path at the durable boundary before requesting bytes.
func (c *Client) CheckArtifact(ctx context.Context, id, cwd string, endSeq int64, name string) error {
	invalid := errors.New("session/artifact-invalid")
	if endSeq < 1 || name == "" || c.IsSubagent(id) {
		return invalid
	}
	raw, err := c.Call(ctx, "session/page", object{"request": object{
		"address": c.address(id), "throughSeq": endSeq,
		"maxMessages": 500, "turnWindow": object{"minMessages": 1, "minTurns": 1},
	}})
	if err != nil {
		return err
	}
	state := transcript{artifacts: artifactTrace{cwd: cwd}}
	page, _, err := state.readPage(obj(raw), endSeq)
	if err != nil {
		return err
	}
	for _, group := range page.Artifacts {
		if group.EndSeq == endSeq && slices.ContainsFunc(group.Files, func(f Artifact) bool { return f.Path == name }) {
			return nil
		}
	}
	return invalid
}

// Keep delivery separate from messages: neither an export nor a fork should
// acquire an extra assistant response when a turn ends.
type TurnArtifacts struct {
	Turn   int64      `json:"turn"`
	EndSeq int64      `json:"endSeq"`
	Files  []Artifact `json:"files"`
}

type Artifact struct {
	Path        string `json:"path"`
	Origin      string `json:"origin"`
	Description string `json:"description,omitempty"`
}

type artifactTrace struct {
	cwd      string
	turn     int64
	declared bool
	files    []Artifact
	index    map[string]int
	reply    string
	evidence []string
}

func (t *transcript) project(e object, seq int64) (*Message, []TurnArtifacts) {
	m := t.files.message(e, seq)
	if t.subagent {
		return m, nil
	}
	return m, t.artifacts.observe(e, seq, m, t.files.created)
}

func (a *artifactTrace) observe(e object, seq int64, msg *Message, created string) []TurnArtifacts {
	data := obj(e["data"])
	turn, ok := integer(data["turn"])
	switch e["type"] {
	case "turn/start":
		*a = artifactTrace{cwd: a.cwd, turn: turn}
		return nil
	case "turn/end":
		defer func() { *a = artifactTrace{cwd: a.cwd} }()
	}
	// A page may start halfway through a turn. Do not mistake a partial
	// history for proof that this turn didn't declare any files.
	if !ok || turn < 1 || turn != a.turn {
		return nil
	}
	switch e["type"] {
	case "deliverables/presented":
		if str(data["callId"]) == "" {
			return nil
		}
		for _, raw := range list(data["files"]) {
			item := obj(raw)
			name := str(item["path"])
			note, valid := item["description"].(string)
			if strings.TrimSpace(name) == "" || (!valid && item["description"] != nil) {
				continue
			}
			if !a.declared {
				*a = artifactTrace{cwd: a.cwd, turn: turn, declared: true}
			}
			note = strings.TrimSpace(note)
			if privacy.UnsafeLabel(note) || previewHidden.MatchString(note) {
				note = ""
			}
			a.add(Artifact{Path: artifactPath(name, a.cwd, false), Origin: "delivered", Description: note})
		}
	case "turn/end":
		if !a.declared {
			for _, name := range linkedArtifacts(a.reply, a.cwd) {
				base := artifactName(name)
				if isArtifactPath(name) && slices.ContainsFunc(a.evidence, func(s string) bool { return strings.Contains(s, base) }) {
					a.add(Artifact{Path: name, Origin: "linked"})
				}
			}
		}
		if len(a.files) > 0 {
			return []TurnArtifacts{{Turn: turn, EndSeq: seq, Files: a.files}}
		}
	default:
		if !a.declared {
			a.fallback(e, data, msg, created)
		}
	}
	return nil
}

func (a *artifactTrace) add(file Artifact) {
	if file.Path == "" {
		return
	}
	if a.index == nil {
		a.index = map[string]int{}
	}
	if i, ok := a.index[file.Path]; ok {
		if a.declared {
			a.files[i] = file
		}
		return
	}
	a.index[file.Path] = len(a.files)
	a.files = append(a.files, file)
}

func (a *artifactTrace) fallback(e, data object, m *Message, created string) {
	switch e["type"] {
	case "tool/call":
		arg := str(data["arguments"])
		if values := obj(data["arguments"]); values != nil {
			raw, _ := json.Marshal(values)
			arg = string(raw)
		}
		a.evidence = append(a.evidence, arg)
	case "tool/result":
		if m != nil && !m.ToolFailed {
			a.evidence = append(a.evidence, m.Text)
		}
		if isArtifactPath(created) {
			a.add(Artifact{Path: artifactPath(created, a.cwd, false), Origin: "written"})
		}
	case "assistant/message":
		if m != nil && strings.TrimSpace(m.Text) != "" {
			a.reply = m.Text
		}
	}
}

func createdPath(meta object, argument string) string {
	if recorded := str(meta["path"]); strings.HasPrefix(recorded, "/") {
		return recorded
	}
	return argument
}
