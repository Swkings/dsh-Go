package tavern

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"unicode/utf8"
)

type worldBook struct {
	Name               string
	Entries            []worldEntry
	id, source, stName string
	directorMemory     bool
}

type worldEntry struct {
	Key, KeySecondary                                []string
	Content                                          string
	Constant, Selective, Disable                     bool
	SelectiveLogic                                   int
	CaseSensitive, MatchWholeWords                   *bool
	ScanDepth                                        *int
	Order                                            float64
	Position, Depth, Role                            int
	OutletName                                       string
	UseProbability                                   bool
	Probability                                      float64
	IgnoreBudget, ExcludeRecursion, PreventRecursion bool
	DelayUntilRecursion                              any
	Sticky, Cooldown, Delay                          any
	Group                                            string
	GroupOverride                                    bool
	GroupWeight                                      float64
	UseGroupScoring                                  *bool
	Triggers                                         []string
	CharacterFilter                                  struct {
		IsExclude   bool
		Names, Tags []string
	}
	MatchPersonaDescription, MatchCharacterDescription, MatchCharacterPersonality bool
	MatchCharacterDepthPrompt, MatchScenario, MatchCreatorNotes                   bool
	UseRegex                                                                      bool `json:"use_regex"`
	uid                                                                           string
	raw                                                                           worldObject
}

var errBook = errors.New("tavern/invalid-lorebook")

func parseBook(raw []byte) (worldBook, error) {
	var source struct {
		Name                string
		Entries             json.RawMessage
		Format, STWorldName string
		Version             json.RawMessage
		Book                json.RawMessage
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) || json.Unmarshal(raw, &source) != nil {
		return worldBook{}, errBook
	}
	stName := ""
	if source.Entries == nil && source.Format == "dshgo-lorebook" && string(source.Version) == "1" {
		stName = source.STWorldName
		if json.Unmarshal(source.Book, &source) != nil {
			return worldBook{}, errBook
		}
	}
	if len(source.Entries) == 0 {
		return worldBook{}, errBook
	}
	book := worldBook{Name: source.Name, stName: stName}
	var rows worldObject
	indexes := map[string]int{}
	switch source.Entries[0] {
	case '[':
		var list []json.RawMessage
		if json.Unmarshal(source.Entries, &list) != nil {
			return worldBook{}, errBook
		}
		for index, item := range list {
			var row fields
			if json.Unmarshal(item, &row) != nil || row == nil {
				return worldBook{}, errBook
			}
			id := strconv.Itoa(index)
			if raw := row["id"]; raw != nil && string(raw) != "null" {
				id = worldID(raw)
			}
			rows.set(id, item)
			indexes[id] = index
		}
		orderWorldKeys(rows.keys)
	case '{':
		rows = worldFields(source.Entries)
	default:
		return worldBook{}, errBook
	}
	for _, key := range rows.keys {
		raw := rows.values[key]
		if raw[0] != '{' {
			return worldBook{}, errBook
		}
		row := worldFields(raw)
		original := row.values
		if index, portable := indexes[key]; portable {
			if ext := original["extensions"]; ext != nil && ext[0] != '{' && string(ext) != "null" {
				return worldBook{}, errBook
			}
			row = convertCharacterEntry(original, index)
			raw = encoded(row.values)
		}
		entry := worldEntry{Order: 100, Depth: 4, Probability: 100, GroupWeight: 100, uid: key, raw: row}
		if json.Unmarshal(raw, &entry) != nil {
			return worldBook{}, errBook
		}
		if uid := row.values["uid"]; uid != nil && string(uid) != "null" {
			entry.uid = worldID(uid)
		}
		if cs := original["case_sensitive"]; cs != nil && string(cs) != "null" {
			json.Unmarshal(cs, &entry.CaseSensitive)
		}
		entry.UseRegex = string(original["use_regex"]) == "true"
		book.Entries = append(book.Entries, entry)
	}
	return book, nil
}

// The insertion order of the ST template participates in the stored timer ID.
// Extensions are also included verbatim, even fields the evaluator ignores.
func convertCharacterEntry(raw fields, index int) worldObject {
	var ext fields
	json.Unmarshal(raw["extensions"], &ext)
	var row worldObject
	put := func(name string, value json.RawMessage, fallback any) {
		if value == nil || string(value) == "null" {
			value = encoded(fallback)
		}
		row.set(name, value)
	}
	if raw["keys"] != nil {
		row.set("key", raw["keys"])
	}
	put("keysecondary", raw["secondary_keys"], []string{})
	put("comment", raw["comment"], "")
	put("content", raw["content"], "")
	put("constant", raw["constant"], false)
	put("vectorized", ext["vectorized"], false)
	put("selective", raw["selective"], false)
	put("selectiveLogic", ext["selectiveLogic"], 0)
	row.set("addMemo", encoded(string(row.values["comment"]) != `""`))
	if raw["insertion_order"] != nil {
		row.set("order", raw["insertion_order"])
	}
	position := 1
	if string(raw["position"]) == `"before_char"` {
		position = 0
	}
	put("position", ext["position"], position)
	row.set("disable", encoded(string(raw["enabled"]) != "true"))
	put("ignoreBudget", ext["ignore_budget"], false)
	put("excludeRecursion", ext["exclude_recursion"], false)
	put("preventRecursion", ext["prevent_recursion"], false)
	put("matchPersonaDescription", ext["match_persona_description"], false)
	put("matchCharacterDescription", ext["match_character_description"], false)
	put("matchCharacterPersonality", ext["match_character_personality"], false)
	put("matchCharacterDepthPrompt", ext["match_character_depth_prompt"], false)
	put("matchScenario", ext["match_scenario"], false)
	put("matchCreatorNotes", ext["match_creator_notes"], false)
	put("delayUntilRecursion", ext["delay_until_recursion"], false)
	put("probability", ext["probability"], 100)
	put("useProbability", ext["useProbability"], true)
	put("depth", ext["depth"], 4)
	put("outletName", ext["outlet_name"], "")
	put("group", ext["group"], "")
	put("groupOverride", ext["group_override"], false)
	put("groupWeight", ext["group_weight"], 100)
	put("scanDepth", ext["scan_depth"], nil)
	put("caseSensitive", ext["case_sensitive"], nil)
	put("matchWholeWords", ext["match_whole_words"], nil)
	put("useGroupScoring", ext["use_group_scoring"], nil)
	put("automationId", ext["automation_id"], "")
	put("role", ext["role"], 0)
	put("sticky", ext["sticky"], nil)
	put("cooldown", ext["cooldown"], nil)
	put("delay", ext["delay"], nil)
	put("triggers", ext["triggers"], []string{})
	row.set("uid", json.RawMessage(cmp.Or(string(raw["id"]), strconv.Itoa(index))))
	put("displayIndex", ext["display_index"], index)
	put("extensions", raw["extensions"], fields{})
	return row
}

// JS enumerates array indices first and retains source order for all other keys.
func orderWorldKeys(keys []string) {
	index := func(s string) uint64 {
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != s {
			return 4294967295
		}
		return n
	}
	slices.SortStableFunc(keys, func(a, b string) int { return cmp.Compare(index(a), index(b)) })
}
