package tavern

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"

	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

const fixtureDir = "../../packages/dsh_tavern/test/fixtures/"

func fixtureFile(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixtureSQL(t *testing.T, source, statement string) {
	t.Helper()
	db, err := driver.Open(filepath.Join(source, legacyDB), fts5.Register)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func legacyFixture(t *testing.T) string {
	t.Helper()
	source := t.TempDir()
	card := filepath.Join(source, "characters", "card")
	original := cardFixture(t, "v3.json")
	fixtureFile(t, filepath.Join(card, "original.json"), original)
	fixtureFile(t, filepath.Join(card, "card.json"), bytes.Replace(original, []byte("知更"), []byte("风铃"), 1))
	fixtureFile(t, filepath.Join(card, "library.json"), []byte(`{"version":1,"sourceFormat":"json","importedAt":"2026-01-01T12:00:00.000Z","resources":["bell.txt"],"hasPng":false}`))
	fixtureFile(t, filepath.Join(card, "resources", "bell.txt"), []byte("asset"))
	fixtureFile(t, filepath.Join(source, "lorebooks", "world.json"), []byte(`{"name":"海港","entries":{"1":{"key":["船"],"content":"灯塔"}}}`))
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"notImported":true}`))
	return source
}

// The Dart schema writes a full-text index through triggers. Only the
// fixture writer needs FTS5, migration reads the base tables directly.
func legacyV5(t *testing.T) string {
	t.Helper()
	source := legacyFixture(t)
	schema, err := os.ReadFile(fixtureDir + "t12a_schema_v5.sql")
	if err != nil {
		t.Fatal(err)
	}
	fixtureSQL(t, source, string(schema)+`
 INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings)
 VALUES('story','card','出航',1,2,'{"author":"tester"}','{"lorebooks":{"global":["world"]}}');
 INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,extra) VALUES
 ('root','story',NULL,1,'user','游客','借船',1,'{}'),
 ('a','story','root',2,'character','风铃','返航',2,'{"dshgo":{"branchName":"西"}}'),
 ('b','story','root',2,'character','风铃','出港',3,'{}'),
 ('a1','story','a',3,'user','游客','回家',4,'{}'),
 ('b1','story','b',3,'user','游客','启程',5,'{}');
 UPDATE nodes SET selected_child_id='b' WHERE id='root';
 UPDATE nodes SET selected_child_id='a1' WHERE id='a';
 UPDATE nodes SET selected_child_id='b1' WHERE id='b';
 UPDATE chats SET selected_root_id='root',current_leaf_id='b1';
 `)
	return source
}

func zipFixture(t *testing.T, source string, damage bool) string {
	t.Helper()
	return zipFixtureVersion(t, source, damage, 5)
}

func zipFixtureVersion(t *testing.T, source string, damage bool, version int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	write := func(name string, b []byte) {
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	write("data/", nil)
	var dirs []string
	var files []map[string]any
	err = fs.WalkDir(os.DirFS(source), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if entry.IsDir() {
			dirs = append(dirs, name)
			write("data/"+name+"/", nil)
			return nil
		}
		b, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			return err
		}
		files = append(files, map[string]any{"path": name, "size": len(b), "sha256": fmt.Sprintf("%x", sha256.Sum256(b))})
		if damage && name == "settings.json" {
			b[0] = '!'
		}
		write("data/"+name, b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{
		"format": "dshgo-tavern-backup", "version": 1, "createdAt": "2026-12-25T18:00:00.000Z", "sqliteUserVersion": version, "directories": dirs, "files": files,
	})
	if err != nil {
		t.Fatal(err)
	}
	write("manifest.json", data)
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMigration(t *testing.T) {
	ctx := t.Context()
	source := legacyV5(t)
	lib := Library{dir: t.TempDir()}
	preview, err := lib.Preview(ctx, zipFixture(t, source, false))
	if err != nil || preview.Version != 5 || preview.Cards != 1 || preview.Messages != 5 || preview.Chats != 1 || preview.Alternatives != 1 || preview.Books != 1 {
		t.Fatalf("preview %+v %v", preview, err)
	}
	if files, _ := os.ReadDir(lib.dir); len(files) != 0 {
		t.Fatal("preview wrote to library")
	}
	if err = lib.Confirm(ctx, "incorrect"); !errors.Is(err, errStale) {
		t.Fatal(err)
	}
	if err = lib.Confirm(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	if err = lib.Confirm(ctx, preview.ID); !errors.Is(err, errStale) {
		t.Fatal("replayed preview", err)
	}
	if _, err = os.Stat(filepath.Join(lib.dir, "settings.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("settings copied")
	}
	shelf, err := lib.Shelf()
	if err != nil || len(shelf) != 1 || shelf[0].Card.Name != "风铃" || len(shelf[0].Chats) != 1 {
		t.Fatalf("%+v %v", shelf, err)
	}
	c := shelf[0].Card
	id := shelf[0].Chats[0].ID
	if raw, _, err := lib.ExportCard(c.ID, true); err != nil || !bytes.Equal(raw, cardFixture(t, "v3.json")) {
		t.Fatal("damaged original", err)
	}
	if data, err := os.ReadFile(filepath.Join(lib.dir, c.ID, "resources", "bell.txt")); err != nil || string(data) != "asset" {
		t.Fatal("resource", err)
	}
	chat, err := lib.Open(c.ID, id)
	if err != nil || chat.Group != nil || chat.Title != "出航" || chat.User != "游客" || len(chat.Messages) != 3 || chat.Messages[2].Content != "启程" || len(chat.Branches[1].Choices) != 2 || chat.Branches[1].Choices[0].Label != "西" {
		t.Fatal(chat, err)
	}
	books, err := lib.Books(c.ID, id)
	if err != nil || !slices.ContainsFunc(books, func(book BookInfo) bool { return book.Name == "海港" && book.Active }) {
		t.Fatal(books, err)
	}
	chat, err = lib.Change(c.ID, id, chat.Branches[1].Choices[0].Node, "select", "")
	if err != nil || len(chat.Messages) != 3 || chat.Messages[2].Content != "回家" {
		t.Fatal(chat, err)
	}
	c.Name = "local edit"
	if err = lib.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	preview, err = lib.Preview(ctx, source)
	if err != nil || preview.Skipped != 3 || preview.Cards+preview.Chats+preview.Books != 0 {
		t.Fatal(preview, err)
	}
	if err = lib.Confirm(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	if c, err := lib.card(c.ID); err != nil || c.Name != "local edit" {
		t.Fatal("overwrote local changes")
	}
	if chat, err = lib.Open(c.ID, id); err != nil || chat.Messages[2].Content != "回家" {
		t.Fatal("overwrote selected path")
	}
}

func TestMigrationSQLite17(t *testing.T) {
	source := legacyFixture(t)
	raw, err := os.ReadFile(fixtureDir + "spreset/schema17.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, filepath.Join(source, legacyDB), raw)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), source)
	if err != nil || p.Version != 17 || p.Chats != 1 || p.Messages != 3 {
		t.Fatal(p, err)
	}
}

func TestMigrationRejectsDamage(t *testing.T) {
	for _, item := range []string{"sha", "source changed", "wal", "future version", "wrong parent", "broken card", "missing card payload", "invalid utf8", "invalid original", "cancel", "symlink", "path traversal"} {
		t.Run(item, func(t *testing.T) {
			ctx := t.Context()
			source := legacyV5(t)
			lib := Library{dir: t.TempDir()}
			switch item {
			case "sha":
				source = zipFixture(t, source, true)
			case "source changed":
				p, err := lib.Preview(ctx, source)
				if err != nil {
					t.Fatal(err)
				}
				fixtureSQL(t, source, "UPDATE chats SET title='changed'")
				if err = lib.Confirm(ctx, p.ID); !errors.Is(err, errStale) {
					t.Fatal(err)
				}
			case "wal":
				fixtureFile(t, filepath.Join(source, legacyDB+"-wal"), []byte("open"))
			case "future version":
				fixtureSQL(t, source, "PRAGMA user_version=999")
			case "wrong parent":
				fixtureSQL(t, source, "UPDATE nodes SET selected_child_id='a1' WHERE id='b'")
			case "broken card":
				fixtureFile(t, filepath.Join(source, "characters", "card", "card.json"), []byte("invalid"))
			case "missing card payload":
				fixtureFile(t, filepath.Join(source, "characters", "card", "card.json"), []byte(`{"spec":"chara_card_v3"}`))
			case "invalid utf8":
				fixtureFile(t, filepath.Join(source, "characters", "card", "card.json"), []byte("{\"name\":\"\xff\"}"))
			case "invalid original":
				fixtureFile(t, filepath.Join(source, "characters", "card", "original.json"), []byte(`{}`))
			case "cancel":
				p, err := lib.Preview(ctx, source)
				if err != nil {
					t.Fatal(err)
				}
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				if err = lib.Confirm(cancelled, p.ID); !errors.Is(err, context.Canceled) {
					t.Fatal("cancel not honored", err)
				}
			case "symlink":
				if err := os.Symlink(filepath.Join(source, legacyDB), filepath.Join(source, "lorebooks", "other.json")); err != nil {
					t.Skip(err)
				}
			case "path traversal":
				f, err := os.Create(filepath.Join(t.TempDir(), "traversal.zip"))
				if err != nil {
					t.Fatal(err)
				}
				z := zip.NewWriter(f)
				if _, err = z.Create("data/../destination"); err != nil {
					t.Fatal(err)
				}
				if err = z.Close(); err != nil {
					t.Fatal(err)
				}
				f.Close()
				source = f.Name()
			}
			if item != "source changed" && item != "cancel" {
				if _, err := lib.Preview(ctx, source); err == nil || !strings.HasPrefix(err.Error(), "tavern/") {
					t.Fatal(err)
				}
			}
			if files, _ := os.ReadDir(lib.dir); len(files) != 0 {
				t.Fatal("failure wrote to library")
			}
		})
	}
}

func TestMobileTavernStorage(t *testing.T) {
	dir := t.TempDir()
	lib := Library{StoragePath: func() string { return "" }}
	if _, err := lib.Shelf(); err == nil || err.Error() != "tavern/storage" {
		t.Fatal("unavailable mobile storage must not fall back to the desktop library")
	}
	source := zipFixture(t, legacyV5(t), false)
	t.Setenv("TMPDIR", filepath.Join(dir, "absent"))
	lib.StoragePath = func() string { return dir }
	preview, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := lib.Shelf()
	if err != nil || len(shelf) != 1 {
		t.Fatalf("mobile library not restored: %v", err)
	}
	if items, err := os.ReadDir(dir); err != nil || len(items) != 1 || items[0].Name() != "tavern" {
		t.Fatal("unexpected files outside private tavern storage")
	}
}
