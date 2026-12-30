package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
)

func (m *migration) loadLegacyPackState(ctx context.Context, db *sql.DB, t tree, id string, chat oldChat) error {
	c, ok, err := readLegacyIdentity(ctx, db, id, chat, false)
	if !ok {
		return err
	}
	data, _, err := (&Library{}).cardDefinitions(m.cards[chat.character].path)
	if err != nil {
		return nil
	}
	extensions, _ := storyJSON(data["extensions"]).(storyObject)
	sources := legacyConfigRows(c.identity["sources"])
	if len(sources) < 2 || !c.matchesStateHost(chat.character, sources[0], extensions) {
		return nil
	}
	s := packStateSnapshot{Sources: c.sum}
	host, _ := extensions["dshgo"].(storyObject)
	if state, present := host["state"]; present {
		s.Host = encoded(state)
	}
	refs := map[string]storyObject{"": {"kind": "card", "characterId": chat.character}}
	ok, err = m.legacyStateSources(ctx, db, chat, c.identity, sources[1:], refs, &s)
	if !ok {
		return err
	}
	chapter := s.readLegacyStory(sources)
	if !s.declaresState() && (s.Host == nil || chapter.bindingID == "") {
		return nil
	}
	s.LegacyCheck = s.configID()
	cfg := s.compile(id)
	if cfg.id == "" || !c.matchesStateComposition(host, refs, cfg, chapter) {
		return nil
	}
	if t[0].PackStates == nil {
		t[0].PackStates = map[string]packStateSnapshot{}
	}
	t[0].PackStates[id] = s
	return nil
}

func (s *packStateSnapshot) readLegacyStory(sources []storyObject) packStateField {
	// Dart replaces the entire story at each declaration. Check the last
	// source and each displaced owner in reverse declaration order.
	chapter := packStateField{path: "/story", sourcePath: "/story"}
	for i, source := range slices.Backward(sources) {
		own, _ := source["raw"].(storyObject)
		if raw, declared := own["story"]; declared {
			id := ""
			if i != 0 {
				if source["enabled"] == false {
					continue
				}
				id = source["bindingId"].(string)
			}
			if s.Story == nil {
				s.Story, chapter.bindingID = encoded(raw), id
			} else {
				chapter.shadowed = append(chapter.shadowed, id)
			}
		}
	}
	return chapter
}

