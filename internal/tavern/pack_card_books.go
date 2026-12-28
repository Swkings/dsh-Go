package tavern

import (
	"bytes"
	"encoding/json"
)

// ST object order affects runtime tie-breaking. Append in the loader's
// global/chat/character order without sorting existing object keys.
func (p *cardExportPlan) mergeBooks(chosen []cardExportResource, result *PackCardPreview) error {
	current, exists := p.data["character_book"]
	book, _ := current.(storyObject)
	if !exists {
		book = storyObject{"entries": []any{}}
	}
	rows, list := book["entries"].([]any)
	_, st := book["entries"].(storyObject)
	var appended bytes.Buffer
	for _, scope := range []string{"global", "chat", "character"} {
		for _, r := range chosen {
			if r.Kind != "lorebook" || r.Scope != scope {
				continue
			}
			if !list && !st {
				return errPackCardUnsupported
			}
			doc := storyJSON(packResourceJSON(r.raw, r.Kind)).(storyObject)
			_, sourceList := doc["entries"].([]any)
			for i, entry := range r.book.Entries {
				tokens, _ := stateTokens(r.pointers[i])
				value, _ := stateLookup(doc, tokens)
				row, ok := value.(storyObject)
				if !ok {
					return errPackCardUnsupported
				}
				if err := cardExportIssue(row); err != nil {
					return err
				}
				id := p.exportID("worldInfo", r, i)
				if sourceList != list && !convertExportEntry(entry, row, list) {
					return errPackCardUnsupported
				}
				if list {
					row["id"] = id
					rows = append(rows, row)
				} else {
					row["uid"] = id
					if appended.Len() > 0 || len(book["entries"].(storyObject)) > 0 {
						appended.WriteByte(',')
					}
					appended.Write(encoded(id))
					appended.WriteByte(':')
					appended.Write(encoded(row))
				}
			}
			result.Books++
			result.Entries += r.Entries
		}
	}
	if st {
		appended.WriteByte('}')
		book["entries"] = json.RawMessage(append(p.bookRows[:len(p.bookRows)-1:len(p.bookRows)-1], appended.Bytes()...))
	} else if result.Books > 0 {
		book["entries"] = rows
	}
	if result.Books > 0 {
		p.data["character_book"] = book
	}
	return nil
}

// Use the same names that convertCharacterEntry consumes. A V3 extension
// can contain ignored ST-shaped fields, which must not become active.
var exportWorldFields = map[string]string{
	"position": "position", "excludeRecursion": "exclude_recursion", "preventRecursion": "prevent_recursion",
	"delayUntilRecursion": "delay_until_recursion", "displayIndex": "display_index", "probability": "probability",
	"useProbability": "useProbability", "depth": "depth", "selectiveLogic": "selectiveLogic", "outletName": "outlet_name",
	"group": "group", "groupOverride": "group_override", "groupWeight": "group_weight", "scanDepth": "scan_depth",
	"caseSensitive": "case_sensitive", "matchWholeWords": "match_whole_words", "useGroupScoring": "use_group_scoring",
	"automationId": "automation_id", "role": "role", "vectorized": "vectorized", "sticky": "sticky", "cooldown": "cooldown",
	"delay": "delay", "matchPersonaDescription": "match_persona_description", "matchCharacterDescription": "match_character_description",
	"matchCharacterPersonality": "match_character_personality", "matchCharacterDepthPrompt": "match_character_depth_prompt",
	"matchScenario": "match_scenario", "matchCreatorNotes": "match_creator_notes", "triggers": "triggers", "ignoreBudget": "ignore_budget",
}

func convertExportEntry(entry worldEntry, row storyObject, toList bool) bool {
	var converted any
	if toList {
		if row["position"] == nil || len(entry.Key) > 0 && len(entry.KeySecondary) > 0 && row["selectiveLogic"] == nil {
			return false
		}
		for from, to := range map[string]string{"key": "keys", "keysecondary": "secondary_keys", "order": "insertion_order"} {
			delete(row, to)
			if value, ok := row[from]; ok {
				row[to] = value
			}
		}
		ext, _ := row["extensions"].(storyObject)
		if ext == nil {
			ext = storyObject{}
		}
		for from, to := range exportWorldFields {
			delete(ext, to)
			if value, ok := row[from]; ok {
				ext[to] = value
			}
		}
		delete(row, "position")
		ext["useProbability"] = entry.UseProbability
		row["extensions"] = ext
		row["enabled"] = !entry.Disable
		converted = []any{row}
	} else {
		for _, key := range []string{"uid", "world", "key", "keysecondary", "comment", "content", "constant", "selective", "order", "disable", "characterFilter"} {
			delete(row, key)
		}
		for key := range exportWorldFields {
			delete(row, key)
		}
		for key, v := range entry.raw.values {
			row[key] = storyJSON(v)
		}
		converted = storyObject{"0": row}
	}
	book, err := parseBook(encoded(storyObject{"entries": converted}))
	if err != nil {
		return false
	}
	// Reload through the ordinary evaluator before accepting a change of
	// format. Raw identity and display metadata are intentionally private.
	execution := func(e worldEntry) []byte {
		if e.Triggers == nil {
			e.Triggers = []string{}
		}
		if e.KeySecondary == nil {
			e.KeySecondary = []string{}
		}
		if e.DelayUntilRecursion == nil {
			e.DelayUntilRecursion = false
		}
		return encoded(e)
	}
	return bytes.Equal(execution(entry), execution(book.Entries[0]))
}
