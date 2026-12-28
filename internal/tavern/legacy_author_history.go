package tavern

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// Positive slots identify books, negative slots identify primary cards.
// Zero carries dependencies only. No old change or resource IDs are saved.
type authorHistory struct {
	Bases map[int]authorBase
	Steps []authorStep
}

type authorBase struct {
	JSON     []byte
	Original []byte `json:",omitempty"`
}

type authorStep struct {
	Slot    int
	Depends []int
	Remove  bool
	Path    []string `json:",omitempty"`
	Value   []byte   `json:",omitempty"`
}

func authorHistoryID(source [32]byte, raw []byte) string {
	return legacyID("author-history:"+string(source[:]), string(raw))
}

// legacyAuthorCandidates has already validated the whole revision, including
// pointer overlap and transitive dependencies. Only changes inside an export
// root can be replayed without retaining a card or a book's local envelope.
func (m *migration) projectAuthorHistory(text string, projections []authorProjection) []byte {
	if len(projections) == 0 || projections[0].owner == "" || projections[0].file.Changes == 0 {
		return nil
	}
	primary := map[string]int{}
	for i, p := range projections {
		if _, ok := m.cards[p.owner]; !ok {
			return nil
		}
		primary[p.owner] = -(i + 1)
	}
	var doc fields
	var saved, changes []fields
	if json.Unmarshal([]byte(strings.TrimPrefix(text, "\uFEFF")), &doc) != nil || json.Unmarshal(doc["sources"], &saved) != nil || json.Unmarshal(doc["changes"], &changes) != nil {
		return nil
	}
	type target struct {
		slot int
		root []string
		base authorBase
	}
	sources := map[string]target{}
	books := 0
	for _, row := range saved {
		src := storyJSON(row["target"]).(storyObject)
		kind, id := src["kind"].(string), src["id"].(string)
		var item target
		if kind == "character" {
			item.slot = primary[id]
			item.root = []string{"data", "extensions", "dshgo"}
			var envelope, data, extensions fields
			json.Unmarshal(row["base"], &envelope)
			json.Unmarshal(envelope["data"], &data)
			json.Unmarshal(data["extensions"], &extensions)
			item.base.JSON = extensions["dshgo"]
		} else {
			books++
			item.slot = books
			if storyJSON(row["sourceFormat"]) == "dshgo-lorebook" {
				var wrapped fields
				json.Unmarshal(row["base"], &wrapped)
				item.root = []string{"book"}
				item.base.JSON = wrapped["book"]
			} else {
				item.base.JSON = row["base"]
				original := []byte(storyJSON(row["rawText"]).(string))
				if !bytes.Equal(original, item.base.JSON) {
					item.base.Original = original
				}
			}
		}
		sources[kind+":"+id] = item
	}
	h := authorHistory{Bases: map[int]authorBase{}}
	numbers := map[string]int{}
	for i, row := range changes {
		ch := authorStep{Remove: storyJSON(row["operation"]) == "remove", Depends: []int{}}
		deps, _ := stateNames(storyJSON(row["dependsOn"]))
		for _, d := range deps {
			ch.Depends = append(ch.Depends, numbers[d])
		}
		numbers[storyJSON(row["id"]).(string)] = i + 1
		src := sources[storyJSON(row["physicalResourceId"]).(string)]
		path, _ := stateTokens(storyJSON(row["path"]))
		if statePrefix(path, src.root) && len(path) < len(src.root) {
			return nil
		}
		if src.slot != 0 && statePrefix(src.root, path) {
			if _, ok := h.Bases[src.slot]; !ok {
				if !safeHistoryJSON(src.base.JSON) || !safeHistoryJSON(src.base.Original) {
					return nil
				}
				h.Bases[src.slot] = src.base
			}
			ch.Slot, ch.Path = src.slot, path[len(src.root):]
			for _, token := range ch.Path {
				if !safeHistoryText(token) {
					return nil
				}
			}
			if !ch.Remove {
				ch.Value = row["value"]
				if ch.Value == nil {
					ch.Value = []byte("null")
				}
				if !safeHistoryJSON(ch.Value) {
					return nil
				}
			}
		}
		h.Steps = append(h.Steps, ch)
	}
	if len(h.Bases) == 0 {
		return nil
	}
	return encoded(h)
}

var historyMedia = regexp.MustCompile(`(?i)data:(?:image/|audio/|video/|[^,\s]*;base64,)`)

func safeHistoryText(s string) bool {
	switch strings.ToLower(s) {
	case "authorityrevision", "mediarefs", "asseturi", "assets", "importreport", "physicalresourceid",
		"grants", "permissions", "scriptgrants", "secretslots", "rawtext", "identitytext":
		return false
	}
	return !privacy.Sensitive(s+":") && !historyMedia.MatchString(s)
}

// Inspect decoded strings before persisting a new history, including escaped
// names, assignment keys and duplicate JSON fields in a verbatim original.
func safeHistoryJSON(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\uFEFF"))))
	d.UseNumber()
	for {
		part, err := d.Token()
		if err != nil {
			return err == io.EOF
		}
		if s, ok := part.(string); ok && !safeHistoryText(s) {
			return false
		}
	}
}
