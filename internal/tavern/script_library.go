package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"
)

var (
	errInvalidScript = errors.New("tavern/invalid-script")
	errUnknownScript = errors.New("tavern/unknown-script")
	errScriptOrder   = errors.New("tavern/invalid-script-order")
)

type ScriptEntry struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Folder   bool          `json:"folder"`
	Enabled  bool          `json:"enabled"`
	Children []ScriptEntry `json:"children"`
}

// Preserve the exported helper tree, including unknown fields and the
// scripts/children spelling. The empty id is reserved for the library root.
type scriptRow = map[string]any
type scriptNode struct{ raw, parent scriptRow }
type scriptLibrary struct {
	path  string
	index map[string]scriptNode
}

func scriptChildren(row scriptRow) (string, []any) {
	key := "scripts"
	if row[key] == nil {
		key = "children"
	}
	children, _ := row[key].([]any)
	return key, children
}

func scriptEntry(row scriptRow) ScriptEntry {
	name, _ := row["name"].(string)
	entry := ScriptEntry{
		ID: row["id"].(string), Name: name, Folder: row["type"] == "folder",
		Enabled: row["enabled"] == true, Children: []ScriptEntry{},
	}
	if entry.Folder {
		entry.Enabled = row["enabled"] != false
		_, rows := scriptChildren(row)
		entry.Children = scriptEntries(rows)
	}
	return entry
}

func scriptEntries(rows []any) []ScriptEntry {
	out := make([]ScriptEntry, len(rows))
	for i, row := range rows {
		out[i] = scriptEntry(row.(scriptRow))
	}
	return out
}

func optionalScriptField[T any](row scriptRow, key string) bool {
	value, exists := row[key]
	_, valid := value.(T)
	return !exists || valid
}

func validScript(row scriptRow) bool {
	if _, ok := row["content"].(string); !ok || !optionalScriptField[string](row, "info") ||
		!optionalScriptField[scriptRow](row, "data") || !optionalScriptField[scriptRow](row, "button") {
		return false
	}
	button, _ := row["button"].(scriptRow)
	if !optionalScriptField[bool](button, "enabled") || !optionalScriptField[[]any](button, "buttons") {
		return false
	}
	rows, _ := button["buttons"].([]any)
	for _, v := range rows {
		item, _ := v.(scriptRow)
		if _, ok := item["name"].(string); !ok || !optionalScriptField[bool](item, "visible") {
			return false
		}
	}
	return true
}

func (lib *scriptLibrary) adopt(parent scriptRow, rows []any, importing bool) error {
	for _, v := range rows {
		row, _ := v.(scriptRow)
		if row == nil || !optionalScriptField[string](row, "id") ||
			!optionalScriptField[string](row, "name") || !optionalScriptField[bool](row, "enabled") {
			return errInvalidScript
		}
		id, _ := row["id"].(string)
		if _, used := lib.index[id]; used {
			if !importing {
				return errInvalidScript
			}
			id = rand.Text()
			row["id"] = id
		}
		lib.index[id] = scriptNode{row, parent}
		switch row["type"] {
		case "folder":
			_, kids := scriptChildren(row)
			if kids == nil || lib.adopt(row, kids, importing) != nil {
				return errInvalidScript
			}
		case "script":
			if !validScript(row) {
				return errInvalidScript
			}
		default:
			return errInvalidScript
		}
	}
	return nil
}

func (lib *scriptLibrary) parse(raw []byte, importing bool) ([]any, error) {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff"))
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, errInvalidScript
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return nil, errInvalidScript
	}
	rows, _ := value.([]any)
	if document, ok := value.(scriptRow); ok && importing {
		if _, typed := document["type"]; typed {
			rows = []any{document}
		} else {
			rows = legacyScriptRows(document)
		}
	}
	root := lib.index[""].raw
	if rows == nil || lib.adopt(root, rows, importing) != nil {
		return nil, errInvalidScript
	}
	root["scripts"] = append(lib.rows(), rows...)
	return rows, nil
}

func (lib *scriptLibrary) rows() []any {
	return lib.index[""].raw["scripts"].([]any)
}

const scriptsFile = "scripts.json"

func (l *Library) readScripts() (*scriptLibrary, error) {
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	lib := &scriptLibrary{
		path:  filepath.Join(root, scriptsFile),
		index: map[string]scriptNode{"": {raw: scriptRow{"type": "folder", "scripts": []any{}}}},
	}
	raw, err := os.ReadFile(lib.path)
	if errors.Is(err, os.ErrNotExist) {
		return lib, nil
	}
	if err != nil {
		return nil, errShelfStorage
	}
	if _, err = lib.parse(raw, false); err != nil {
		return nil, errShelfStorage
	}
	return lib, nil
}

func (l *Library) editScripts(edit func(*scriptLibrary) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	lib, err := l.readScripts()
	if err != nil {
		return err
	}
	if err = edit(lib); err != nil {
		return err
	}
	raw, err := json.Marshal(lib.rows())
	if err != nil || os.MkdirAll(filepath.Dir(lib.path), 0700) != nil || save(lib.path, raw) != nil {
		return errShelfStorage
	}
	l.clearScriptContext()
	return nil
}

func (l *Library) GlobalScripts() ([]ScriptEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lib, err := l.readScripts()
	if err != nil {
		return nil, err
	}
	return scriptEntries(lib.rows()), nil
}

func (l *Library) ImportGlobalScripts(raw []byte) ([]ScriptEntry, error) {
	var rows []any
	err := l.editScripts(func(lib *scriptLibrary) error {
		var err error
		rows, err = lib.parse(raw, true)
		return err
	})
	if err != nil {
		return nil, err
	}
	return scriptEntries(rows), nil
}

func (l *Library) ExportGlobalScripts(id string) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lib, err := l.readScripts()
	if err != nil {
		return nil, err
	}
	if id == "" {
		return json.MarshalIndent(lib.rows(), "", "  ")
	}
	if row := lib.index[id].raw; row != nil {
		return json.MarshalIndent(row, "", "  ")
	}
	return nil, errUnknownScript
}

func (l *Library) SetGlobalScriptEnabled(id string, enabled bool) (ScriptEntry, error) {
	var row scriptRow
	err := l.editScripts(func(lib *scriptLibrary) error {
		row = lib.index[id].raw
		if row == nil || id == "" {
			return errUnknownScript
		}
		row["enabled"] = enabled
		return nil
	})
	if err != nil {
		return ScriptEntry{}, err
	}
	return scriptEntry(row), nil
}

func (l *Library) SetGlobalScriptOrder(folderID string, ids []string) error {
	return l.editScripts(func(lib *scriptLibrary) error {
		folder := lib.index[folderID].raw
		if folder == nil {
			return errUnknownScript
		}
		_, rows := scriptChildren(folder)
		if folder["type"] != "folder" || len(ids) != len(rows) {
			return errScriptOrder
		}
		byID := map[string]scriptRow{}
		for _, v := range rows {
			row := v.(scriptRow)
			byID[row["id"].(string)] = row
		}
		for i, id := range ids {
			row := byID[id]
			if row == nil {
				return errScriptOrder
			}
			rows[i] = row
			delete(byID, id)
		}
		return nil
	})
}

func (l *Library) DeleteGlobalScript(id string) error {
	return l.editScripts(func(lib *scriptLibrary) error {
		parent := lib.index[id].parent
		if parent == nil {
			return errUnknownScript
		}
		key, rows := scriptChildren(parent)
		parent[key] = slices.DeleteFunc(rows, func(v any) bool { return v.(scriptRow)["id"] == id })
		return nil
	})
}
