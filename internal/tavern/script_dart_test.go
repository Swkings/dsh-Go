package tavern

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// The Dart store splits buttons and owner data from the tree. Compare the
// actual export on both sides, not just the shape of our settings projection.
func TestDartScriptLibrary(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	roundTrip := func(name string, raw []byte) ([]byte, any) {
		t.Helper()
		db := filepath.Join(dir, name)
		input, output := db+".json", db+"-export.json"
		if err := os.WriteFile(input, raw, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_script_library.dart", db, input, output)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
		if err := cmd.Run(); err != nil {
			t.Fatal("Dart script library", name, err)
		}
		settings, err := os.ReadFile(filepath.Join(db, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(output)
		var exported any
		if err != nil || json.Unmarshal(data, &exported) != nil {
			t.Fatal("invalid Dart export", err)
		}
		return settings, exported
	}
	source, want := roundTrip("old", []byte(`[{"type":"folder","name":"工具","id":"folder","children":[
	  {"type":"script","id":"book","enabled":true,"content":"// local","data":{"score":7},
	   "button":{"enabled":true,"buttons":[{"name":"登船","visible":true,"unknown":2}]}}]}]`))
	l := Library{dir: filepath.Join(dir, "go")}
	if _, err := l.ImportGlobalScripts(source); err != nil {
		t.Fatal(err)
	}
	raw, err := l.ExportGlobalScripts("")
	var got any
	if err != nil || json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("Dart and Go exports differ", err)
	}
	_, back := roundTrip("reopen", raw)
	if !reflect.DeepEqual(back, want) {
		t.Fatal("Dart could not round-trip Go export")
	}
}
