package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"
)

type PackDraftRequest struct {
	CardID        string   `json:"cardId"`
	DraftID       string   `json:"draftId,omitempty"`
	DraftRevision int      `json:"draftRevision,omitempty"`
	SelectChanges bool     `json:"selectChanges,omitempty"`
	ChangeNumbers []int    `json:"changeNumbers,omitempty"`
	PackID        string   `json:"packId"`
	PackVersion   string   `json:"packVersion"`
	SchemaRoots   []string `json:"schemaRoots"`
	BookIDs       []string `json:"bookIds"`
	MediaIDs      []string `json:"mediaIds,omitempty"`
}

var errPackDraftSchema = errors.New("tavern/pack-draft-schema")

func draftPackParts(card []byte, req PackDraftRequest, books [][]byte) (storyObject, map[string][]byte, error) {
	if len(req.BookIDs) != len(books) {
		return nil, nil, errPackInvalid
	}
	var data, extensions fields
	if !utf8.Valid(card) || json.Unmarshal(bytes.TrimPrefix(card, []byte("\uFEFF")), &data) != nil || data == nil {
		return nil, nil, errCard
	}
	// A V1 card can contain a foreign "data" property. Only an envelope
	// selects it, and only the exact extension key is a declaration.
	var spec string
	if raw := data["spec"]; raw != nil && json.Unmarshal(raw, &spec) != nil {
		return nil, nil, errCard
	}
	switch spec {
	case "chara_card_v2", "chara_card_v3":
		var inner fields
		if json.Unmarshal(data["data"], &inner) != nil || inner == nil {
			return nil, nil, errCard
		}
		data = inner
	case "":
	default:
		return nil, nil, errCard
	}
	if ext := data["extensions"]; ext != nil && json.Unmarshal(ext, &extensions) != nil {
		return nil, nil, errCard
	}
	own := storyJSON(extensions["dshgo"])
	patches, err := draftSchemaPatches(own, req.SchemaRoots)
	if err != nil {
		return nil, nil, err
	}
	resources := make([]any, 0, len(books))
	files := make(map[string][]byte, len(books))
	for i, raw := range books {
		book, entries, err := draftPackBook(raw)
		if err != nil {
			return nil, nil, err
		}
		n := strconv.Itoa(i + 1)
		path := "lorebooks/" + n + ".json"
		files[path] = book
		resources = append(resources, storyObject{
			"localId": "lorebook-" + n, "kind": "lorebook", "path": path, "entries": entries,
		})
	}
	manifest := storyObject{
		"formatVersion": 1, "packId": req.PackID, "packVersion": req.PackVersion,
		"schemaPatches": patches, "resources": resources, "references": []any{},
	}
	if extensions["dshgo"] != nil {
		manifest["dshgo"] = own
	}
	return manifest, files, nil
}

func draftSchemaPatches(own any, roots []string) ([]any, error) {
	decl, _ := own.(storyObject)
	state, _ := decl["state"].(storyObject)
	schema, present := state["schema"]
	selected := make(map[string]bool, len(roots))
	for _, root := range roots {
		if !present || selected[root] {
			return nil, errPackDraftSchema
		}
		selected[root] = true
	}
	patches := make([]any, 0, len(roots))
	for _, root := range roots {
		tokens, issue := stateTokens(root)
		if issue != nil {
			return nil, errPackDraftSchema
		}
		// Only literal slashes separate tokens. A property containing a
		// slash is encoded with ~1 and is not a descendant of its prefix.
		for pos, ch := range root {
			if ch == '/' && selected[root[:pos]] {
				return nil, errPackDraftSchema
			}
		}
		node := schema
		for _, token := range tokens {
			properties, ok := packStateProperties(node)
			if !ok {
				return nil, errPackDraftSchema
			}
			node, ok = properties[token]
			if !ok {
				return nil, errPackDraftSchema
			}
		}
		patches = append(patches, storyObject{"path": root, "node": storyCopy(node)})
	}
	return patches, nil
}

func draftPackBook(raw []byte) ([]byte, []any, error) {
	var doc fields
	if !utf8.Valid(raw) || json.Unmarshal(packResourceJSON(raw, "lorebook"), &doc) != nil {
		return nil, nil, errBook
	}
	if doc["entries"] == nil {
		// The old wrapper is local metadata. Preserve only the original
		// book object, including unknown fields and numeric spellings.
		var format string
		if json.Unmarshal(doc["format"], &format) != nil || format != "dshgo-lorebook" || string(doc["version"]) != "1" {
			return nil, nil, errBook
		}
		raw = doc["book"]
		if json.Unmarshal(raw, &doc) != nil {
			return nil, nil, errBook
		}
	}
	book, pointers, err := packWorldBook(raw)
	if err != nil {
		return nil, nil, errBook
	}
	entries := make([]any, len(pointers))
	for i, pointer := range pointers {
		// ST object rows may share a uid. V3 arrays instead collapse equal
		// IDs to the last row, with the original index only as a fallback.
		id := book.Entries[i].uid
		if doc["entries"][0] == '{' {
			tokens, _ := stateTokens(pointer)
			id = tokens[1]
		}
		entries[i] = storyObject{"localId": "entry-" + id, "pointer": pointer}
	}
	return raw, entries, nil
}
