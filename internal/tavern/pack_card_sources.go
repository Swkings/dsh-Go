package tavern

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// Only declarations and user-selected entries are portable. Refuse an
// embedded authority snapshot or undeclared media rather than silently
// dropping fields from the author's card.
func cardExportIssue(value any) error {
	switch v := value.(type) {
	case storyObject:
		for key, child := range v {
			switch strings.ToLower(key) {
			case "authorityrevision", "grants", "scriptgrants", "permissions", "secretslots", "dshgopackruntime", "dshgosecretruntime",
				"packstategrant", "packpromptgrant", "packpromptproof", "packevents", "packstates", "packstories", "legacystories",
				"dshgostateruntime", "dshgodirectoreventruntime", "dshgostoryruntime", "dshgopackdefinitionconfigid":
				return errPackCardUnsupported
			}
			if strings.HasPrefix(key, "dshgo_export_sources") || privacy.Sensitive(key+":") {
				return errPackCardUnsupported
			}
			if err := cardExportIssue(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := cardExportIssue(child); err != nil {
				return err
			}
		}
	case string:
		if historyMedia.MatchString(v) {
			return errPackCardMedia
		}
		if privacy.Sensitive(v) {
			return errPackCardUnsupported
		}
	}
	return nil
}

func exportPrimary(dir string) ([]byte, error) {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errPackStorage
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errPackStorage
	}
	defer root.Close()
	raw, err := mediaFile(root, "card.json")
	if errors.Is(err, os.ErrNotExist) {
		raw, err = mediaFile(root, "card")
		if err == nil {
			return cardJSON(raw)
		}
	}
	return bytes.TrimPrefix(raw, []byte("\uFEFF")), err
}

func (l *Library) planPackCard(cardID, chatID string) (*cardExportPlan, error) {
	dir, err := l.directory(cardID)
	if err != nil {
		return nil, errPackScope
	}
	if chatID != "" {
		path, err := l.path(cardID, chatID)
		if err != nil {
			return nil, errPackScope
		}
		t, err := readTree(path)
		if err != nil {
			return nil, errPackScope
		}
		if t[0].Group != nil {
			return nil, errPackCardUnsupported
		}
	}
	raw, err := exportPrimary(dir)
	if err != nil {
		return nil, errPackStorage
	}
	card := authorObject(string(raw))
	data, _ := card["data"].(storyObject)
	ext, _ := data["extensions"].(storyObject)
	own, _ := ext["dshgo"].(storyObject)
	_, hasExt := data["extensions"]
	if !validAuthorCard(raw) || hasExt && ext == nil || newPackDeclaration(ext, true).problem != "" {
		return nil, errPackCardUnsupported
	}
	if ext == nil {
		ext = storyObject{}
	}
	if own == nil {
		own = storyObject{}
	}
	if director, ok := own["director"]; ok {
		d, _ := director.(storyObject)
		if _, present := d["secretSlots"]; present || d == nil {
			return nil, errPackCardUnsupported
		}
	}
	p := &cardExportPlan{card: card, data: data, ext: ext, own: own, reserved: map[string]bool{}}
	if book, ok := data["character_book"].(storyObject); ok {
		if _, st := book["entries"].(storyObject); st {
			fields, ok := v3CardData(raw)
			if !ok {
				return nil, errPackCardUnsupported
			}
			p.bookRows = worldFields(fields["character_book"]).values["entries"]
		}
	}
	p.reserveIDs()
	store, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return nil, errPackCardEmpty
	}
	if err != nil {
		return nil, err
	}
	defer store.db.Close()
	tx, err := store.db.Begin()
	if err != nil {
		return nil, errPackStorage
	}
	defer tx.Rollback()
	var scopes []PackSnapshot
	for _, key := range packScopes(cardID, chatID, nil) {
		s, err := readPackScope(tx, key)
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, s)
	}
	facts := []any{cardID, chatID, sha256.Sum256(raw), scopes}
	composed, err := composePacks(tx, cardID, cardID, own, scopes, nil)
	if err != nil {
		return nil, err
	}
	if composed.protected || !composed.state.eligible {
		return nil, errPackCardUnsupported
	}
	active := map[string]composedPack{}
	for _, row := range composed.rows {
		active[row.bindingID] = row
	}
	winners := map[string]string{}
	var declarations []packDefinitionSource
	var castRef PackRef
	versions := map[PackRef]map[string][]byte{}
	for _, s := range scopes {
		for _, b := range s.Bindings {
			if b.Removed || !b.Enabled {
				continue
			}
			row, ok := active[b.BindingID]
			if !ok || !row.eligible || slices.ContainsFunc(row.issues, func(code string) bool { return code != "not_composed" }) {
				return nil, errPackCardUnsupported
			}
			v, err := compositionVersion(tx, b.PackRef)
			if err != nil {
				return nil, err
			}
			files, ok := versions[b.PackRef]
			if !ok {
				files, err = cardExportArchive(tx, v)
				if err != nil {
					return nil, err
				}
				versions[b.PackRef] = files
			}
			facts = append(facts, v.Digest, v.Availability, sha256.Sum256(encoded(v.Inspection)))
			if len(row.cast) > 0 {
				facts = append(facts, row.cast)
			}
			declarations = append(declarations, packDefinitionSource{row.bindingID, v.Manifest})
			if err := p.applyPack(winners, row, v, files); err != nil {
				return nil, err
			}
			if winners["cast"] == row.bindingID {
				castRef = b.PackRef
			}
		}
	}
	if err := p.projectCast(active[winners["cast"]], castRef, active); err != nil {
		return nil, err
	}
	distinct := map[string]bool{}
	for _, id := range winners {
		distinct[id] = true
	}
	if err := p.projectRules(composed.state, declarations, active, distinct); err != nil {
		return nil, err
	}
	p.options.Definitions = len(distinct)
	if len(distinct) > 0 {
		data["extensions"] = ext
		ext["dshgo"] = own
	}
	if err := p.resolveImages(dir, winners, active); err != nil {
		return nil, err
	}
	if err := cardExportIssue(p.card); err != nil {
		return nil, err
	}
	p.options.Offers = []PackCardOffer{}
	for _, r := range p.resources {
		p.options.Offers = append(p.options.Offers, r.PackCardOffer)
	}
	seen := map[string]bool{}
	for _, slot := range p.hostImages {
		if !seen[slot.path] {
			facts = append(facts, sha256.Sum256(slot.data))
			seen[slot.path] = true
		}
	}
	p.options.SourceID = fmt.Sprintf("%x", sha256.Sum256(encoded(facts)))
	return p, nil
}

