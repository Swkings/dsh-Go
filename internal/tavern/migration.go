package tavern

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type MigrationPreview struct {
	ID              string `json:"id"`
	Version         int    `json:"version"`
	Cards           int    `json:"cards"`
	Chats           int    `json:"chats"`
	Messages        int    `json:"messages"`
	Alternatives    int    `json:"alternatives"`
	Books           int    `json:"books"`
	Presets         int    `json:"presets"`
	Personas        int    `json:"personas"`
	Globals         int    `json:"globals"`
	Regexes         int    `json:"regexes"`
	Packs           int    `json:"packs"`
	Drafts          int    `json:"drafts,omitempty"`
	BookDrafts      int    `json:"bookDrafts,omitempty"`
	SkippedDrafts   int    `json:"skippedDrafts,omitempty"`
	Bindings        int    `json:"bindings,omitempty"`
	EnabledBindings int    `json:"enabledBindings,omitempty"`
	SkippedBindings int    `json:"skippedBindings,omitempty"`
	SkippedAliases  int    `json:"skippedAliases,omitempty"`
	Skipped         int    `json:"skipped"`

	DirectorMemories int `json:"directorMemories"`
	SelectableDrafts int `json:"selectableDrafts,omitempty"`
}

type legacySelection struct {
	source, digest string
	preview        MigrationPreview
}

type move struct{ from, to string }
type stagedCard struct {
	path, destination, name string
	existing                bool
}
type migration struct {
	root, snapshot, digest    string
	preview                   MigrationPreview
	moves                     []move
	cards                     map[string]stagedCard
	books                     map[string]string
	prompts                   legacyPrompts
	globals                   fields
	regexLibraries            map[string]bool
	replacePackCatalog        bool
	enableBindings            bool
	includeHistory            bool
	packIDs, migratedBindings map[string]string
}

var errStale = errors.New("tavern/migration-changed")

func legacyID(kind, id string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + id))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:20])
}

func (l *Library) Preview(ctx context.Context, path string) (MigrationPreview, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.selection = nil
	var base string
	if l.StoragePath != nil {
		// Android's default /data/local/tmp is outside the application sandbox.
		root, err := l.root()
		if err != nil {
			return MigrationPreview{}, err
		}
		base = filepath.Dir(root)
	}
	stage, err := os.MkdirTemp(base, "dsh-tavern-*")
	if err != nil {
		return MigrationPreview{}, err
	}
	defer os.RemoveAll(stage)
	plan, err := l.prepare(ctx, path, stage)
	if err != nil {
		return MigrationPreview{}, err
	}
	plan.preview.ID = rand.Text()
	l.selection = &legacySelection{path, plan.digest, plan.preview}
	return plan.preview, nil
}

// Rebuild from the selected source and compare its digest and conflicts
// before publishing. The webview cannot supply a source or destination path.
func (l *Library) Confirm(ctx context.Context, id string) error {
	return l.ConfirmMigration(ctx, id, false)
}

func (l *Library) ConfirmMigration(ctx context.Context, id string, enableBindings bool) error {
	return l.ConfirmMigrationWithHistory(ctx, id, enableBindings, false)
}

func (l *Library) ConfirmMigrationWithHistory(ctx context.Context, id string, enableBindings, includeHistory bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	selected := l.selection
	if selected == nil || selected.preview.ID != id {
		return errStale
	}
	l.selection = nil
	root, err := l.root()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	plan, err := l.prepareMigrationWithHistory(ctx, selected.source, stage, enableBindings, includeHistory)
	if err != nil {
		return err
	}
	plan.preview.ID = id
	if plan.digest != selected.digest || plan.preview != selected.preview {
		return errStale
	}
	return plan.publish(ctx)
}

