package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func TestPackCatalogProjection(t *testing.T) {
	v := PackVersion{
		ExternalPackID: "demo", ManifestRaw: "private",
		Manifest: storyObject{"name": "   ", "dshgo": "private", "resources": []any{storyObject{"kind": "asset", "path": "image", "localId": "x"}}},
		Inspection: storyObject{"dshgo": storyObject{"issues": []any{storyObject{"code": "story_shape", "message": "private"}}},
			"resources": []any{storyObject{"localId": "x", "regexDiagnostics": []any{
				storyObject{"status": "compatible", "code": "ok"}, storyObject{"status": "incompatible", "code": "bad", "message": "private"},
			}, "reports": []any{storyObject{"report": storyObject{"findings": []any{storyObject{"code": "review", "message": "private"}}}}}}}},
	}
	v.describe()
	if v.Name != "demo" || !slices.Equal(v.Issues, []string{"story_shape"}) || len(v.Resources) != 1 ||
		!slices.Equal(v.Resources[0].Issues, []string{"review", "bad"}) || bytes.Contains(encoded(v), []byte("private")) {
		t.Fatal("incorrect catalog projection")
	}
}
