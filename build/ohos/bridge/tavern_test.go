//go:build server && ohos

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

type tavernView struct {
	*bridge
	t                 *testing.T
	files, cache      string
	requests, replies chan []byte
	stop              func()
}

func openTavern(t *testing.T) *tavernView {
	t.Helper()
	v := &tavernView{t: t, files: t.TempDir(), cache: t.TempDir(), requests: make(chan []byte, 8), replies: make(chan []byte, 8)}
	b, err := open(func(raw []byte) { v.replies <- raw }, func(raw []byte) { v.requests <- raw }, false)
	if err != nil {
		t.Fatal(err)
	}
	v.bridge = b
	v.stop = sync.OnceFunc(func() { b.close(); b.calls.Wait() })
	t.Cleanup(v.stop)
	v.start("TavernShelf")
	v.answer(v.next("import.base"), v.files)
	v.result("")
	return v
}

func (v *tavernView) start(method string, args ...any) {
	v.t.Helper()
	if !v.send(message(v.t, v.bridge, method, args...)) {
		v.t.Fatal("refused", method)
	}
}

func (v *tavernView) next(action string) command {
	v.t.Helper()
	cmd := companionFrame[command](v.t, v.requests)
	if cmd.Action != action {
		v.t.Fatalf("got %s, want %s", cmd.Action, action)
	}
	return cmd
}

func (v *tavernView) answer(cmd command, state any) {
	v.t.Helper()
	if !v.complete(receipt(cmd, state)) {
		v.t.Fatal("stale native request", cmd.Action)
	}
}

func (v *tavernView) result(want string) any {
	v.t.Helper()
	reply := companionFrame[response](v.t, v.replies)
	raw, _ := json.Marshal(reply)
	if bytes.Contains(raw, []byte(v.files)) || bytes.Contains(raw, []byte(v.cache)) {
		v.t.Fatal("private path leaked")
	}
	if reply.Error != want {
		v.t.Fatalf("%s: got %q, want %q", reply.ID, reply.Error, want)
	}
	return reply.Result
}

func (v *tavernView) pick(kind string) (command, string) {
	v.t.Helper()
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("import.pick")
	var params map[string]string
	if cmd.Value == nil || json.Unmarshal([]byte(*cmd.Value), &params) != nil || len(params) != 2 || params["kind"] != kind || !regexp.MustCompile(`^dsh-import-[0-9]+$`).MatchString(params["dir"]) {
		v.t.Fatal("unexpected picker payload")
	}
	dir := filepath.Join(v.cache, params["dir"])
	if stat, err := os.Stat(dir); err != nil || !stat.IsDir() || stat.Mode().Perm()&0077 != 0 {
		v.t.Fatal("missing private staging directory")
	}
	return cmd, filepath.Join(dir, "input")
}

func (v *tavernView) stage(kind, name string, data []byte) string {
	v.t.Helper()
	cmd, path := v.pick(kind)
	if err := os.WriteFile(path, data, 0600); err != nil {
		v.t.Fatal(err)
	}
	v.answer(cmd, map[string]string{"name": name, "error": ""})
	return path
}

func removedInput(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("staged input was retained")
	}
}

func TestTavernRequiresNativeStorage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if !b.send(message(t, b, "TavernCreateCard", "Bird", "", "Hello")) || companionFrame[response](t, replies).Error != "tavern/storage" {
		t.Fatal("missing native storage must block the binding")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected desktop library")
	}
}

func TestTavernLegacyEventQueue(t *testing.T) {
	v := openTavern(t)
	v.start("TavernCreateCard", "Bird", "", "Hello")
	card := v.result("").(map[string]any)["id"].(string)
	v.start("TavernNewChat", card, "Player")
	chat := v.result("").(map[string]any)["id"].(string)
	v.start("TavernLegacyEventPrompts", card, chat)
	v.result("tavern/director-pack-prompts-unavailable")
	v.start("TavernAdoptLegacyEventPrompts", card, chat, "unreviewed")
	v.result("tavern/director-pack-prompts-unavailable")
}