func cardExportArchive(tx *sql.Tx, v PackVersion) (map[string][]byte, error) {
	var raw []byte
	if tx.QueryRow(`SELECT original_zip FROM gameplay_pack_versions WHERE installed_pack_id=? AND pack_version=?`,
		v.Ref.InstalledPackID, v.Ref.PackVersion).Scan(&raw) != nil {
		return nil, errPackStorage
	}
	archive, err := decodePack(raw)
	if err != nil || archive.digest != v.Digest || archive.manifestRaw != v.ManifestRaw {
		return nil, errPackStorage
	}
	return archive.files, nil
}

// Registry and state fields keep their source indices until projectRules.
// Pack tools never replace the primary card's policy.
func (p *cardExportPlan) applyPack(winners map[string]string, row composedPack, v PackVersion, files map[string][]byte) error {
	decl, _ := v.Manifest["dshgo"].(storyObject)
	for key, value := range decl {
		switch key {
		case "v", "tools", "state":
		case "story", "theme", "cast":
			p.own[key] = value
			winners[key] = row.bindingID
		case "director":
			fields, ok := value.(storyObject)
			if !ok {
				return errPackCardUnsupported
			}
			for field, item := range fields {
				if field == "eventRules" {
					continue
				}
				if field != "every" {
					return errPackCardUnsupported
				}
				d, _ := p.own["director"].(storyObject)
				if d == nil {
					d = storyObject{}
					p.own["director"] = d
				}
				d[field] = item
				winners["director.every"] = row.bindingID
			}
		default:
			return errPackCardUnsupported
		}
	}
	for _, ref := range row.references {
		// packReferencePosition checked the exact member and asset indices.
		image := ref.kind == "asset" && (ref.pointer == "/theme/background" || strings.HasPrefix(ref.pointer, "/cast/"))
		if !ref.resolved || ref.kind != "event" && !image {
			return errPackCardUnsupported
		}
	}
	for _, r := range packRows(v.Manifest["resources"]) {
		kind, _ := r["kind"].(string)
		if kind != "lorebook" && kind != "regex" && kind != "asset" {
			continue
		}
		item, err := exportResource(row, r, files[r["path"].(string)], v.Inspection)
		if err != nil {
			return err
		}
		p.resources = append(p.resources, item)
	}
	return nil
}
