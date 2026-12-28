package tavern

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// The manifest points into the original document. A ST uid need not match
// its object key, and V3 duplicates keep the last row at the first id's slot.
func packWorldBook(raw []byte) (worldBook, []string, error) {
	var doc fields
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\uFEFF")), &doc) != nil || len(doc["entries"]) == 0 {
		return worldBook{}, nil, errPackInvalid
	}
	rows := doc["entries"]
	book, err := parseBook(encoded(fields{"entries": rows}))
	if err != nil {
		return worldBook{}, nil, errPackInvalid
	}
	_ = json.Unmarshal(doc["name"], &book.Name)
	pointers := make([]string, len(book.Entries))
	if rows[0] == '{' {
		for i, key := range worldFields(rows).keys {
			pointers[i] = stateChild("/entries", key)
		}
		return book, pointers, nil
	}
	var entries []fields
	if json.Unmarshal(rows, &entries) != nil {
		return worldBook{}, nil, errPackInvalid
	}
	latest := make(map[string]string, len(entries))
	for i, row := range entries {
		index := strconv.Itoa(i)
		id := index
		if raw := row["id"]; raw != nil && string(raw) != "null" {
			id = worldID(raw)
		}
		latest[id] = "/entries/" + index
	}
	for i, entry := range book.Entries {
		pointers[i] = latest[entry.uid]
	}
	return book, pointers, nil
}
