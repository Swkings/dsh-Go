package dsh

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func presetFixture(t *testing.T, id string) string {
	t.Helper()
	data, err := os.ReadFile("../../app/test/features/fixtures/preset_" + id + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func presetCopy(template PresetTemplate, base string) PresetDraft {
	d := PresetDraft{ID: "review", Name: "Code review", BaseID: base, Source: template.Source, Prompt: template.Prompt, Complete: template.Complete}
	for _, row := range template.Rows {
		d.Enabled = append(d.Enabled, row.Enabled)
	}
	return d
}

func TestPresetCompositionDartFixtures(t *testing.T) {
	for _, id := range []string{"standard", "minimal", "ptc", "cordis"} {
		t.Run(id, func(t *testing.T) {
			text := presetFixture(t, id)
			template, _, err := composePreset(text, nil)
			if err != nil || !template.HasPersona || template.Prompt == "" || template.Complete != (id == "minimal") {
				t.Fatal("lost persona", err)
			}
			draft := presetCopy(template, id)
			if _, raw, err := composePreset(text, &draft); err != nil || text != raw {
				t.Fatal("changed untouched YAML", err)
			}
			for i, row := range template.Rows {
				switch row.ID {
				case "persona", "tool-pwsh":
					t.Error("locked row offered")
				case "tool-web", "tool-bash":
					draft.Enabled[i] = false
				case "tool-plugin-manager":
					draft.Enabled[i] = true
				case "delegation", "persistent-shell":
					if row.Kind != "tool" {
						t.Error("group child tools not detected")
					}
				case "skill-filesystem":
					if row.Kind != "skill" {
						t.Error("skill row")
					}
				}
			}
			draft.Prompt = "审查\n  - name: other\n\"quoted\""
			draft.Complete = !template.Complete
			_, raw, err := composePreset(text, &draft)
			if err != nil {
				t.Fatal(err)
			}
			next, _, err := composePreset(raw, nil)
			if err != nil || next.Prompt != draft.Prompt || next.Complete != draft.Complete || !slices.Equal(presetCopy(next, id).Enabled, draft.Enabled) {
				t.Fatal("changed unrelated rows", err)
			}
			if id == "standard" && (!strings.Contains(raw, "disabled: !!js process.platform !== 'win32'") || strings.Contains(raw, "disabled: !!js process.platform === 'win32'")) {
				t.Fatal("platform condition not retained or overridden")
			}
			if id == "minimal" && !strings.Contains(raw, "includeRuntimeContext: false") {
				t.Error("lost persona property")
			}
		})
	}
}

func TestPresetSingleFields(t *testing.T) {
	raw := "- name: '@deepseek-ai/dsh-persona'\n  config:\n    complete: true\n- name: tool\n"
	template, _, err := composePreset(raw, nil)
	if err != nil || !template.Complete || len(template.Rows) != 1 {
		t.Fatal("single fields", err)
	}
	draft := presetCopy(template, "standard")
	draft.Complete = false
	draft.Prompt = "New"
	draft.Enabled[0] = false
	_, updated, err := composePreset(raw, &draft)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := composePreset(updated, nil)
	if err != nil || next.Complete || next.Prompt != "New" || len(next.Rows) != 1 || next.Rows[0].Enabled {
		t.Fatal("lost changes", err)
	}
}

func TestPresetPassiveTags(t *testing.T) {
	source := "- id: original\n  name: one\n  config: &cfg\n    expression: !!js 'throw new Error()'\n    plans: |\n      - id: nested\n- id: second\n  name: two\n  config: *cfg\n- *cfg\n"
	template, _, err := composePreset(source, nil)
	if err != nil || len(template.Rows) != 2 {
		t.Fatal(err)
	}
	draft := presetCopy(template, "standard")
	draft.Enabled[1] = false
	_, rendered, err := composePreset(source, &draft)
	if err != nil || rendered != strings.Replace(source, "  name: two", "  disabled: true\n  name: two", 1) {
		t.Fatal("tag or alias changed", err)
	}
	if _, err := (presetOrigin{}).files(draft, rendered); err != nil {
		t.Fatal(err)
	}
	aliases := "- name: one\n  disabled: &skip true\n- name: two\n  disabled: *skip\n"
	locked, verbatim, err := composePreset(aliases, nil)
	if err != nil || len(locked.Rows) != 0 || verbatim != aliases {
		t.Fatal("changed aliased switch")
	}
	for _, text := range []string{"- name: bad\n  ref: *missing", "- name: one\n---\n- name: more", "- id: x\n  config: [", "secret: fixture"} {
		if _, _, err := composePreset(text, nil); err == nil {
			t.Fatal("accepted unsafe document")
		}
	}
}

func TestPresetAuthorCurrentOwner(t *testing.T) {
	ctx := t.Context()
	raw := presetFixture(t, "standard")
	owner := object{"name": "@local/dsh-preset-test", "removable": true, "rows": []any{object{"rowId": "preset-test", "moduleName": presetModule}}}
	bundles := []any{owner}
	presets := []any{object{"id": "standard", "order": 1}, object{"id": "cordis", "order": 4}, object{"id": "test", "order": 8}}
	selected := "cordis"
	c := profileClient(t, func(method string, args object) object {
		var value any
		switch method {
		case "agentPresets/list":
			value = object{"presets": presets}
		case "settings/describe":
			return nil
		case "agentPresets/read":
			value = object{"agentPreset": args["agentPreset"], "content": raw}
		case "pluginManager/listBundles":
			value = bundles
		case "session/projections":
			if obj(args["request"])["sessionId"] != "created" {
				t.Fatal("wrong session")
			}
			value = object{"values": object{"agentPreset": selected}}
		default:
			t.Fatal("unexpected mutation", method)
		}
		return object{"ok": true, "value": value}
	})
	catalog, err := c.AgentPresets(ctx)
	if err != nil || !catalog.Presets[2].Editable || catalog.Presets[1].Editable {
		t.Fatal("custom ownership", err)
	}
	for _, blocked := range []string{"minimal", "standard", "cordis", "test/../escape", "dsh-go-diagnostics"} {
		if _, err := c.PresetTemplate(ctx, blocked, true); err == nil {
			t.Fatal("edited reserved or unknown preset")
		}
	}
	template, err := c.PresetTemplate(ctx, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	draft := presetCopy(*template, "test")
	draft.ID = "test"
	draft.Edit = true
	built, err := c.BuildPresetFiles(ctx, draft, "created")
	if err != nil || built.Replacing != owner["name"] || !strings.Contains(built.Patch, "order: 8\n") {
		t.Fatal("incorrect replacement", err)
	}
	for _, key := range []string{"optional", "official", "removable"} {
		owner[key] = key != "removable"
		if _, err := c.BuildPresetFiles(ctx, draft, "created"); err != errPresetStale {
			t.Fatal("owner no longer eligible", key, err)
		}
		owner[key] = key == "removable"
	}
	owner["name"] = "@local/other"
	if _, err := c.BuildPresetFiles(ctx, draft, "created"); err != errPresetStale {
		t.Fatal("changed owner")
	}
	owner["name"] = built.Replacing
	bundles = append(bundles, owner)
	if _, err := c.BuildPresetFiles(ctx, draft, "created"); err != errPresetStale {
		t.Fatal("ambiguous owner")
	}
	bundles = bundles[:1]
	selected = "standard"
	if _, err := c.BuildPresetFiles(ctx, draft, "created"); err != errPresetStale {
		t.Fatal("ordinary chat accepted")
	}
	template, err = c.PresetTemplate(ctx, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	draft = presetCopy(*template, "test")
	draft.Name = "Check \"this\""
	draft.Description = "Test\n- insert: []"
	built, err = c.BuildPresetFiles(ctx, draft, "")
	if err != nil || built.Replacing != "" {
		t.Fatal(err)
	}
	var pkg object
	if json.Unmarshal([]byte(built.PackageJSON), &pkg) != nil || pkg["name"] != "@local/dsh-preset-review" || obj(obj(pkg["dsh"])["bundle"])["patch"] != "./cordis.patch.yml" {
		t.Fatal("invalid package manifest")
	}
	patch, err := presetYAML(built.Patch)
	if err != nil || len(patch.Content) != 1 {
		t.Fatal("invalid patch", err)
	}
	decl := presetField(patch.Content[0], "insert").Content[0]
	config := presetField(decl, "config")
	if presetString(presetField(decl, "name")) != presetModule || presetString(presetField(config, "description")) != draft.Description || presetField(config, "order").Value != "9" || len(presetField(config, "plugins").Content) != 22 {
		t.Fatal("incomplete declaration")
	}
	for _, invalid := range []string{"../escape", "occupied/id", "BAD", "test", "--", strings.Repeat("a", 41)} {
		d := draft
		d.ID = invalid
		if _, err := c.BuildPresetFiles(ctx, d, ""); err == nil {
			t.Error("accepted invalid id")
		}
	}
	draft.Prompt = "token: fixture"
	if _, err := c.BuildPresetFiles(ctx, draft, ""); err != errPresetPrivate {
		t.Fatal("sensitive prompt allowed")
	}
	draft.Prompt = ""
	raw += "\n- name: changed"
	if _, err := c.BuildPresetFiles(ctx, draft, ""); err != errPresetStale {
		t.Fatal("changed composition allowed")
	}
	obj(presets[1])["broken"] = "unavailable"
	if _, err := c.PresetTemplate(ctx, "test", false); err != errPresetStale {
		t.Fatal("broken creator allowed")
	}
}