func (m *migration) publish(ctx context.Context) (err error) {
	moved := 0
	var created []string
	defer func() {
		if err != nil {
			for _, prior := range slices.Backward(m.moves[:moved]) {
				err = errors.Join(err, os.Rename(prior.to, prior.from))
			}
			for _, dir := range slices.Backward(created) {
				err = errors.Join(err, os.Remove(dir))
			}
		}
	}()
	for _, item := range m.moves {
		if err = ctx.Err(); err != nil {
			return err
		}
		// A new card moves as a whole. Other records only need their
		// immediate library folder; never remove pre-existing directories.
		dir := filepath.Dir(item.to)
		if err = os.Mkdir(dir, 0700); err == nil {
			created = append(created, dir)
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
		if _, check := os.Lstat(item.to); !errors.Is(check, os.ErrNotExist) {
			return errStale
		}
		if err = os.Rename(item.from, item.to); err != nil {
			return err
		}
		moved++
	}
	if m.replacePackCatalog {
		return m.publishPackCatalog(ctx)
	}
	// Globals may replace an existing file. Commit them last so a failed
	// import never needs to reconstruct or overwrite the previous values.
	if len(m.globals) > 0 {
		return m.publishGlobals(ctx)
	}
	return nil
}

func (l *Library) prepare(ctx context.Context, source, stage string) (*migration, error) {
	return l.prepareMigration(ctx, source, stage, false)
}

func (l *Library) prepareMigration(ctx context.Context, source, stage string, enableBindings bool) (*migration, error) {
	return l.prepareMigrationWithHistory(ctx, source, stage, enableBindings, false)
}

func (l *Library) prepareMigrationWithHistory(ctx context.Context, source, stage string, enableBindings, includeHistory bool) (*migration, error) {
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	m := &migration{
		root: root, snapshot: stage, cards: map[string]stagedCard{}, books: map[string]string{},
		enableBindings: enableBindings, includeHistory: includeHistory, packIDs: map[string]string{}, migratedBindings: map[string]string{},
	}
	info, err := os.Lstat(source)
	if err != nil {
		return nil, err
	}
	switch {
	case info.IsDir():
		err = copyLegacy(ctx, source, stage)
	case info.Mode().IsRegular():
		m.preview.Version, err = unpackBackup(ctx, source, stage)
	default:
		err = errBackup
	}
	if err != nil {
		return nil, err
	}
	if m.digest, err = snapshotDigest(stage); err != nil {
		return nil, err
	}
	for _, dir := range []string{"characters", "lorebooks"} {
		items, err := os.ReadDir(filepath.Join(stage, dir))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if dir == "characters" {
				err = m.card(entry.Name())
			} else {
				err = m.book(entry.Name())
			}
			if err != nil {
				return nil, err
			}
		}
	}
	if err = m.readDatabase(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *migration) card(old string) error {
	dir := filepath.Join(m.snapshot, "characters", old)
	var meta struct {
		Version      int
		SourceFormat string
		ImportedAt   string
		Resources    []string
		HasPng       bool
		HasPortrait  bool
		Avatar       *struct{ File, SHA256 string }
	}
	raw, err := os.ReadFile(filepath.Join(dir, "library.json"))
	if err != nil || !utf8.Valid(raw) || json.Unmarshal(raw, &meta) != nil || meta.Version != 1 || meta.Resources == nil {
		return errBackup
	}
	if _, err := time.Parse(time.RFC3339Nano, meta.ImportedAt); err != nil {
		if _, err = time.Parse("2006-01-02T15:04:05", meta.ImportedAt); err != nil {
			return errBackup
		}
	}
	for _, name := range meta.Resources {
		if !safeName(name) {
			return errBackup
		}
		f, err := os.Stat(filepath.Join(dir, "resources", filepath.FromSlash(name)))
		if err != nil || !f.Mode().IsRegular() {
			return errBackup
		}
	}
	if meta.HasPng {
		if _, err := os.Stat(filepath.Join(dir, "source.png")); err != nil {
			return errBackup
		}
	}
	if meta.HasPortrait {
		if _, err := os.Stat(filepath.Join(dir, "portrait.png")); err != nil {
			return errBackup
		}
	}
	if meta.Avatar != nil {
		if !safeName(meta.Avatar.File) || meta.Avatar.File != "avatar-"+meta.Avatar.SHA256+".png" {
			return errBackup
		}
		avatar, err := os.ReadFile(filepath.Join(dir, meta.Avatar.File))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(avatar)) != meta.Avatar.SHA256 {
			return errBackup
		}
	}
	if !slices.Contains([]string{"json", "png", "charx"}, meta.SourceFormat) {
		return errBackup
	}
	original := filepath.Join(dir, "original."+meta.SourceFormat)
	raw, err = os.ReadFile(original)
	if err != nil || format(raw) != meta.SourceFormat {
		return errBackup
	}
	if _, err = decodeCard("", raw); err != nil {
		return errBackup
	}
	if err = os.Rename(original, filepath.Join(dir, "card")); err != nil {
		return err
	}
	current, err := os.ReadFile(filepath.Join(dir, "card.json"))
	if err != nil || format(current) != "json" {
		return errBackup
	}
	id := legacyID("card", old)
	card, err := decodeCard(id, current)
	if err != nil {
		return errBackup
	}
	dst := filepath.Join(m.root, id)
	_, err = os.Lstat(dst)
	exists := !errors.Is(err, os.ErrNotExist)
	if exists {
		fi, err := os.Lstat(dst)
		if err != nil || !fi.IsDir() {
			return errStale
		}
		m.preview.Skipped++
	} else {
		m.moves = append(m.moves, move{dir, dst})
		m.preview.Cards++
	}
	m.cards[old] = stagedCard{dir, dst, card.Name, exists}
	return nil
}

func (m *migration) book(file string) error {
	old, ok := strings.CutSuffix(file, ".json")
	if !ok || old == "" {
		return errBackup
	}
	path := filepath.Join(m.snapshot, "lorebooks", file)
	raw, err := os.ReadFile(path)
	if err != nil {
		return errBackup
	}
	if _, err = parseBook(raw); err != nil {
		return errBackup
	}
	id := legacyID("book", old)
	m.books[old] = id
	booksDir := filepath.Join(m.root, "lorebooks")
	if info, err := os.Lstat(booksDir); err == nil && !info.IsDir() || err != nil && !errors.Is(err, os.ErrNotExist) {
		return errStale
	}
	dst := filepath.Join(booksDir, id+".json")
	if _, err := os.Lstat(dst); err == nil {
		m.preview.Skipped++
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	m.moves = append(m.moves, move{path, dst})
	m.preview.Books++
	return nil
}
