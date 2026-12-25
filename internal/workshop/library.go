package workshop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (l *Library) download(ctx context.Context, dir, key, hash string) (*pack, error) {
	fresh := func() (release, error) {
		c, err := l.refresh(ctx, dir)
		if err != nil {
			return release{}, err
		}
		r, ok := c.entries[key]
		if !ok || r.SHA != hash {
			return release{}, changed
		}
		if r.Unavailable != "" {
			return release{}, errors.New(r.Unavailable)
		}
		return r, nil
	}
	r, err := fresh()
	if err != nil {
		return nil, err
	}
	b, err := l.verified(ctx, r.URL, hash, r.Size)
	if err != nil {
		return nil, err
	}
	p, err := unpack(b)
	if err != nil || p.originalID != r.ID || p.entry.key() != key || p.entry.Author != r.Author || p.entry.License != r.License || p.entry.Source != r.Source {
		return nil, badPack
	}
	now, err := fresh()
	if err != nil {
		return nil, err
	}
	if now.Version != r.Version || now.Size != r.Size || now.Author != r.Author || now.Source != r.Source || now.License != r.License {
		return nil, changed
	}
	p.entry = now.Entry
	p.entry.Preview = true
	return p, nil
}

func (l *Library) Run(ctx context.Context, dir string, cmd object) (object, error) {
	action, kind, id := str(cmd["action"]), str(cmd["kind"]), str(cmd["id"])
	if strings.HasPrefix(action, "author") {
		return l.authorAction(ctx, dir, action, cmd)
	}
	key, hash, importID := kind+"/"+id, str(cmd["sha256"]), str(cmd["importId"])
	var market *catalog
	var p *pack
	var err error
	if action == "list" {
		market, err = l.refresh(ctx, dir)
		if market == nil {
			return nil, err
		}
	}
	if (action == "detail" && cmd["local"] != true) || (action == "install" && importID == "") || action == "preview" && cmd["local"] != true {
		if kind != "theme" && kind != "pet" {
			return nil, missing
		}
		if action == "preview" {
			return l.preview(ctx, dir, key, hash)
		}
		p, err = l.download(ctx, dir, key, hash)
		if err != nil {
			return nil, err
		}
	}
	stale := err != nil
	l.mu.Lock()
	defer l.mu.Unlock()
	if err = l.init(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	s, err := load(dir)
	if err != nil {
		return nil, err
	}
	ok := object{"ok": true}
	switch action {
	case "list", "library":
		entries := []Entry{}
		out := object{"origin": l.site()}
		if action == "list" {
			for _, r := range market.entries {
				if r.Kind == "theme" || r.Kind == "pet" {
					entries = append(entries, l.annotate(s, r.Entry))
				}
			}
			out["stale"], out["generatedAt"] = stale, market.generated.Format(time.RFC3339Nano)
		} else {
			for k := range l.builtins {
				e, _ := l.entry(s, k)
				entries = append(entries, e)
			}
			for k := range s.Packs {
				e, _ := l.entry(s, k)
				entries = append(entries, e)
			}
		}
		slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.key(), b.key()) })
		out["entries"] = entries
		return out, nil
	case "appearance":
		out := object{}
		for _, k := range []string{"theme", "pet"} {
			if id := s.Active[k]; id != "" {
				entry, exists := l.entry(s, k+"/"+id)
				if !exists {
					return nil, missing
				}
				selected, err := l.local(dir, s, entry.key(), entry.SHA)
				if err != nil {
					return nil, err
				}
				out[k] = selected.detail(entry)
			}
		}
		return out, nil
	case "detail", "preview":
		if p != nil {
			return p.detail(l.annotate(s, p.entry)), nil
		}
		p, err = l.local(dir, s, key, hash)
		if err != nil {
			return nil, err
		}
		if action == "preview" {
			return p.cover()
		}
		e, _ := l.entry(s, key)
		return p.detail(e), nil
	case "discard":
		if l.importID == importID {
			l.pending = nil
			l.importID = ""
		}
		return ok, nil
	case "apply":
		if _, ok := cmd["id"].(string); !ok || kind != "theme" && kind != "pet" {
			return nil, missing
		}
		if id != "" {
			if _, err = l.local(dir, s, key, hash); err != nil {
				return nil, err
			}
		}
		s.Active[kind] = id
		return ok, s.save(dir)
	case "install", "uninstall":
		if importID != "" && action == "install" {
			if importID != l.importID || l.pending == nil {
				return nil, conflict
			}
			p = l.pending
			key = p.entry.key()
		}
		if l.builtins[key] != nil {
			return nil, builtin
		}
		old, exists := s.Packs[key]
		if action == "uninstall" {
			if !exists || old.Entry.SHA != hash {
				return nil, conflict
			}
			delete(s.Packs, key)
			if s.Active[kind] == id {
				delete(s.Active, kind)
			}
		} else {
			e := l.annotate(s, p.entry)
			if e.Unavailable != "" {
				return nil, errors.New(e.Unavailable)
			}
			if exists && old.Entry.SHA == p.entry.SHA && importID != "" {
				l.pending, l.importID = nil, ""
				return ok, nil
			}
			if exists && old.Entry.SHA != p.entry.SHA && (cmd["replace"] != true || str(cmd["installedHash"]) != old.Entry.SHA) {
				return nil, conflict
			}
			if !exists && str(cmd["installedHash"]) != "" {
				return nil, conflict
			}
			b, err := p.zip()
			if err != nil || os.MkdirAll(dir, 0700) != nil {
				return nil, storage
			}
			r := saved{Entry: p.entry, Blob: digest(b)}
			if importID == "" {
				r.Origin = l.site()
			}
			if err = atomicWrite(filepath.Join(dir, r.Blob+".zip"), b); err != nil {
				return nil, err
			}
			s.Packs[key] = r
		}
		if err = s.save(dir); err != nil {
			if blob := s.Packs[key].Blob; blob != "" && blob != old.Blob {
				os.Remove(filepath.Join(dir, blob+".zip"))
			}
			return nil, err
		}
		if exists && old.Blob != s.Packs[key].Blob {
			if err = os.Remove(filepath.Join(dir, old.Blob+".zip")); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, storage
			}
		}
		if action == "install" && importID != "" {
			l.pending = nil
			l.importID = ""
		}
		return ok, nil
	}
	return nil, missing
}
