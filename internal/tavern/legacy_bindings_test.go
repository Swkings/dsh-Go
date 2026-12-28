package tavern

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func legacyBindingsFixture(t *testing.T) (string, [][]byte) {
	t.Helper()
	source := legacyV5(t)
	fixtureSQL(t, source, packSchema+packBindingSchema+`
		INSERT INTO gameplay_packs VALUES('old','sea');
		INSERT INTO gameplay_operations VALUES('other','edit','update_scope','{}','{}');`)
	var archives [][]byte
	for _, version := range []string{"1", "2"} {
		raw, err := encodePack(storyObject{
			"formatVersion": 1, "packId": "sea", "packVersion": version,
			"resources": []any{storyObject{"kind": "lorebook", "localId": "book", "path": "book.json",
				"entries": []any{storyObject{"localId": "main", "pointer": "/entries/ship"}}}},
		}, map[string][]byte{"book.json": []byte(`{"entries":{"ship":{"uid":7,"key":["ship"],"content":"port","sticky":2,"cooldown":null}}}`)})
		if err != nil {
			t.Fatal(err)
		}
		p, err := decodePack(raw)
		if err != nil {
			t.Fatal(err)
		}
		fixtureSQL(t, source, fmt.Sprintf(`INSERT INTO gameplay_pack_versions VALUES
			('old','%s',CAST(X'%x' AS TEXT),'%s',X'%x','{}',1,0)`, version, p.manifestRaw, p.digest, raw))
		archives = append(archives, raw)
	}
	fixtureSQL(t, source, `
		INSERT INTO gameplay_scopes VALUES
			('global','',7),('character','card',1),('chat','story',2),
			('character','gone',1),('chat','gone',1),('character','empty',1);
		INSERT INTO gameplay_bindings VALUES
			('b','global','',3,'old','1',0,1,1,1,'{}','{}'),
			('a','global','',5,'old','2',1,0,0,2,'{"friend":"b"}','{"crew":{"domainId":"foreign","operationId":"other"}}'),
			('c','character','card',1,'old','1',0,0,0,1,'{}','{}'),
			('d','chat','story',2,'old','2',1,0,0,1,'{}','{}'),
			('e','character','gone',1,'old','1',1,0,0,1,'{}','{}'),
			('f','chat','gone',1,'old','1',1,0,0,1,'{}','{}');
		INSERT INTO gameplay_source_ids
			SELECT binding_id,'lorebook','book','',binding_id||'/book',NULL,NULL FROM gameplay_bindings;
		INSERT INTO gameplay_source_ids
			SELECT binding_id,'lorebook','book','main',binding_id||'/main',once_epoch,
				'{"sticky":2,"cooldown":null}' FROM gameplay_bindings;
		INSERT INTO gameplay_source_ids VALUES('a','lorebook','book','lost','a/lost',1,'{}');`)
	return source, archives
}

