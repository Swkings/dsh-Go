package tavern

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	errHostInUse    = errors.New("tavern/group-host-in-use")
	errChatMissing  = errors.New("tavern/chat-not-found")
	errShelfBusy    = errors.New("tavern/chat-busy")
	errShelfStorage = errors.New("tavern/storage")
)

// Imported and migrated cards keep the original container as their identity.
// A link or an unrelated directory is never a valid deletion target.
func shelfCard(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return errChatMissing
	}
	if err != nil || !info.IsDir() {
		return errShelfStorage
	}
	marker, err := os.Lstat(filepath.Join(dir, "card"))
	if err != nil || !marker.Mode().IsRegular() {
		return errShelfStorage
	}
	return nil
}

func (l *Library) DeleteChat(cardID, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return err
	}
	if l.busy[id] {
		return errShelfBusy
	}
	dir := filepath.Dir(path)
	if err = shelfCard(dir); err != nil {
		return err
	}
	// Hide the shelf entry first. Removing a tree before its original would
	// make readTree silently fall back to the initial, unedited conversation.
	var targets []string
	for _, suffix := range []string{".jsonl", ".tree", ".director", ".rolls"} {
		name := path + suffix
		entry, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !entry.Mode().IsRegular() {
			return errShelfStorage
		}
		targets = append(targets, name)
	}
	if len(targets) == 0 {
		return errChatMissing
	}
	return l.removeShelfRecords(dir, path, targets, nil)
}

func (l *Library) DeleteCharacter(cardID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return err
	}
	root := filepath.Dir(dir)
	cards, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errShelfStorage
	}
	var targets []string
	var memberships []rosterEdit
	busy := false
	for _, card := range cards {
		owned := card.Name() == cardID
		if owned {
			if err = shelfCard(dir); err != nil {
				return errShelfStorage
			}
			targets = append(targets, dir)
		}
		if !card.IsDir() || !idPattern.MatchString(card.Name()) {
			continue
		}
		folder := filepath.Join(root, card.Name())
		files, err := os.ReadDir(folder)
		if err != nil {
			return errShelfStorage
		}
		for _, file := range files {
			ext := filepath.Ext(file.Name())
			id := strings.TrimSuffix(file.Name(), ext)
			if (ext != ".jsonl" && ext != ".tree") || !idPattern.MatchString(id) {
				continue
			}
			if owned && l.busy[id] {
				busy = true
			}
			if ext != ".tree" {
				continue
			}
			path := filepath.Join(folder, file.Name())
			if !file.Type().IsRegular() {
				return errShelfStorage
			}
			edit, err := removeMember(path, cardID, owned)
			if err != nil {
				return err
			}
			if edit != nil {
				busy = busy || l.busy[id]
				memberships = append(memberships, *edit)
			}
		}
	}
	if busy {
		return errShelfBusy
	}
	if len(targets)+len(memberships) == 0 {
		return nil
	}
	return l.removeShelfRecords(root, dir, targets, memberships)
}

type rosterEdit struct {
	path   string
	end    int64
	header []byte
}

// Only inspect the header. Keep historical speaker IDs, selection, undo slots
// and extension data independent of the group's current membership.
func removeMember(path, id string, owned bool) (*rosterEdit, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errShelfStorage
	}
	defer file.Close()
	d := json.NewDecoder(file)
	var header fields
	if token, err := d.Token(); err != nil || token != json.Delim('[') || d.Decode(&header) != nil || header == nil {
		return nil, errShelfStorage
	}
	if header["Group"] == nil {
		return nil, nil
	}
	// The directory identifies the host even if it left the roster.
	if owned {
		return nil, errHostInUse
	}
	var group fields
	var members []fields
	if json.Unmarshal(header["Group"], &group) != nil || json.Unmarshal(group["members"], &members) != nil {
		return nil, errShelfStorage
	}
	count := len(members)
	members = slices.DeleteFunc(members, func(member fields) bool {
		var actor string
		return json.Unmarshal(member["characterId"], &actor) == nil && actor == id
	})
	if len(members) == count {
		return nil, nil
	}
	group["members"] = encoded(members)
	header["Group"] = encoded(group)
	return &rosterEdit{path, d.InputOffset(), encoded(header)}, nil
}

// Stage removals and keep old rosters until every rename has succeeded.
// Each replacement stays atomic for concurrent exports of a group chat.
func (l *Library) removeShelfRecords(root, target string, paths []string, memberships []rosterEdit) (err error) {
	trash, err := os.MkdirTemp(root, ".trash-")
	if err != nil {
		return errShelfStorage
	}
	var rollback []move
	defer func() {
		if err != nil {
			restored := true
			for _, original := range slices.Backward(rollback) {
				if os.Rename(original.from, original.to) != nil {
					restored = false
				}
			}
			// Retain the only copy if storage failed during rollback.
			if !restored {
				return
			}
		}
		if os.RemoveAll(trash) != nil {
			err = errShelfStorage
		}
	}()
	for _, edit := range memberships {
		before, e := os.ReadFile(edit.path)
		if e != nil || int64(len(before)) <= edit.end || !json.Valid(before) {
			return errShelfStorage
		}
		next := append([]byte{'['}, edit.header...)
		next = append(next, before[edit.end:]...)
		backup := filepath.Join(trash, rand.Text())
		if os.WriteFile(backup, before, 0600) != nil || save(edit.path, next) != nil {
			return errShelfStorage
		}
		rollback = append(rollback, move{backup, edit.path})
	}
	for _, path := range paths {
		backup := filepath.Join(trash, rand.Text())
		if os.Rename(path, backup) != nil {
			return errShelfStorage
		}
		rollback = append(rollback, move{backup, path})
	}
	// Migration IDs are deterministic. Neither an old preview nor an undo
	// token may attach data to a future reimport at the same path.
	l.selection = nil
	l.clearScriptContext()
	for path := range l.directors {
		if path == target || filepath.Dir(path) == target {
			l.stopDirector(path)
		}
	}
	for path := range l.directorSaveErrors {
		if path == target || filepath.Dir(path) == target {
			delete(l.directorSaveErrors, path)
		}
	}
	for token, batch := range l.deletions {
		if batch.path == target || filepath.Dir(batch.path) == target {
			delete(l.deletions, token)
		}
	}
	return nil
}
