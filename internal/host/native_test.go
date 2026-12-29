package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestHostManagedPanels(t *testing.T) {
	path, err := filepath.Abs("../../examples/plugins/dsh-go-example-usage/lib/index.js")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "usage.json")
	raw, err := json.Marshal([]map[string]any{{"insert": []map[string]any{
		{"id": "usage", "name": path, "config": map[string]any{"ledgerPath": nil}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(patch, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, session := managedWebOverlay(t, patch, "/dsh-go/v1/", "contributions", "views/dsh-go-example-usage/usage")
	list, err := session.ReadNativePanels(ctx, "en")
	if err != nil || len(list.Items) != 1 || list.Items[0].Package != "dsh-go-example-usage" {
		t.Fatal("isolated managed host did not publish its panel", err)
	}
	page, err := session.ReadNativePanel(ctx, "en", list.Items[0].Revision)
	if err != nil || len(page.View) == 0 {
		t.Fatal("missing usage view", err)
	}
	if page.CopyAction != nil {
		t.Fatal("managed bridge exposed an action without invoke support")
	}
}
