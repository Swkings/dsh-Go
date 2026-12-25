package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorldMigratedDefaults(t *testing.T) {
	for _, backup := range []bool{false, true} {
		name := "directory"
		if backup {
			name = "backup"
		}
		t.Run(name, func(t *testing.T) {
			source := legacyV5(t)
			settings := []byte(`{"settings":{
				"worldInfo":{"world_info_recursive":true,"world_info_depth":5,"custom":"not-to-copy"},
				"lorebooks":{"global":["world"],"chat":["other"],"custom":["not-to-copy"]},
				"private":"not-to-copy","provider":{"custom":"not-to-copy"}
			},"private":"not-to-copy"}`)
			fixtureFile(t, filepath.Join(source, "settings.json"), settings)
			fixtureFile(t, filepath.Join(source, "lorebooks", "other.json"), []byte(`{"entries":{}}`))
			fixtureSQL(t, source, `
			 UPDATE chats SET settings='{"worldInfo":{"world_info_depth":2},"stLorebookIds":{"old":"other"}}', metadata='{"world_info":"old"}';
			 INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings)
			 VALUES('override','card','other',1,2,'{"world_info":"old"}','{"stLorebookIds":{"old":"other"},"worldInfo":{"world_info_recursive":false},"lorebooks":{"chat":[],"global":[]}}');
			`)
			lib := Library{dir: t.TempDir()}
			path := source
			if backup {
				path = zipFixture(t, source, false)
			}
			stage := t.TempDir()
			if _, err := lib.prepare(t.Context(), path, stage); err != nil {
				t.Fatal(err)
			}
			check := func(dir string) {
				t.Helper()
				if err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
					if err != nil || entry.IsDir() {
						return err
					}
					b, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if entry.Name() == "settings.json" || bytes.Contains(b, []byte("not-to-copy")) {
						t.Fatalf("copied unapproved settings in %q", entry.Name())
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			check(stage)
			preview, err := lib.Preview(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			if err = lib.Confirm(t.Context(), preview.ID); err != nil {
				t.Fatal(err)
			}
			check(lib.dir)
			open := func(id string) tree {
				path, err := lib.path(legacyID("card", "card"), legacyID("chat", id))
				if err != nil {
					t.Fatal(err)
				}
				tree, err := readTree(path)
				if err != nil {
					t.Fatal(err)
				}
				return tree
			}
			first := open("story")[0].WorldConfig
			if !first.Settings.Recursive || first.Settings.Depth != 2 || first.Books[legacyID("book", "world")].Source != "global" ||
				first.Books[legacyID("book", "other")].Name != "old" {
				t.Fatalf("wrong merged settings %+v", first)
			}
			second := open("override")[0].WorldConfig
			if second.Settings.Recursive || second.Settings.Depth != 5 || len(second.Books) != 1 {
				t.Fatalf("chat did not override inherited list %+v", second)
			}
			fresh, err := lib.New(legacyID("card", "card"), "User", "")
			if err != nil {
				t.Fatal(err)
			}
			books, err := lib.Books(legacyID("card", "card"), fresh.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, book := range books {
				if book.Active && !book.Embedded {
					t.Fatal("global settings applied to unrelated chat")
				}
			}
		})
	}
}

func TestWorldMigrationChangedDefaults(t *testing.T) {
	source := legacyV5(t)
	lib := Library{dir: t.TempDir()}
	preview, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"settings":{"worldInfo":{"world_info_recursive":true}}}`))
	if err = lib.Confirm(t.Context(), preview.ID); !errors.Is(err, errStale) {
		t.Fatal("stale preview accepted", err)
	}
}
