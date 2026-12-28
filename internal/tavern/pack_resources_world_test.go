package tavern

import (
	"bytes"
	"fmt"
	"testing"
)

func TestPackWorldDoubleBOM(t *testing.T) {
	const manifest = `{"formatVersion":1,"packId":"sea","packVersion":"1","resources":[{"kind":"lorebook","localId":"book","path":"world.json","entries":[{"localId":"dock","pointer":"/entries/shore"}]}]}`
	const book = "\uFEFF\uFEFF" + `{"entries":{"shore":{"uid":7,"constant":true,"content":"DOUBLE-BOM-DOCK","sticky":2}}}`
	// Dart encodeGameplayPack/decodeGameplayPack frames the unmodified file.
	const digest = "5e9a20b8bdf662168bd9fc83cca7eb340c208d53c768f09036a9680ea832b6a2"
	raw := packCodecZIP(t, packCodecFile{packRoot, manifest}, packCodecFile{"world.json", book})
	for _, path := range []string{"import", "migration"} {
		t.Run(path, func(t *testing.T) {
			ctx := t.Context()
			l, card, chat := directorLibrary(t, `{"name":"Captain"}`, "")
			if path == "import" {
				if _, err := l.ImportPack(ctx, raw); err != nil {
					t.Fatal(err)
				}
			} else {
				source := legacyV5(t)
				fixtureSQL(t, source, packSchema+fmt.Sprintf(`
					INSERT INTO gameplay_packs VALUES('installed','sea');
					INSERT INTO gameplay_pack_versions VALUES
						('installed','1','%s','%s',X'%x','{}',1,0)`, manifest, digest, raw))
				preview, err := l.Preview(ctx, source)
				if err != nil || preview.Packs != 1 {
					t.Fatal("old catalog rejected", err)
				}
				if err := l.Confirm(ctx, preview.ID); err != nil {
					t.Fatal(err)
				}
			}
			packs, err := l.Packs(false)
			if err != nil || len(packs) != 1 || packs[0].Digest != digest {
				t.Fatal("original content identity changed", err)
			}
			addBound(t, l, PackTarget{Kind: "global"}, packs[0])
			model, requests := promptModel(t)
			if _, err := l.Generate(ctx, card, chat, "hello", model, Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(encoded(<-requests), []byte("DOUBLE-BOM-DOCK")) {
				t.Fatal("bound lorebook not used")
			}
			if data, _, err := l.PackResource(packs[0].Ref, "book"); err != nil || string(data) != book {
				t.Fatal("original BOM bytes changed", err)
			}
			if data, err := l.ExportPack(packs[0].Ref); err != nil || !bytes.Equal(data, raw) {
				t.Fatal("original archive changed", err)
			}
		})
	}
}
