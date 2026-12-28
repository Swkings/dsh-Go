package tavern

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func (m *migration) stageAuthorDrafts(ctx context.Context, db *sql.DB) error {
	if m.preview.Version < 10 {
		return nil
	}
	var kind string
	err := db.QueryRowContext(ctx, "SELECT type FROM pragma_table_list WHERE schema='main' AND name='authoring_drafts'").Scan(&kind)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil || kind != "table" {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	rows, err := db.QueryContext(ctx, "SELECT id,revision,data_json,updated_at FROM authoring_drafts ORDER BY id")
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	var media []*legacyMediaCheck
	for rows.Next() {
		var id, text string
		var revision int
		var updatedAt int64
		if rows.Scan(&id, &revision, &text, &updatedAt) != nil || id == "" || revision < 1 {
			m.preview.SkippedDrafts++
			continue
		}
		projections, shared := legacyAuthorCandidates(text)
		source := sha256.Sum256(encoded([]string{id, text}))
		var books []byte
		var bookSet string
		if len(shared) > 0 {
			books = encoded(shared)
			bookSet = authorBookSetID(source, books)
		}
		history := m.projectAuthorHistory(text, projections)
		var historyID string
		if len(history) > 0 {
			historyID = authorHistoryID(source, history)
		}
		// Multiple primary choices still represent one saved revision.
		added := false
		for i, p := range projections {
			if err := ctx.Err(); err != nil {
				return err
			}
			p.file.Revision, p.file.UpdatedAt = revision, updatedAt
			p.file.Source, p.file.BookSet = source, bookSet
			ok, err := m.stageAuthorProjection(p, historyID, i+1)
			if err != nil {
				return err
			}
			added = added || ok
			if ok && p.media != nil {
				media = append(media, p.media)
			}
		}
		if !added {
			m.preview.SkippedDrafts++
			continue
		}
		if bookSet != "" {
			if err := m.stageAuthorPart(bookSet, ".bookset", books); err != nil {
				return err
			}
		}
		if historyID != "" {
			m.preview.SelectableDrafts++
			if m.includeHistory {
				if err := m.stageAuthorPart(historyID, ".history", history); err != nil {
					return err
				}
			}
		}
		m.preview.Drafts++
		if projections[0].owner == "" {
			m.preview.BookDrafts++
		}
	}
	if rows.Err() != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	return m.stageAuthorMedia(ctx, db, media)
}

func (m *migration) stageAuthorProjection(p authorProjection, history string, primary int) (bool, error) {
	old, raw := p.owner, encoded(p.file)
	if old == "" {
		dir, err := authorBookDir(m.root)
		if err != nil {
			return false, err
		}
		return m.stageAuthorFile(dir, authorDraftID("", raw)+".draft", raw)
	}
	card, found := m.cards[old]
	if !found {
		return false, nil
	}
	cardID := legacyID("card", old)
	name := authorDraftID(cardID, raw) + ".draft"
	if history != "" {
		// Opting in changes the file contents, not the identity of the
		// captured revision. Re-import must not duplicate or upgrade it.
		p.file.History, p.file.Primary = history, primary
		full := encoded(p.file)
		other := authorDraftID(cardID, full) + ".draft"
		if m.includeHistory {
			name, other, raw = other, name, full
		}
		if card.existing {
			if _, err := os.Lstat(filepath.Join(card.destination, other)); err == nil {
				return false, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, errPackStorage
			}
		}
	}
	if p.media != nil {
		p.media.draftID = strings.TrimSuffix(name, ".draft")
	}
	if card.existing {
		return m.stageAuthorFile(card.destination, name, raw)
	}
	if save(filepath.Join(card.path, name), raw) != nil {
		return false, errPackStorage
	}
	return true, nil
}

func (m *migration) stageAuthorFile(dir, name string, raw []byte) (bool, error) {
	src, dst := filepath.Join(m.snapshot, name), filepath.Join(dir, name)
	if _, err := os.Lstat(dst); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) || save(src, raw) != nil {
		return false, errPackStorage
	}
	m.moves = append(m.moves, move{src, dst})
	return true, nil
}

func authorObject(text string) storyObject {
	raw := []byte(strings.TrimPrefix(text, "\uFEFF"))
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil
	}
	obj, _ := storyJSON(raw).(storyObject)
	return obj
}

type authorProjection struct {
	owner string
	file  authorDraftFile
	media *legacyMediaCheck
}