func TestTavernNativeDocuments(t *testing.T) {
	v := openTavern(t)
	card := []byte(`{"name":"Bird","first_mes":"Hello"}`)
	v.start("TavernImportCard")
	path := v.stage("card", "Bird.json", card)
	id := v.result("").(map[string]any)["id"].(string)
	removedInput(t, path)
	if raw, err := os.ReadFile(filepath.Join(v.files, "tavern", id, "card")); err != nil || !bytes.Equal(card, raw) {
		t.Fatal("card not saved in private storage")
	}

	v.start("TavernImportChat", id)
	path = v.stage("chat", "story.jsonl", []byte("{}\n{\"name\":\"Bird\",\"mes\":\"chapter\"}\n"))
	chat := v.result("").(map[string]any)["id"].(string)
	removedInput(t, path)
	v.start("TavernSearch", id, chat, "chapter")
	if len(v.result("").([]any)) != 1 {
		t.Fatal("imported chat search")
	}

	v.start("TavernRecent", "CHAPTER")
	recent := v.result("").([]any)
	if len(recent) != 1 || recent[0].(map[string]any)["chatId"] != chat || recent[0].(map[string]any)["cardId"] != id {
		t.Fatal("recent chat not linked to imported card")
	}

	v.start("TavernImportBook")
	path = v.stage("book", "world.json", []byte(`{"name":"World","entries":{"1":{"key":["w"],"content":"world"}}}`))
	book := v.result("").(string)
	removedInput(t, path)
	v.start("TavernUseBook", id, chat, book, true)
	v.result("")

	v.start("TavernImportPreset")
	path = v.stage("preset", "Sample.dsh-preset.json", []byte(`{"prompts":[{"identifier":"main","content":"prompt"}]}`))
	if v.result("").(map[string]any)["name"] != "Sample" {
		t.Fatal("expected original preset name")
	}
	removedInput(t, path)

	v.start("TavernExportCard", id, true)
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("export.save")
	if cmd.Value == nil || *cmd.Value != "character.json" {
		t.Fatal("export filename")
	}
	path = filepath.Join(v.cache, "dsh-document-export", *cmd.Value)
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(card, data) {
		t.Fatal("original card export")
	}
	v.answer(cmd, "saved")
	if v.result("") != true {
		t.Fatal("export receipt")
	}
	removedInput(t, path)

	v.start("TavernChat", "MISSING", "MISSING")
	v.result("tavern/storage")
	v.start("TavernPreviewMigration", false)
	v.result("ohos/unsupported")
}

