package tavern

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func cardFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../packages/dsh_tavern/test/fixtures/card-" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assets(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range reader.File {
		if entry.Name == "card.json" {
			continue
		}
		r, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestCardRoundTrip(t *testing.T) {
	for _, name := range []string{"v1.json", "v2.json", "v3.json", "both.png", "assets.charx"} {
		t.Run(name, func(t *testing.T) {
			source := cardFixture(t, name)
			lib := Library{dir: t.TempDir()}
			c, err := lib.Import(source)
			if err != nil {
				t.Fatal(err)
			}
			c.Name = "Edited"
			c.Alternates = []string{"Alternative {{user}}"}
			if err := lib.UpdateCard(c); err != nil {
				t.Fatal(err)
			}
			if raw, _, err := lib.ExportCard(c.ID, true); err != nil || !bytes.Equal(raw, source) {
				t.Fatal("original changed", err)
			}
			updated, ext, err := lib.ExportCard(c.ID, false)
			if err != nil || !strings.HasSuffix(name, "."+ext) {
				t.Fatal("format", ext, err)
			}
			if ext == "charx" && !reflect.DeepEqual(assets(t, source), assets(t, updated)) {
				t.Fatal("archive resources changed")
			}
			if ext == "png" {
				if _, err := png.Decode(bytes.NewReader(updated)); err != nil {
					t.Fatal("PNG damaged", err)
				}
			}
			originalData, _ := cardJSON(source)
			data, _ := cardJSON(updated)
			var before, after map[string]any
			if json.Unmarshal(originalData, &before) != nil || json.Unmarshal(data, &after) != nil {
				t.Fatal("corrupt JSON")
			}
			for k, v := range before {
				if strings.HasPrefix(k, "unknown") && !reflect.DeepEqual(after[k], v) {
					t.Fatal("root extension lost")
				}
			}
			if payload, ok := before["data"].(map[string]any); ok && !reflect.DeepEqual(payload["extensions"], after["data"].(map[string]any)["extensions"]) {
				t.Fatal("nested author extensions lost")
			}
			reloaded, err := lib.Import(updated)
			if err != nil || reloaded.Name != "Edited" {
				t.Fatal("edited card not portable", err)
			}
			chat, err := lib.New(c.ID, "User", "")
			if err != nil || len(chat.Branches) == 0 || len(chat.Branches[0].Choices) != 2 ||
				chat.Branches[0].Choices[1].Preview != "Alternative User" {
				t.Fatal("missing alternate greeting", err)
			}
		})
	}
}

func TestRejectUnsafeArchives(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	for _, name := range []string{"duplicate.charx", "backslash-path.charx"} {
		if _, err := lib.Import(cardFixture(t, name)); err == nil {
			t.Fatal("unsafe archive", name)
		}
	}
}