// Compare the whole ordered scope set, not just the rows named by a snapshot.
// A historical ID is insufficient when a binding was skipped or has changed.
func (m *migration) legacyStateSources(ctx context.Context, db *sql.DB, chat oldChat, x storyObject, sources []storyObject, refs map[string]storyObject, s *packStateSnapshot) (bool, error) {
	ledger, _ := x["bindings"].(storyObject)
	scopes := legacyConfigRows(ledger["scopes"])
	if len(scopes) != 3 {
		return false, nil
	}
	casts := "'{}'"
	var hasCasts bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('gameplay_bindings') WHERE name='cast_imports_json')`).Scan(&hasCasts); err != nil {
		return false, cmp.Or(ctx.Err(), errDatabase)
	}
	if hasCasts {
		casts = "b.cast_imports_json"
	}
	rows, err := db.QueryContext(ctx, `SELECT b.scope, b.binding_id, b.installed_pack_id, b.pack_version, b.revision, b.once_epoch,
		b.enabled, NOT b.removed AND NOT v.removed AND NOT EXISTS (SELECT 1 FROM gameplay_source_ids WHERE binding_id=b.binding_id),
		b.aliases_json, v.manifest_raw, v.digest, v.inspection_json, `+casts+`
		FROM gameplay_bindings b JOIN gameplay_pack_versions v USING(installed_pack_id,pack_version)
		WHERE (b.scope='global' AND b.target='') OR (b.scope='character' AND b.target=?) OR (b.scope='chat' AND b.target=?)
		ORDER BY CASE b.scope WHEN 'global' THEN 0 WHEN 'character' THEN 1 ELSE 2 END, b.sort_order, b.rowid`, chat.character, chat.id)
	if err != nil {
		return false, cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	rowError := func() error {
		if rows.Err() != nil {
			return cmp.Or(ctx.Err(), errDatabase)
		}
		return nil
	}
	var versions []string
	for i, want := range []PackScope{{"global", ""}, {"character", chat.character}, {"chat", chat.id}} {
		scope := scopes[i]
		target, _ := scope["targetId"].(string)
		bindings := legacyConfigRows(scope["bindings"])
		if bindings == nil || scope["scope"] != want.Kind || target != want.TargetID || i == 0 && scope["targetId"] != nil {
			return false, nil
		}
		for _, binding := range bindings {
			if len(sources) == 0 || !rows.Next() {
				return false, rowError()
			}
			var kind, id, old, version, aliases, raw, digest, inspection, imports string
			var revision, epoch int
			var enabled, usable bool
			if rows.Scan(&kind, &id, &old, &version, &revision, &epoch, &enabled, &usable, &aliases, &raw, &digest, &inspection, &imports) != nil {
				return false, cmp.Or(ctx.Err(), errDatabase)
			}
			source := sources[0]
			sources = sources[1:]
			ref := storyObject{"kind": "pack", "scope": kind, "bindingId": id, "packRef": storyObject{"installedPackId": old, "packVersion": version}}
			if target != "" {
				ref["targetId"] = target
			}
			if !usable || kind != want.Kind || m.migratedBindings[id] != old || m.packIDs[old] == "" ||
				!legacyPackSource(source, ref, binding, []any{"definition"}) || binding["enabled"] != enabled ||
				binding["removed"] != false || binding["versionRemoved"] != false || binding["available"] != true ||
				binding["bindingId"] != id || binding["digest"] != digest || !stateEqual(binding["packRef"], ref["packRef"]) ||
				!stateEqual(binding["bindingRevision"], revision) || !stateEqual(binding["onceEpoch"], epoch) ||
				!stateEqual(binding["sourceMap"], []any{}) || !stateEqual(binding["aliases"], storyObject{}) ||
				!stateEqual(storyJSON([]byte(aliases)), binding["aliases"]) || !stateEqual(storyJSON([]byte(imports)), storyObject{}) ||
				!stateEqual(storyJSON([]byte(inspection)), source["inspection"]) {
				return false, nil
			}
			declaration := packStateDeclaration{InstalledPackID: m.packIDs[old], BindingID: id, OnceEpoch: epoch}
			if !declaration.readLegacyState(source, raw) {
				return false, nil
			}
			// Dart records disabled sources in the identity, but only active
			// declarations contribute to the definition and its execution ledger.
			if !enabled {
				continue
			}
			refs[id] = ref
			s.Bindings = append(s.Bindings, declaration)
			versions = append(versions, version)
		}
	}
	if rows.Next() || rows.Err() != nil {
		return false, rowError()
	}
	s.bindLegacyVersions(versions)
	return len(sources) == 0, nil
}

// stagePackVersion already compared the archive and digest. Only the original
// declarations can supply a rule, never its saved execution receipt.
func (d *packStateDeclaration) readLegacyState(source storyObject, raw string) bool {
	manifest, _ := storyJSON([]byte(strings.TrimPrefix(raw, "\uFEFF"))).(storyObject)
	inspection, _ := source["inspection"].(storyObject)
	checked, _ := inspection["dshgo"].(storyObject)
	ext, present := manifest["dshgo"]
	if !stateEqual(manifest["schemaPatches"], source["schemaPatches"]) || source["rawPresent"] != present || !stateEqual(ext, source["raw"]) {
		return false
	}
	if source["enabled"] == false {
		return true
	}
	if !stateEqual(storyDefault(checked, "issues", []any{}), []any{}) ||
		!stateEqual(storyDefault(manifest, "resources", []any{}), []any{}) || !stateEqual(storyDefault(manifest, "references", []any{}), []any{}) {
		return false
	}
	patches := legacyConfigRows(manifest["schemaPatches"])
	if len(patches) > 0 {
		d.SchemaPatches = encoded(manifest["schemaPatches"])
	}
	own, _ := ext.(storyObject)
	if present {
		if !legacyStateCarrier(own, true) {
			return false
		}
		if director, ok := own["director"].(storyObject); ok {
			d.EventRules = encoded(director["eventRules"])
		}
		if state, ok := own["state"].(storyObject); ok {
			// Draft exports can repeat the root in state.schema.
			if schema, repeated := state["schema"]; repeated && (len(patches) != 1 || patches[0]["path"] != "" || !stateEqual(patches[0]["node"], schema)) {
				return false
			}
			d.State = encoded(state)
		}
	}
	return d.State != nil || d.SchemaPatches != nil || d.EventRules != nil || own["story"] != nil
}