func TestTavernPickerFailures(t *testing.T) {
	v := openTavern(t)
	original := filepath.Join(v.files, "selected.json")
	if err := os.WriteFile(original, []byte(`{"name":"private"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, err, want string }{
		{"", "", ""}, {"", "share/dialog", "share/dialog"}, {"", "share/read", "share/read"}, {"", original, "share/dialog"},
		{"", "WORKSPACE_UPLOAD_TOO_LARGE", "share/dialog"},
		{original, "", "share/read"}, {"selected.json", "", "share/read"},
	} {
		v.start("TavernImportCard")
		cmd, path := v.pick("card")
		if err := os.Symlink(original, path); err != nil {
			t.Fatal(err)
		}
		v.answer(cmd, map[string]string{"name": tc.name, "error": tc.err})
		if v.result(tc.want) != nil {
			t.Fatal("unexpected import")
		}
		removedInput(t, path)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal("user file removed")
	}
	v.start("TavernShelf")
	if len(v.result("").([]any)) != 0 {
		t.Fatal("unexpected card")
	}
	for _, cancel := range []bool{true, false} {
		v.start("TavernImportCard")
		cmd, path := v.pick("card")
		if err := os.WriteFile(path, []byte(`{"name":"late"}`), 0600); err != nil {
			t.Fatal(err)
		}
		if cancel {
			if !v.send([]byte(`{"cancel":"TavernImportCard"}`)) {
				t.Fatal("cancel failed")
			}
			v.calls.Wait()
		} else {
			v.stop()
		}
		if v.complete(receipt(cmd, map[string]string{"name": "late.json", "error": ""})) {
			t.Fatal("accepted stale reply")
		}
		removedInput(t, path)
	}
	if _, err := os.Stat(filepath.Join(v.files, "tavern")); !os.IsNotExist(err) {
		t.Fatal("write after cancellation")
	}
}

func TestUploadPickerSizeLimit(t *testing.T) {
	v := openTavern(t)
	result := make(chan error, 1)
	go func() {
		_, _, _, err := v.pickTavern(t.Context(), "upload")
		result <- err
	}()
	cmd, path := v.pick("upload")
	v.answer(cmd, map[string]string{"error": "WORKSPACE_UPLOAD_TOO_LARGE"})
	if err := <-result; err == nil || err.Error() != "WORKSPACE_UPLOAD_TOO_LARGE" {
		t.Fatal("lost upload size error", err)
	}
	removedInput(t, path)
}

func TestTavernBackupRetention(t *testing.T) {
	v := openTavern(t)
	backup := tavernBackup(t)
	preview := func() (string, string) {
		v.start("TavernPreviewMigration", true)
		path := v.stage("backup", "backup.zip", backup)
		id := v.result("").(map[string]any)["id"].(string)
		if _, err := os.Stat(path); err != nil {
			t.Fatal("preview did not retain ZIP")
		}
		return id, path
	}
	id, first := preview()
	next, second := preview()
	removedInput(t, first)
	v.start("TavernConfirmMigrationBindings", id)
	v.result("tavern/migration-changed")
	v.start("TavernConfirmMigration", next)
	v.result("")
	removedInput(t, second)
	active, third := preview()
	v.start("TavernConfirmMigrationBindings", active)
	v.result("")
	removedInput(t, third)
	selected, fourth := preview()
	v.start("TavernConfirmMigrationWithHistory", active, false, true)
	v.result("tavern/migration-changed")
	v.start("TavernConfirmMigrationWithHistory", selected, false, true)
	v.result("")
	removedInput(t, fourth)
	v.start("TavernPreviewMigration", true)
	bad := v.stage("backup", "damaged.zip", []byte("broken"))
	v.result("tavern/invalid-backup")
	removedInput(t, bad)
	_, last := preview()
	v.stop()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(filepath.Dir(last)); os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("orphaned backup after close")
}

func tavernBackup(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tavern.sqlite3")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`PRAGMA user_version=1;
CREATE TABLE chats(id,character_id,title,selected_root_id,current_leaf_id,updated_at,metadata,settings,persona_id,preset_id);
CREATE TABLE nodes(id);`)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"format":"dshgo-tavern-backup","version":1,"createdAt":"2026-01-01T00:00:00Z","sqliteUserVersion":1,"directories":[],"files":[{"path":"tavern.sqlite3","size":%d,"sha256":"%x"}]}`, len(raw), sha256.Sum256(raw))
	var data bytes.Buffer
	out := zip.NewWriter(&data)
	for name, content := range map[string][]byte{"manifest.json": []byte(manifest), "data/": nil, "data/tavern.sqlite3": raw} {
		w, err := out.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestDeepSeekSelection(t *testing.T) {
	v := openTavern(t)
	export := func(title string) []byte {
		var raw bytes.Buffer
		w := zip.NewWriter(&raw)
		entry, err := w.Create("chat_sessions/a.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = fmt.Fprintf(entry, `{"title":%q,"messages":[{"id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"private content"}]}]}`, title); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		return raw.Bytes()
	}
	preview := func() (string, string, map[string]any) {
		v.start("TavernPreviewDeepSeek")
		path := v.stage("backup", "export.zip", export("Old port"))
		p := v.result("").(map[string]any)
		row := p["sessions"].([]any)[0].(map[string]any)
		payload, _ := json.Marshal(row)
		if row["title"] != "Old port" || row["id"] != "a" || bytes.Contains(payload, []byte("private content")) {
			t.Fatal("invalid preview")
		}
		return p["id"].(string), path, row
	}
	first, path, _ := preview()
	next, changed, _ := preview()
	removedInput(t, path)
	v.start("TavernDiscardDeepSeek", first)
	v.result("")
	if err := os.WriteFile(changed, export("New port"), 0600); err != nil {
		t.Fatal(err)
	}
	v.start("TavernImportDeepSeek", next, []string{"a"})
	v.result("tavern/migration-changed")
	removedInput(t, changed)
	id, path, _ := preview()
	v.start("TavernImportDeepSeek", id, []string{"unknown"})
	v.result("tavern/migration-changed")
	removedInput(t, path)
	v.start("TavernShelf")
	if len(v.result("").([]any)) != 0 {
		t.Fatal("unconfirmed chat published")
	}
	id, path, _ = preview()
	v.start("TavernImportDeepSeek", id, []string{"a"})
	row := v.result("").([]any)[0].(map[string]any)
	removedInput(t, path)
	v.start("TavernChat", row["cardId"], row["chatId"])
	chat := v.result("").(map[string]any)
	if chat["messages"].([]any)[0].(map[string]any)["content"] != "private content" {
		t.Fatal("missing imported message")
	}
	id, path, saved := preview()
	if saved["imported"].(map[string]any)["chatId"] != row["chatId"] {
		t.Fatal("missing duplicate")
	}
	v.start("TavernDiscardDeepSeek", id)
	v.result("")
	removedInput(t, path)
}
