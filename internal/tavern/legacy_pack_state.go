package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"strings"
)

// Recover only the single, unshadowed root of an ordinary chat. A saved
// value cannot attest to rules, event registries or a different host.
func (c legacyIdentity) stateRoot(chat oldChat) (source, binding storyObject) {
	x := c.identity
	cards, _ := x["cards"].(storyObject)
	sources := legacyConfigRows(x["sources"])
	if len(cards) != 1 || len(sources) != 2 || !stateEqual(x["rosterCharacterIds"], []any{}) ||
		!stateEqual(x["conflicts"], []any{}) || !stateEqual(c.mapping, []any{}) {
		return nil, nil
	}
	if host, _ := legacyHostStory(cards, sources, chat.character); host == nil || sources[0]["rawPresent"] != false {
		return nil, nil
	}
	facts := legacyConfigFacts(x)
	state, events := facts["/state"], facts["/director/eventRules"]
	if state["present"] != true || state["executable"] != true || state["compositionEligible"] != true ||
		!stateEqual(state["rules"], []any{}) || events["compositionEligible"] != true || !stateEqual(events["registries"], []any{}) ||
		!stateEqual(facts["/references"]["items"], []any{}) {
		return nil, nil
	}
	for _, path := range []string{"/story", "/director/eventRules", "/director/secretSlots", "/director/every", "/tools", "/references", "/components/custom", "/dice/skills"} {
		if facts[path]["present"] != false {
			return nil, nil
		}
	}
	source = sources[1]
	inspection, _ := source["inspection"].(storyObject)
	checked, _ := inspection["dshgo"].(storyObject)
	patches := legacyConfigRows(source["schemaPatches"])
	if len(patches) != 1 || patches[0]["path"] != "" || !stateEqual(storyDefault(checked, "issues", []any{}), []any{}) {
		return nil, nil
	}
	ledger, _ := x["bindings"].(storyObject)
	scopes := legacyConfigRows(ledger["scopes"])
	if len(scopes) != 3 {
		return nil, nil
	}
	for i, want := range []PackScope{{"global", ""}, {"character", chat.character}, {"chat", chat.id}} {
		scope := scopes[i]
		target, _ := scope["targetId"].(string)
		if scope["scope"] != want.Kind || target != want.TargetID || i == 0 && scope["targetId"] != nil {
			return nil, nil
		}
		rows := legacyConfigRows(scope["bindings"])
		if rows == nil || len(rows) > 1 || len(rows) == 1 && binding != nil {
			return nil, nil
		}
		if len(rows) == 0 {
			continue
		}
		binding = rows[0]
		ref := storyObject{"kind": "pack", "scope": want.Kind, "bindingId": binding["bindingId"], "packRef": binding["packRef"]}
		if target != "" {
			ref["targetId"] = target
		}
		field := storyObject{"path": "/state/schema", "winner": ref, "sourcePath": "/schemaPatches/0/node", "shadowed": []any{}}
		if !legacyPackSource(source, ref, binding, []any{"definition"}) || binding["enabled"] != true ||
			!stateEqual(binding["sourceMap"], []any{}) || !stateEqual(binding["aliases"], storyObject{}) ||
			!stateEqual(x["fieldSources"], []any{field}) {
			return nil, nil
		}
	}
	return source, binding
}

func (m *migration) loadLegacyPackState(ctx context.Context, db *sql.DB, t tree, id string, chat oldChat) error {
	c, ok, err := readLegacyIdentity(ctx, db, id, chat, false)
	if !ok {
		return err
	}
	source, row := c.stateRoot(chat)
	if row == nil {
		return nil
	}
	ref, _ := row["packRef"].(storyObject)
	version, _ := ref["packVersion"].(string)
	old, _ := ref["installedPackId"].(string)
	binding, _ := row["bindingId"].(string)
	epoch, ok := stateNativeInt(row["onceEpoch"])
	revision, valid := stateNativeInt(row["bindingRevision"])
	digest, _ := row["digest"].(string)
	if !ok || !valid || m.migratedBindings[binding] != old || m.packIDs[old] == "" {
		return nil
	}
	// stagePackVersion checked the original archive and its digest. Require
	// the exact source that was copied, not a same-ID local binding.
	target, _ := source["targetId"].(string)
	var raw, aliases, inspection string
	err = db.QueryRowContext(ctx, `SELECT v.manifest_raw, b.aliases_json, v.inspection_json
		FROM gameplay_bindings b JOIN gameplay_pack_versions v USING(installed_pack_id,pack_version)
		WHERE b.binding_id=? AND b.scope=? AND b.target=? AND b.revision=? AND b.once_epoch=?
		AND b.installed_pack_id=? AND b.pack_version=? AND v.digest=?
		AND b.enabled=1 AND b.removed=0 AND v.removed=0
		AND NOT EXISTS (SELECT 1 FROM gameplay_source_ids WHERE binding_id=b.binding_id)`,
		binding, source["scope"], target, revision, epoch, old, version, digest).Scan(&raw, &aliases, &inspection)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	manifest, _ := storyJSON([]byte(strings.TrimPrefix(raw, "\uFEFF"))).(storyObject)
	ext, present := manifest["dshgo"]
	if !stateEqual(storyJSON([]byte(aliases)), row["aliases"]) || !stateEqual(storyJSON([]byte(inspection)), source["inspection"]) ||
		!stateEqual(manifest["schemaPatches"], source["schemaPatches"]) || !stateEqual(storyDefault(manifest, "resources", []any{}), []any{}) ||
		!stateEqual(storyDefault(manifest, "references", []any{}), []any{}) || source["rawPresent"] != present || !stateEqual(ext, source["raw"]) {
		return nil
	}
	declaration := packStateDeclaration{InstalledPackID: m.packIDs[old], BindingID: binding, OnceEpoch: int(epoch), SchemaPatches: encoded(manifest["schemaPatches"])}
	if present {
		// Draft exports can repeat the root in state.schema.
		own, _ := ext.(storyObject)
		schema := storyObject{"schema": legacyConfigRows(manifest["schemaPatches"])[0]["node"]}
		if !stateEqual(own, storyObject{"state": schema}) && !stateEqual(own, storyObject{"v": 1, "state": schema}) {
			return nil
		}
		declaration.State = encoded(schema)
	}
	s := packStateSnapshot{Sources: c.sum, Bindings: []packStateDeclaration{declaration}, LegacyVersion: version}
	s.LegacyCheck = s.configID()
	cfg := s.compile(id)
	if cfg.id == "" || len(cfg.composition.issues) != 0 || !stateEqual(c.identity["effective"], storyObject{"state": cfg.composition.state}) {
		return nil
	}
	if t[0].PackStates == nil {
		t[0].PackStates = map[string]packStateSnapshot{}
	}
	t[0].PackStates[id] = s
	return nil
}