// Replay the whole revision once. Each character sees only its own primary
// declaration and the draft's selectable books, never a sibling's card.
func legacyAuthorCandidates(text string) ([]authorProjection, []authorSharedBook) {
	var doc fields
	var sources []json.RawMessage
	var changes []fields
	raw := []byte(strings.TrimPrefix(text, "\uFEFF"))
	if !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil || !storyVersionOne(storyJSON(doc["version"])) ||
		json.Unmarshal(doc["sources"], &sources) != nil || json.Unmarshal(doc["changes"], &changes) != nil || changes == nil {
		return nil, nil
	}
	candidates := fields{}
	type savedResource struct {
		key, id string
		source  storyObject
	}
	var cards, books []savedResource
	for _, raw := range sources {
		s, _ := storyJSON(raw).(storyObject)
		target, _ := s["target"].(storyObject)
		id, _ := target["id"].(string)
		kind, _ := target["kind"].(string)
		key := kind + ":" + id
		if id == "" || candidates[key] != nil || !validAuthorSource(s, kind, id, len(sources) == 1) {
			return nil, nil
		}
		var source fields
		json.Unmarshal(raw, &source)
		candidates[key] = source["base"]
		if kind == "character" {
			cards = append(cards, savedResource{key, id, s})
		} else {
			books = append(books, savedResource{key, id, s})
		}
	}
	dependent := map[string]bool{}
	if len(sources) == 0 || !applyAuthorChanges(candidates, changes, dependent) || len(cards) == 0 && len(dependent) > 0 {
		return nil, nil
	}
	base := authorDraftFile{Changes: len(changes), Data: encoded(storyObject{}), Multiple: len(cards) > 1}
	var shared []authorSharedBook
	for _, saved := range books {
		book := authorBookCandidate(saved.source, candidates[saved.key], len(cards) == 0)
		if book == nil {
			return nil, nil
		}
		if base.Multiple {
			item := authorSharedBook{Raw: book}
			if !dependent[saved.key] {
				if local := authorBookCandidate(saved.source, candidates[saved.key], true); local != nil {
					item.Raw, item.Save = local, true
				}
			}
			shared = append(shared, item)
		} else {
			base.Books = append(base.Books, book)
		}
	}
	if len(cards) == 0 {
		return []authorProjection{{file: base}}, nil
	}
	var out []authorProjection
	for _, card := range cards {
		draft := base
		raw := candidates[card.key]
		candidate, _ := storyJSON(raw).(storyObject)
		data, _ := candidate["data"].(storyObject)
		ext, _ := data["extensions"].(storyObject)
		if data == nil || data["extensions"] != nil && ext == nil {
			continue
		}
		if base.Multiple && !dependent[card.key] {
			if stateEqual(candidate, card.source["base"]) {
				raw = []byte(card.source["rawText"].(string))
			}
			if validAuthorCard(raw) {
				draft.Candidate = raw
			}
		}
		if own, present := ext["dshgo"]; present {
			draft.Data = encoded(storyObject{"extensions": storyObject{"dshgo": own}})
		} else if len(books) == 0 && len(draft.Candidate) == 0 {
			continue
		}
		out = append(out, authorProjection{owner: card.id, file: draft, media: checkLegacyMedia(card.id, card.source)})
	}
	return out, shared
}

func validAuthorSource(s storyObject, kind, id string, single bool) bool {
	seed := s["origin"] == "seed"
	if seed {
		if !single || kind != "lorebook" || s["present"] != false || s["authorityRevision"] != nil {
			return false
		}
	} else if s["present"] != true || s["origin"] != nil && s["origin"] != "existing" {
		return false
	}
	if token := s["authorityRevision"]; token != nil {
		auth, _ := token.(storyObject)
		domain, _ := auth["domainId"].(string)
		if revision, ok := storyInt(auth["revision"]); !ok || revision < 1 || domain == "" {
			return false
		}
	}
	format, _ := s["sourceFormat"].(string)
	raw, _ := s["rawText"].(string)
	base, _ := s["base"].(storyObject)
	media, ok := stateNames(s["mediaRefs"])
	if !ok || base == nil || !storyFinite(base) || !stateEqual(base, authorObject(raw)) {
		return false
	}
	switch kind {
	case "lorebook":
		if seed {
			// A seed may be incomplete until the draft edits are applied.
			_, entries := base["entries"]
			wrapped := !entries && base["format"] == "dshgo-lorebook"
			return len(media) == 0 && authorBookName.MatchString(id) &&
				(wrapped && format == "dshgo-lorebook" || !wrapped && format == "st-json")
		}
		return len(media) == 0 && authorBookName.MatchString(id) && validAuthorBook(base, format)
	case "character":
		identity, _ := s["identityText"].(string)
		meta := authorObject(identity)
		_, version := base["spec_version"].(string)
		_, data := base["data"].(storyObject)
		return storyVersionOne(meta["version"]) && slices.Contains([]string{"json", "png", "charx"}, format) &&
			meta["sourceFormat"] == format && stateEqual(meta["resources"], s["mediaRefs"]) &&
			base["spec"] == "chara_card_v3" && version && data
	}
	return false
}

// Pack exports can follow dependencies across resources. Save As selects
// only one physical source, so all its dependencies must belong to it.
func applyAuthorChanges(candidates fields, changes []fields, dependent map[string]bool) bool {
	type change struct {
		resource   string
		path, deps []string
	}
	prior := map[string]change{}
	for _, row := range changes {
		id, _ := storyJSON(row["id"]).(string)
		resource, _ := storyJSON(row["physicalResourceId"]).(string)
		path, issue := stateTokens(storyJSON(row["path"]))
		deps, ok := stateNames(storyJSON(row["dependsOn"]))
		if !ok || id == "" || prior[id].path != nil || candidates[resource] == nil || issue != nil {
			return false
		}
		closure := map[string]bool{}
		for stack := slices.Clone(deps); len(stack) > 0; {
			key := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if closure[key] {
				continue
			}
			earlier, ok := prior[key]
			if !ok {
				return false
			}
			if earlier.resource != resource {
				dependent[resource] = true
			}
			closure[key] = true
			stack = append(stack, earlier.deps...)
		}
		for key, earlier := range prior {
			if earlier.resource == resource && !closure[key] && (statePrefix(earlier.path, path) || statePrefix(path, earlier.path)) {
				return false
			}
		}
		prior[id] = change{resource, path, deps}
		value := row["value"]
		switch storyJSON(row["operation"]) {
		case "set":
			if value == nil {
				value = json.RawMessage("null")
			}
			if !storyFinite(storyJSON(value)) {
				return false
			}
		case "remove":
			if len(path) == 0 || storyJSON(value) != nil {
				return false
			}
			value = nil
		default:
			return false
		}
		next := authorJSONChange(candidates[resource], path, value)
		if len(next) == 0 || next[0] != '{' {
			return false
		}
		candidates[resource] = next
	}
	return true
}
