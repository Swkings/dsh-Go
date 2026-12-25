package tavern

import (
	"bytes"
	"encoding/json"
)

// ST shares the selected row's flags across all swipes. The original DSH
// chatJsonl v1 envelope carries an alternate's own message fields.
func (n *node) bindPortable(alternate bool) {
	raw := n.Row["extra"]
	if !bytes.Contains(raw, []byte("chatJsonl")) {
		return
	}
	var extra struct {
		DSHGo struct {
			ChatJSONL struct {
				Version                      int
				Role, SpeakerCharacterID, At string
				Message                      fields
				Hidden                       *bool
				Text                         *string
			}
		}
	}
	if json.Unmarshal(raw, &extra) != nil {
		return
	}
	p := extra.DSHGo.ChatJSONL
	if p.Version != 1 {
		return
	}
	if alternate {
		if p.Message != nil {
			for _, key := range []string{"name", "is_user", "is_system"} {
				delete(n.Row, key)
				if value := p.Message[key]; value != nil {
					n.Row[key] = value
				}
			}
		}
		if p.Text != nil {
			n.Row["mes"] = encoded(*p.Text)
		}
	}
	if p.At != "" && n.Row["send_date"] == nil {
		n.Row["send_date"] = encoded(p.At)
	}
	if n.role() == "user" {
		return
	}
	// A system role is always excluded from prompts. Its independent
	// hidden bit may be false even though ST must receive is_system=true.
	if p.Role == "system" {
		n.System = true
		if p.Hidden != nil {
			n.Row["is_system"] = encoded(*p.Hidden)
		}
	} else if n.SpeakerID == "" && p.SpeakerCharacterID != "" && !n.isNarrator() {
		n.SpeakerID = p.SpeakerCharacterID
	}
}

func (n node) jsonlExtra(selected node) json.RawMessage {
	raw := n.Row["extra"]
	if !n.System && !n.Narrator && n.SpeakerID == "" && n.hidden() == (selected.hidden() || selected.System) &&
		n.role() == selected.role() && n.text("name") == selected.text("name") && !bytes.Contains(raw, []byte("chatJsonl")) {
		return raw
	}
	extra, own, portable, message := fields{}, fields{}, fields{}, fields{}
	// Keep extensions opaque unless they use a supported object shape.
	if !readObject(raw, &extra) || !readObject(extra["dshgo"], &own) || !readObject(own["chatJsonl"], &portable) ||
		len(portable) > 0 && string(portable["version"]) != "1" || !readObject(portable["message"], &message) {
		return raw
	}
	message["is_system"] = encoded(n.hidden() || n.System)
	message["is_user"] = encoded(n.role() == "user")
	message["name"] = encoded(n.text("name"))
	portable["version"] = encoded(1)
	portable["message"] = encoded(message)
	portable["role"] = encoded(n.treeRole())
	portable["hidden"] = encoded(n.hidden())
	if n.SpeakerID != "" {
		portable["speakerCharacterId"] = encoded(n.SpeakerID)
	}
	if text := n.text("mes"); text != n.Swipe || portable["text"] != nil {
		portable["text"] = encoded(text)
	}
	own["chatJsonl"] = encoded(portable)
	extra["dshgo"] = encoded(own)
	return encoded(extra)
}

func readObject(raw json.RawMessage, out *fields) bool {
	return raw == nil || string(raw) == "null" || json.Unmarshal(raw, out) == nil
}
