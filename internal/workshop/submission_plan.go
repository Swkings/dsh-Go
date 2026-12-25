package workshop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

var pendingSubmission = errors.New("workshop_pending_submission")

type submissionPlan struct {
	Request   string   `json:"requestId"`
	AccountID string   `json:"accountId"`
	Meta      metadata `json:"metadata"`
	Files     []string `json:"files"`
	archive   []byte
}

// Worker v1 derives the submission ID from the user and request, so an
// interrupted creation can be checked by GET before repeating any write.
func (p *submissionPlan) id(u author) string {
	return digest([]byte(githubOrigin + "\n" + u.id() + "\n" + p.Request))[:32]
}

func (p *submissionPlan) public(u author) object {
	return object{"submissionId": p.id(u), "metadata": p.Meta, "files": p.Files}
}

func planFile(dir string, u author) string {
	return filepath.Join(dir, "submission-"+u.id())
}

func readPlan(dir string, u author) (*submissionPlan, error) {
	raw, err := readFile(planFile(dir, u)+".json", 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var p submissionPlan
	if err != nil || json.Unmarshal(raw, &p) != nil || p.AccountID != u.id() || !submissionID.MatchString(p.Request) || !p.Meta.valid() || !hashPattern.MatchString(p.Meta.SHA) || !p.Meta.Rights {
		return nil, storage
	}
	return &p, nil
}

func discardPlan(dir string, u author, id string) (object, error) {
	p, err := readPlan(dir, u)
	if err != nil {
		return nil, err
	}
	if p == nil || p.id(u) != id {
		return nil, missing
	}
	for _, suffix := range []string{".zip", ".json"} {
		if err := os.Remove(planFile(dir, u) + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, storage
		}
	}
	return object{"ok": true}, nil
}
func finishPlan(dir string, u author, s submission) object {
	out := object{"submission": s}
	if s.Status == "draft" {
		return out
	}
	p, err := readPlan(dir, u)
	if p != nil && p.id(u) == s.ID && p.Meta.SHA == s.Meta.SHA {
		_, err = discardPlan(dir, u, s.ID)
	}
	if err != nil {
		out["cleanupFailed"] = true
	}
	return out
}
func (p *submissionPlan) save(dir string, u author) error {
	path := planFile(dir, u)
	raw, err := json.Marshal(p)
	if err != nil || atomicWrite(path+".zip", p.archive) != nil {
		return storage
	}
	if err := atomicWrite(path+".json", raw); err != nil {
		os.Remove(path + ".zip")
		return err
	}
	return nil
}

func (m metadata) allowed(caps capabilities) error {
	if !caps.Features.Uploads {
		return errors.New("workshop_upload_disabled")
	}
	if !m.valid() || m.Kind == "companion" || !slices.Contains(caps.Kinds, m.Kind) || !slices.Contains(caps.Licenses, m.License) || m.Category != "" && !slices.Contains(caps.Categories[m.Kind], m.Category) {
		return badMetadata
	}
	if m.Size > min(caps.Limits.ArchiveBytes, marketLimit) {
		return errors.New("workshop_body_too_large")
	}
	if m.Preview != "" && (m.Preview != map[string]string{"pet": "pet-idle", "theme": "theme-preview"}[m.Kind] || !slices.Contains(caps.Preview.Sources, m.Preview)) {
		return errors.New("workshop_preview_unsupported")
	}
	return nil
}

func (l *Library) publicationSource(dir string, cmd object) (*pack, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, err := load(dir)
	if err != nil {
		return nil, err
	}
	key := str(cmd["kind"]) + "/" + str(cmd["id"])
	source, ok := s.Packs[key]
	if !ok || source.Origin != "" || source.Entry.Builtin {
		return nil, missing
	}
	return l.local(dir, s, key, str(cmd["sha256"]))
}

func (l *Library) prepare(dir string, u author, caps capabilities, cmd object) (object, error) {
	if active, err := readPlan(dir, u); err != nil {
		return nil, err
	} else if active != nil {
		return nil, pendingSubmission
	}
	p, err := l.publicationSource(dir, cmd)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(cmd["metadata"])
	var m metadata
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return nil, badMetadata
	}
	m.Kind, m.Rights, m.SHA, m.Size = p.entry.Kind, false, "", 0
	if err := m.allowed(caps); err != nil {
		return nil, err
	}
	p.manifest["id"], p.manifest["author"], p.manifest["license"], p.manifest["source"] = m.ID, m.Author, m.License, m.Source
	p.manifest["name"] = m.Title.Zh
	base := "pack.json"
	if m.Kind == "theme" {
		base = "theme.json"
		p.manifest["title"] = m.Title
		delete(p.manifest, "tags")
		delete(p.manifest, "description")
		if m.Description != "" {
			p.manifest["description"] = m.Description
		}
		if len(m.Tags) > 0 {
			p.manifest["tags"] = m.Tags
		}
	}
	var preview string
	if m.Preview != "" {
		preview, err = p.publicPreview(caps.Preview.PetIdleDownscale)
		if err != nil {
			return nil, err
		}
	}
	data, err := p.zip()
	if err != nil {
		return nil, err
	}
	if len(data) > min(caps.Limits.ArchiveBytes, marketLimit) {
		return nil, errors.New("workshop_body_too_large")
	}
	m.Size, m.SHA = len(data), digest(data)
	files := []string{base}
	for name := range p.assets {
		files = append(files, name)
	}
	slices.Sort(files)
	var nonce [16]byte
	rand.Read(nonce[:])
	plan := &submissionPlan{hex.EncodeToString(nonce[:]), u.id(), m, files, data}
	l.author.preview = plan
	out := plan.public(u)
	out["preview"] = preview
	return out, nil
}

