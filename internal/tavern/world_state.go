package tavern

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"strings"
)

type worldOrigin struct{ ID, Source, Name string }

type worldConfig struct {
	Settings  worldSettings
	Books     map[string]worldOrigin
	Character string
	Tags      []string
	Persona   string
}

type worldIdentity struct {
	AvatarFilename string
	TagIDs         []string
}

type legacyWorldSettings struct {
	legacyPromptSettings
	Lorebooks           map[string][]string
	WorldInfo           json.RawMessage
	STLorebookIDs       map[string]string
	CharacterIdentities map[string]worldIdentity
	CharacterIdentity   worldIdentity
}

func (settings legacyWorldSettings) config(character string, defaults worldSettings) *worldConfig {
	profile := settings.CharacterIdentities[character]
	if override := settings.CharacterIdentity; override.AvatarFilename != "" {
		profile.AvatarFilename = override.AvatarFilename
	}
	if tags := settings.CharacterIdentity.TagIDs; tags != nil {
		profile.TagIDs = tags
	}
	name := profile.AvatarFilename
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	cfg := &worldConfig{
		Settings:  defaults,
		Books:     map[string]worldOrigin{embeddedBook: {ID: character + ":card", Source: "character"}},
		Character: name, Tags: profile.TagIDs,
	}
	json.Unmarshal(settings.WorldInfo, &cfg.Settings)
	return cfg
}

func (t tree) worldAt(parent int) *worldState {
	for {
		if t[parent].World != nil || parent == 0 {
			return t[parent].World
		}
		parent = t[parent].Parent
	}
}

func (t tree) worldHeader() fields {
	leaf := 0
	for t[leaf].Next != 0 {
		leaf = t[leaf].Next
	}
	header := t[0].Row
	state := t.worldAt(leaf)
	vars := t[leaf].macroState()
	if state == nil && vars["variables"] == nil && vars["stChatIdHash"] == nil {
		return header
	}
	metadata := fields{}
	if raw := header["chat_metadata"]; raw != nil && string(raw) != "null" {
		if json.Unmarshal(raw, &metadata) != nil {
			return header
		}
	}
	if state != nil {
		delete(metadata, "timedWorldInfo")
		delete(metadata, "decoratorState")
		delete(metadata, "greetingIndex")
		if state.Timed != nil {
			metadata["timedWorldInfo"] = state.Timed
		}
		if state.Decorators != nil {
			metadata["decoratorState"] = state.Decorators
		}
		if state.Greeting != nil {
			metadata["greetingIndex"] = encoded(*state.Greeting)
		}
	}
	if v := vars["variables"]; v != nil {
		metadata["variables"] = v
	}
	if h := vars["stChatIdHash"]; h != nil {
		if string(h) == "null" {
			delete(metadata, "chat_id_hash")
		} else {
			metadata["chat_id_hash"] = h
		}
	}
	header = maps.Clone(header)
	header["chat_metadata"] = encoded(metadata)
	return header
}

// Reconstruct the old physical checkpoints separately from any portable
// node override. Never import scripts or unrelated gameplay state here.
func readLegacyStates(ctx context.Context, db *sql.DB, chatID string, t tree, index map[string]int) error {
	rows, err := db.QueryContext(ctx, `SELECT n.id,s.full_json,s.delta_json
		FROM nodes n JOIN node_states s ON n.id=s.node_id WHERE n.chat_id=? ORDER BY n.depth,n.seq`, chatID)
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	snapshots := make([]fields, len(t))
	for rows.Next() {
		var id, delta string
		var checkpoint sql.NullString
		if rows.Scan(&id, &checkpoint, &delta) != nil {
			return errDatabase
		}
		i := index[id]
		if i == 0 {
			continue
		}
		var state worldState
		var vars fields
		if checkpoint.Valid {
			if json.Unmarshal([]byte(checkpoint.String), &state) != nil {
				return errDatabase
			}
			var raw fields
			if json.Unmarshal([]byte(checkpoint.String), &raw) != nil {
				return errDatabase
			}
			vars = fields{}
			for _, key := range []string{"variables", "stChatId", "stChatIdHash"} {
				if raw[key] != nil {
					vars[key] = raw[key]
				}
			}
			t[i].World = &state
		} else {
			var operations []struct {
				Op, Path string
				Value    json.RawMessage
			}
			if json.Unmarshal([]byte(delta), &operations) != nil {
				return errDatabase
			}
			changed := false
			vars = fields{}
			maps.Copy(vars, snapshots[t[i].Parent])
			for _, op := range operations {
				switch op.Path {
				case "/timedWorldInfo", "/decoratorState", "/greetingIndex", "/variables", "/stChatId", "/stChatIdHash":
				default:
					continue
				}
				switch op.Op {
				case "remove":
					op.Value = nil
				case "add", "replace":
					if op.Value == nil {
						return errDatabase
					}
				default:
					return errDatabase
				}
				if op.Path == "/variables" || op.Path == "/stChatId" || op.Path == "/stChatIdHash" {
					if op.Value == nil {
						delete(vars, op.Path[1:])
					} else {
						vars[op.Path[1:]] = op.Value
					}
					continue
				}
				if !changed {
					if previous := t.worldAt(t[i].Parent); previous != nil {
						state = *previous
					}
					changed = true
				}
				switch op.Path {
				case "/timedWorldInfo":
					state.Timed = op.Value
				case "/decoratorState":
					state.Decorators = op.Value
				case "/greetingIndex":
					state.Greeting = nil
					if op.Value != nil && json.Unmarshal(op.Value, &state.Greeting) != nil {
						return errDatabase
					}
				}
			}
			if changed {
				t[i].World = &state
			}
		}
		snapshots[i] = vars
		if t[i].macroState() == nil && t[i].putMacroState(vars) != nil {
			return errDatabase
		}
	}
	if rows.Err() != nil {
		return errDatabase
	}
	return nil
}
