package tavern

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const embeddedBook = "card"

type BookInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Entries  int    `json:"entries"`
	Active   bool   `json:"active"`
	Embedded bool   `json:"embedded"`
}

func (l *Library) ImportBook(raw []byte) (string, error) {
	if _, err := parseBook(raw); err != nil {
		return "", err
	}
	root, err := l.root()
	if err != nil {
		return "", err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return saveNewBook(filepath.Join(root, "lorebooks"), raw)
}

func saveNewBook(dir string, raw []byte) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	id := rand.Text()
	path := filepath.Join(dir, id+".json")
	if _, err := os.Lstat(path); err == nil {
		return "", errBook
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return id, save(path, raw)
}

func (l *Library) bookData(cardID, id string) ([]byte, error) {
	if id == embeddedBook {
		dir, err := l.directory(cardID)
		if err != nil {
			return nil, err
		}
		data, err := l.currentCard(dir)
		if err != nil {
			return nil, err
		}
		if card, ok := v3CardData(data); ok {
			if card == nil {
				return nil, errCard
			}
			book := card["character_book"]
			if string(book) == "null" {
				return nil, nil
			}
			return book, nil
		}
		var envelope struct {
			Data struct {
				Book json.RawMessage `json:"character_book"`
			}
		}
		if err = json.Unmarshal(data, &envelope); err != nil {
			return nil, errCard
		}
		if string(envelope.Data.Book) == "null" {
			return nil, nil
		}
		return envelope.Data.Book, nil
	}
	if !idPattern.MatchString(id) {
		return nil, errBook
	}
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(root, "lorebooks", id+".json"))
}

func (l *Library) ExportBook(cardID, id string) ([]byte, error) {
	raw, err := l.bookData(cardID, id)
	if err == nil && raw == nil {
		return nil, errBook
	}
	return raw, err
}

func activeBooks(t tree) []string {
	if t[0].Books == nil {
		return []string{embeddedBook}
	}
	return *t[0].Books
}

func (l *Library) standaloneBookIDs() ([]string, error) {
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(filepath.Join(root, "lorebooks"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var ids []string
	for _, file := range files {
		if id, ok := strings.CutSuffix(file.Name(), ".json"); ok && idPattern.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (l *Library) loadBooks(cardID string, t tree, all bool) ([]BookInfo, []worldBook, error) {
	selected := activeBooks(t)
	ids := selected
	if all {
		books, err := l.standaloneBookIDs()
		if err != nil {
			return nil, nil, err
		}
		ids = append([]string{embeddedBook}, books...)
	}
	return l.readBooks(cardID, ids, selected, t[0].WorldConfig)
}

func (l *Library) readBooks(cardID string, ids, selected []string, cfg *worldConfig) ([]BookInfo, []worldBook, error) {
	var info []BookInfo
	var enabled []worldBook
	for _, id := range ids {
		raw, err := l.bookData(cardID, id)
		if err != nil {
			return nil, nil, err
		}
		if raw == nil {
			continue
		}
		book, err := parseBook(raw)
		if err != nil {
			return nil, nil, err
		}
		active := slices.Contains(selected, id)
		info = append(info, BookInfo{id, cmp.Or(book.Name, "世界书 · "+id[:min(6, len(id))]), len(book.Entries), active, id == embeddedBook})
		if active {
			book.id = id
			if id == embeddedBook {
				book.id, book.source = cardID+":card", "character"
			}
			if cfg != nil {
				if origin, ok := cfg.Books[id]; ok {
					book.source = origin.Source
					book.stName = cmp.Or(origin.Name, book.stName, origin.ID)
				}
			}
			enabled = append(enabled, book)
		}
	}
	return info, enabled, nil
}

func (l *Library) Books(cardID, id string) ([]BookInfo, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	info, _, err := l.loadBooks(cardID, t, true)
	return info, err
}

func (l *Library) UseBook(cardID, id, book string, enabled bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return errors.New("tavern/chat-busy")
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return err
	}
	t, err := readTree(path)
	if err != nil {
		return err
	}
	if _, err := l.ExportBook(cardID, book); err != nil {
		return err
	}
	active := activeBooks(t)
	if enabled && !slices.Contains(active, book) {
		active = append(active, book)
	}
	if !enabled {
		active = slices.DeleteFunc(active, func(old string) bool { return old == book })
	}
	t[0].Books = &active
	return save(path+".tree", encoded(t))
}