func (l *Library) submit(ctx context.Context, dir string, u author, caps capabilities, cmd object) (object, error) {
	if cmd["rightsConfirmed"] != true {
		return nil, errors.New("workshop_rights_required")
	}
	id := str(cmd["submissionId"])
	p, err := readPlan(dir, u)
	if err != nil {
		return nil, err
	}
	var s submission
	if cmd["action"] == "authorSubmit" {
		if p != nil {
			return nil, pendingSubmission
		}
		p = l.author.preview
		if p == nil || p.AccountID != u.id() || p.id(u) != id {
			return nil, conflict
		}
		if err := p.Meta.allowed(caps); err != nil {
			return nil, err
		}
		p.Meta.Rights = true
		if err := p.save(dir, u); err != nil {
			return nil, err
		}
		l.author.preview = nil
	} else {
		if p == nil || p.id(u) != id {
			return nil, missing
		}
		s, err = l.record(ctx, u, "GET", "/"+id, id, nil)
		if err != nil && err != missing {
			return nil, err
		}
		if err == nil && s.Status != "draft" {
			if !matches(p.Meta, s.Meta) {
				return nil, badResponse
			}
			return finishPlan(dir, u, s), nil
		}
		if err := p.Meta.allowed(caps); err != nil {
			return nil, err
		}
		p.archive, err = readFile(planFile(dir, u)+".zip", marketLimit)
		if err != nil || len(p.archive) != p.Meta.Size || digest(p.archive) != p.Meta.SHA {
			return nil, errors.New("workshop_submission_changed")
		}
	}
	if s.ID == "" {
		body := struct {
			RequestID string `json:"requestId"`
			metadata
		}{p.Request, p.Meta}
		s, err = l.record(ctx, u, "POST", "", id, body)
		if err != nil {
			return nil, err
		}
	}
	if !matches(p.Meta, s.Meta) {
		return nil, resultUnknown
	}
	if s.Status == "draft" {
		s, err = l.record(ctx, u, "PUT", "/"+id+"/archive", id, p.archive)
		if err != nil {
			return nil, err
		}
		if s.Status == "draft" || !matches(p.Meta, s.Meta) {
			return nil, resultUnknown
		}
	}
	return finishPlan(dir, u, s), nil
}

func matches(a, b metadata) bool {
	return a.Kind == b.Kind && a.ID == b.ID && a.Version == b.Version && a.SHA == b.SHA && a.Size == b.Size && a.Preview == b.Preview
}