func TestLegacyBindingsMerge(t *testing.T) {
	ctx := t.Context()
	source, archives := legacyBindingsFixture(t)
	fixtureSQL(t, source, `UPDATE gameplay_bindings SET aliases_json='{"next":"d","stale":"gone","skipped":"e"}' WHERE binding_id='c'`)
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("activate=%v", enabled), func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			installed := "old"
			packs := len(archives)
			if enabled {
				for _, raw := range archives {
					got, err := l.ImportPack(ctx, raw)
					if err != nil {
						t.Fatal(err)
					}
					installed = got.Version.Ref.InstalledPackID
				}
				packs = 0
			}
			p, err := l.Preview(ctx, source)
			if err != nil || p.Packs != packs || p.Bindings != 4 || p.EnabledBindings != 2 || p.SkippedBindings != 2 || p.SkippedAliases != 2 {
				t.Fatal("incorrect binding preview counts", err)
			}
			if got, err := l.Bindings(PackTarget{Kind: "global"}); err != nil || len(got.Bindings) != 0 {
				t.Fatal("preview published bindings", err)
			}
			if enabled {
				err = l.ConfirmMigration(ctx, p.ID, true)
			} else {
				err = l.Confirm(ctx, p.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			s := testPackStore(t, l.dir)
			global, err := s.scope(PackScope{Kind: "global"})
			if err != nil || global.Token.Revision != 7 || len(global.Bindings) != 2 {
				t.Fatal("global scope", err)
			}
			a, b := global.Bindings[0], global.Bindings[1]
			if a.BindingID != "a" || a.Order != 0 || a.BindingRevision != 5 || a.OnceEpoch != 2 || a.Enabled != enabled ||
				a.Aliases["friend"] != "b" || len(a.CastImports) != 0 || a.PackRef != (PackRef{installed, "2"}) ||
				b.BindingID != "b" || b.Order != 1 || !b.Removed || b.Enabled || b.PackRef != (PackRef{installed, "1"}) {
				t.Fatal("binding order, references or consent changed")
			}
			if len(a.SourceMap) != 3 || a.SourceMap[0].StableID != "a/book" || a.SourceMap[0].WIPolicy != nil ||
				a.SourceMap[1].StableID != "a/main" || a.SourceMap[1].WIPolicyEpoch != 2 ||
				string(encoded(a.SourceMap[1].WIPolicy)) != `{"cooldown":null,"sticky":2}` ||
				a.SourceMap[2].StableID != "a/lost" || a.SourceMap[2].WIPolicyEpoch != 1 ||
				!reflect.DeepEqual(a.SourceMap[2].WIPolicy, storyObject{}) {
				t.Fatal("stable sources or current and historical policies changed")
			}
			character, err := s.scope(PackScope{Kind: "character", TargetID: legacyID("card", "card")})
			if err != nil || len(character.Bindings) != 1 || character.Bindings[0].BindingID != "c" || character.Bindings[0].Enabled {
				t.Fatal("wrong character target or disabled binding revived", err)
			}
			if !reflect.DeepEqual(character.Bindings[0].Aliases, map[string]string{"next": "d"}) {
				t.Fatal("forward alias lost or skipped target retained")
			}
			chat, err := s.scope(PackScope{Kind: "chat", TargetID: legacyID("chat", "story")})
			if err != nil || len(chat.Bindings) != 1 || chat.Bindings[0].BindingID != "d" || chat.Bindings[0].Enabled != enabled {
				t.Fatal("wrong chat target or enabled state", err)
			}
			var scopes, ops int
			if err := s.db.QueryRow("SELECT (SELECT COUNT(*) FROM gameplay_scopes),(SELECT COUNT(*) FROM gameplay_operations)").
				Scan(&scopes, &ops); err != nil || scopes != 3 || ops != 0 {
				t.Fatal("imported an empty or missing scope or an old receipt", err)
			}
			if err := s.db.Close(); err != nil {
				t.Fatal(err)
			}
			again, err := l.Preview(ctx, source)
			if err != nil || again.Bindings != 0 || again.EnabledBindings != 0 || again.SkippedBindings != 6 {
				t.Fatal("repeat import did not skip existing scopes", err)
			}
		})
	}
}

