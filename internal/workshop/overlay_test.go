package workshop

import (
	"bytes"
	"encoding/json"
	"image/png"
	"testing"
)

func TestOverlaySelection(t *testing.T) {
	l, dir := testLibrary(t)
	entries := run(t, l, dir, object{"action": "library"})["entries"].([]Entry)
	if _, _, err := l.OverlayAnimation(dir, "idle", 86, false); err != missing {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Kind != "pet" {
			continue
		}
		cmd := object{"action": "apply", "kind": "pet", "id": entry.ID, "sha256": entry.SHA}
		run(t, l, dir, cmd)
		for _, mood := range []string{"idle", "working", "thinking", "notification", "attention", "error"} {
			data, sheet, err := l.OverlayAnimation(dir, mood, 86, true)
			if err != nil {
				t.Fatal(entry.ID, err)
			}
			var a object
			if json.Unmarshal(data, &a) != nil || a["sheet"] != nil || a["source"] != nil || a["mood"] != mood || a["paused"] != true || a["size"] != float64(86) || len(list(a["frames"])) == 0 {
				t.Fatal(entry.ID, mood, string(data))
			}
			image, err := png.DecodeConfig(bytes.NewReader(sheet))
			if err != nil || image.Width < int(num(a["frameW"])*num(a["cols"])) || image.Height < int(num(a["frameH"])) {
				t.Fatal(entry.ID, mood, image, err)
			}
		}
		cmd["id"] = ""
		run(t, l, dir, cmd)
		if _, _, err := l.OverlayAnimation(dir, "idle", 60, false); err != missing {
			t.Fatal(err)
		}
	}
}

func TestOverlayWorkingTier(t *testing.T) {
	p := pack{manifest: object{"states": object{"idle": []any{"rest"}, "working": []any{"regular"}}, "tiers": object{"working": []any{object{"min": float64(1), "anim": "one"}}}, "animations": object{"one": object{"sheet": "tier"}, "rest": object{"sheet": "idle"}}}}
	if p.overlayMood("working")["sheet"] != "tier" || p.overlayMood("notification")["sheet"] != "idle" {
		t.Fatal("tier or idle fallback")
	}
}
