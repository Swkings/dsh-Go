package dsh

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// The shipped web profile disables its SQLite index. Exercise the same imported
// history with an in-memory FTS index, without changing that profile on disk.
func TestSearchEngineArchiveIndexed(t *testing.T) {
	patch := filepath.Join(t.TempDir(), "fts.yml")
	if err := os.WriteFile(patch, []byte("- id: session-query-sqlite\n  config:\n    openAt: first-search\n    path: ':memory:'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	checkImportedArchive(t, base, token, true)
}

func verifyArchiveSearch(t *testing.T, ctx context.Context, c *Client, id string, indexed bool) {
	t.Helper()
	if indexed {
		phrase, err := c.indexedSearch(ctx, "项目审批检查")
		if err != nil || len(phrase.Items) != 1 || phrase.Items[0].SessionID != id {
			t.Fatal("FTS phrase missing", err)
		}
		fragment, err := c.indexedSearch(ctx, "审批")
		if err != nil || len(fragment.Items) != 0 {
			t.Fatal("expected token boundary miss for Han substring", err)
		}
	}
	for _, term := range []string{"审批", "验证", "Hello"} {
		page, err := c.SearchSessions(ctx, term)
		if err != nil || len(page.Items) != 1 || page.Items[0].SessionID != id || !strings.Contains(page.Items[0].Snippet, term) {
			t.Fatal("missing imported content hit", term, err)
		}
		if page.HasMore || (!indexed && !page.Partial) {
			t.Fatal("incorrect search coverage")
		}
	}
	c.mu.Lock()
	disabled := c.search.disabled
	c.mu.Unlock()
	if indexed == disabled {
		t.Fatal("unexpected index availability")
	}
}