func TestLegacyBindingsCollision(t *testing.T) {
	for _, field := range []string{"binding", "source"} {
		t.Run(field, func(t *testing.T) {
			ctx := t.Context()
			source, archives := legacyBindingsFixture(t)
			l := &Library{dir: t.TempDir()}
			v, err := l.ImportPack(ctx, archives[0])
			if err != nil {
				t.Fatal(err)
			}
			s := testPackStore(t, l.dir)
			scope := PackScope{Kind: "character", TargetID: legacyID("card", "card")}
			created, err := s.updateScope(scope, PackRevision{DomainID: v.Version.Availability.DomainID}, "local",
				[]PackEdit{{Kind: "create", ClientKey: "mine", PackRef: &v.Version.Ref}}, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.db.Close(); err != nil {
				t.Fatal(err)
			}
			local := created.Snapshot.Bindings[0]
			fixtureSQL(t, source, fmt.Sprintf(`UPDATE gameplay_bindings SET aliases_json='{"shadow":"%s","rolledBack":"a"}' WHERE binding_id='d'`, local.BindingID))
			if field == "binding" {
				fixtureSQL(t, source, fmt.Sprintf(`PRAGMA defer_foreign_keys=ON; BEGIN;
					UPDATE gameplay_bindings SET binding_id='%[1]s' WHERE binding_id='b';
					UPDATE gameplay_source_ids SET binding_id='%[1]s' WHERE binding_id='b'; COMMIT`, local.BindingID))
			} else {
				fixtureSQL(t, source, fmt.Sprintf("UPDATE gameplay_source_ids SET stable_id='%s' WHERE stable_id='b/main'", local.SourceMap[1].StableID))
			}
			stage, err := os.MkdirTemp(l.dir, ".migration-")
			if err != nil {
				t.Fatal(err)
			}
			plan, err := l.prepareMigration(ctx, source, stage, true)
			if err != nil {
				t.Fatal(err)
			}
			if plan.preview.Bindings != 1 || plan.preview.EnabledBindings != 1 || plan.preview.SkippedBindings != 5 || plan.preview.SkippedAliases != 2 ||
				!reflect.DeepEqual(plan.migratedBindings, map[string]string{"d": "old"}) ||
				plan.packIDs["old"] != local.PackRef.InstalledPackID {
				t.Fatal("part of a conflicting scope was accepted")
			}
			if err := plan.publish(ctx); err != nil {
				t.Fatal(err)
			}
			s = testPackStore(t, l.dir)
			if saved, err := s.scope(scope); err != nil || !reflect.DeepEqual(saved, created.Snapshot) {
				t.Fatal("local scope changed", err)
			}
			if global, err := s.scope(PackScope{Kind: "global"}); err != nil || global.Token.Revision != 0 || len(global.Bindings) != 0 {
				t.Fatal("late collision left a partial scope", err)
			}
			if chat, err := s.scope(PackScope{Kind: "chat", TargetID: legacyID("chat", "story")}); err != nil ||
				len(chat.Bindings) != 1 || chat.Bindings[0].BindingID != "d" || len(chat.Bindings[0].Aliases) != 0 {
				t.Fatal("unrelated scope was lost", err)
			}
		})
	}
}

func TestLegacyBindingsSchema(t *testing.T) {
	source, _ := legacyBindingsFixture(t)
	fixtureSQL(t, source, `ALTER TABLE gameplay_source_ids DROP COLUMN wi_policy_epoch;
		ALTER TABLE gameplay_source_ids DROP COLUMN wi_policy_json;
		ALTER TABLE gameplay_bindings DROP COLUMN cast_imports_json`)
	l := &Library{dir: t.TempDir()}
	p, err := l.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	s := testPackStore(t, l.dir)
	got, err := s.scope(PackScope{Kind: "global"})
	if err != nil || len(got.Bindings) != 2 || len(got.Bindings[0].SourceMap) != 3 ||
		got.Bindings[0].SourceMap[1].WIPolicy != nil || got.Bindings[0].SourceMap[1].WIPolicyEpoch != 0 {
		t.Fatal("pre-policy sources were changed", err)
	}
}

func TestLegacyBindingsBeforeScopes(t *testing.T) {
	ctx := t.Context()
	l := &Library{dir: t.TempDir()}
	v, err := l.ImportPack(ctx, libraryPack(t, "sea", "1", "map"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := l.prepare(ctx, legacyPackFixture(t, "old"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if plan.packIDs["old"] != v.Version.Ref.InstalledPackID || len(plan.migratedBindings) != 0 {
		t.Fatal("pack remapping must also work before the binding schema")
	}
	s := testPackStore(t, plan.snapshot)
	var tables int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name='gameplay_scopes'").Scan(&tables); err != nil || tables != 0 {
		t.Fatal("empty binding schema was created", err)
	}
}

func TestLegacyBindingsInvalid(t *testing.T) {
	for name, statement := range map[string]string{
		"partial":  "DROP TABLE gameplay_source_ids",
		"view":     "ALTER TABLE gameplay_source_ids RENAME TO src; CREATE VIEW gameplay_source_ids AS SELECT * FROM src",
		"columns":  "ALTER TABLE gameplay_source_ids DROP COLUMN wi_policy_json",
		"aliases":  "UPDATE gameplay_bindings SET aliases_json='null' WHERE binding_id='d'",
		"alias":    `UPDATE gameplay_bindings SET aliases_json='{"member":null}' WHERE binding_id='d'`,
		"absent":   "DELETE FROM gameplay_source_ids WHERE stable_id='d/main'",
		"policy":   "UPDATE gameplay_source_ids SET wi_policy_json='[]' WHERE stable_id='d/main'",
		"unpaired": "UPDATE gameplay_source_ids SET wi_policy_epoch=NULL WHERE stable_id='d/main'",
	} {
		t.Run(name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			source, archives := legacyBindingsFixture(t)
			if _, err := l.ImportPack(t.Context(), archives[0]); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(l.dir, packDBName)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fixtureSQL(t, source, statement)
			if _, err := l.Preview(t.Context(), source); !errors.Is(err, errDatabase) {
				t.Fatal("accepted malformed bindings", err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
				t.Fatal("malformed bindings changed the catalog", err)
			}
		})
	}
}
