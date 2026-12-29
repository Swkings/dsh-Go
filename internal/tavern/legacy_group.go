package tavern

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// chats.character_id owns the tree even when the host left the roster.
// The group_chats row alone distinguishes an empty group from a single chat.
func readLegacyGroup(ctx context.Context, db *sql.DB, chat oldChat, header *node, meta fields) error {
	group := &Group{Title: chat.title, Members: []GroupMember{}}
	var initial []byte
	err := db.QueryRowContext(ctx, `SELECT activation,max_speakers,allow_self_responses,initial_state
		FROM group_chats WHERE chat_id=?`, chat.id).Scan(
		&group.Activation, &group.MaxSpeakersPerTurn, &group.AllowSelfResponses, &initial,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil || group.MaxSpeakersPerTurn < 1 ||
		!slices.Contains([]string{"natural", "listOrder", "randomPool", "manual", "director"}, group.Activation) {
		return errDatabase
	}
	rows, err := db.QueryContext(ctx, `SELECT character_id,talkativeness,muted,model_role
		FROM group_members WHERE chat_id=? ORDER BY position`, chat.id)
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	for rows.Next() {
		var member GroupMember
		var id string
		if rows.Scan(&id, &member.Talkativeness, &member.Muted, &member.ModelRole) != nil ||
			member.ModelRole != "main" && member.ModelRole != "helper" {
			return errDatabase
		}
		member.CharacterID = legacyID("card", id)
		group.Members = append(group.Members, member)
	}
	if rows.Err() != nil {
		return errDatabase
	}
	header.Group = group
	// Regenerating the first greeting or dropping the entire path returns
	// to the group's original state, even for groups migrated with messages.
	var state fields
	if json.Unmarshal(initial, &state) != nil {
		return errDatabase
	}
	for _, key := range storySlots {
		if state[key] != nil && meta[key] == nil {
			meta[key] = state[key]
		}
	}
	header.ProtectedState = header.protected(state)
	header.SecretHistory = readSecretHistory(state["dshgoSecretRuntime"])
	// A group without a greeting has no node checkpoint.
	if !chat.root.Valid {
		var world worldState
		if json.Unmarshal(initial, &world) != nil {
			return errDatabase
		}
		if world.Timed != nil || world.Decorators != nil || world.Greeting != nil {
			header.World = &world
		}
		for key, name := range map[string]string{"variables": "variables", "stChatId": "main_chat", "stChatIdHash": "chat_id_hash"} {
			if state[key] != nil && meta[name] == nil {
				meta[name] = state[key]
			}
		}
	}
	header.Row["chat_metadata"] = encoded(meta)
	return nil
}
