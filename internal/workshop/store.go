package workshop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/mod/semver"
)

// Only the cleaned ZIP is persisted. A receipt keeps the original digest,
// independent of the archive produced by the local normalizer.
type saved struct {
	Entry  Entry
	Blob   string
	Origin string
}
type state struct {
	Packs  map[string]saved
	Active map[string]string
}

func readFile(path string, limit int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, storage
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, storage
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, storage
	}
	return b, nil
}

func atomicWrite(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".workshop-*")
	if err != nil {
		return storage
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return storage
	}
	return nil
}

func load(dir string) (state, error) {
	s := state{Packs: map[string]saved{}, Active: map[string]string{}}
	b, err := readFile(filepath.Join(dir, "library.json"), 8<<20)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil || json.Unmarshal(b, &s) != nil || s.Packs == nil || s.Active == nil {
		return s, storage
	}
	for k, p := range s.Packs {
		if !hashPattern.MatchString(p.Blob) || p.Entry.key() != k || !hashPattern.MatchString(p.Entry.SHA) {
			return s, storage
		}
	}
	return s, nil
}

func (s state) save(dir string) error {
	if os.MkdirAll(dir, 0700) != nil {
		return storage
	}
	b, err := json.Marshal(s)
	if err != nil || len(b) > 8<<20 {
		return storage
	}
	return atomicWrite(filepath.Join(dir, "library.json"), b)
}

func (l *Library) entry(s state, key string) (Entry, bool) {
	p, ok := s.Packs[key]
	e := p.Entry
	if b := l.builtins[key]; b != nil {
		e = b.entry
		ok = true
	}
	e.Active = s.Active[e.Kind] == e.ID
	e.Installed = ok
	e.Publishable = ok && !e.Builtin && p.Origin == ""
	if ok {
		e.InstalledHash = e.SHA
		e.InstalledVersion = e.Version
	}
	return e, ok
}

func (l *Library) annotate(s state, e Entry) Entry {
	if old, ok := l.entry(s, e.key()); ok {
		e.Installed, e.InstalledVersion, e.InstalledHash = true, old.Version, old.SHA
		e.Active = old.Active && old.SHA == e.SHA
		if old.Builtin {
			e.Unavailable = builtin.Error()
		}
		if old.Version != "" && s.Packs[e.key()].Origin == l.site() && e.Version != "" {
			switch semver.Compare("v"+e.Version, "v"+old.Version) {
			case -1:
				e.Unavailable = "workshop_downgrade"
			case 0:
				if old.SHA != e.SHA {
					e.Unavailable = "workshop_version_rewritten"
				}
			}
		}
	}
	return e
}

func (l *Library) local(dir string, s state, key, hash string) (*pack, error) {
	entry, ok := l.entry(s, key)
	if !ok {
		return nil, missing
	}
	if entry.SHA != hash {
		return nil, conflict
	}
	if p := l.builtins[key]; p != nil {
		return p, nil
	}
	blob := s.Packs[key].Blob
	b, err := readFile(filepath.Join(dir, blob+".zip"), MaxArchive)
	if err != nil || digest(b) != blob {
		return nil, storage
	}
	p, err := unpack(b)
	if err != nil || p.entry.key() != key {
		return nil, badPack
	}
	p.entry = entry
	return p, nil
}

// Import holds a single validated snapshot in memory until the user accepts
// it. Selection cannot be redirected by replacing the source file later.
func (l *Library) Import(ctx context.Context, dir, path string) (object, error) {
	b, err := readFile(path, MaxArchive)
	if err != nil {
		return nil, badPack
	}
	p, err := unpack(b)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err = l.init(); err != nil {
		return nil, err
	}
	s, err := load(dir)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	l.pending, l.importID = p, rand.Text()
	result := p.detail(l.annotate(s, p.entry))
	result["importId"] = l.importID
	return result, nil
}

func (l *Library) Export(ctx context.Context, dir string, cmd object, target string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.init(); err != nil {
		return err
	}
	s, err := load(dir)
	if err != nil {
		return err
	}
	key := str(cmd["kind"]) + "/" + str(cmd["id"])
	if l.builtins[key] != nil {
		return builtin
	}
	p, err := l.local(dir, s, key, str(cmd["sha256"]))
	if err != nil {
		return err
	}
	b, err := p.zip()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Exports never replace an existing destination or follow a symlink.
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("workshop_export_exists")
	}
	if err != nil {
		return storage
	}
	_, err = f.Write(b)
	if f.Close() != nil || err != nil {
		os.Remove(target)
		return storage
	}
	return nil
}
