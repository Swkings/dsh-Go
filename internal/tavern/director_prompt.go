package tavern

import (
	"encoding/json"
	"slices"
)

type directorCatalogEntry struct {
	Reference DirectorReference `json:"reference"`
	Title     string            `json:"title"`
	BookTitle string            `json:"bookTitle"`
	Disabled  bool              `json:"disabled"`
}

// Recheck physical identities on every request. A previously unique UID
// may now be ambiguous, or belong to an unsupported memory source.
func directorCounts(rows []worldRow) map[[2]string]int {
	counts := make(map[[2]string]int, len(rows))
	for _, row := range rows {
		if row.book.source != "memory" {
			counts[row.identity()]++
		}
	}
	return counts
}

func directorCatalog(books []worldBook, strategy int) []directorCatalogEntry {
	rows := worldExecutionEntries(books, strategy)
	counts := directorCounts(rows)
	catalog := make([]directorCatalogEntry, 0, min(512, len(rows)))
	for _, row := range rows {
		if counts[row.identity()] != 1 {
			continue
		}
		var title string
		json.Unmarshal(row.raw.values["comment"], &title)
		catalog = append(catalog, directorCatalogEntry{
			Reference: DirectorReference{Kind: "worldInfo", BookID: row.bookID, UID: row.uid},
			Title:     title, BookTitle: row.book.Name, Disabled: row.Disable,
		})
		if len(catalog) == 512 {
			break
		}
	}
	return catalog
}

// Retain only references the helper requested from its actual catalog.
// A guessed UID must not become authorized when books are later rebound.
func directorAllowed(output *DirectOutput, catalog []directorCatalogEntry) []DirectorReference {
	var allowed []DirectorReference
	for _, row := range catalog {
		if slices.Contains(output.Prefetch, row.Reference) {
			allowed = append(allowed, row.Reference)
		}
	}
	return allowed
}

func (m *macroContext) applyDirector(output *DirectOutput, allowed []DirectorReference) {
	m.beat = trimWorldSpace(output.Beat)
	m.prefetch = make(map[[2]string]bool, len(allowed))
	for _, ref := range output.Prefetch {
		if ref.Kind == "worldInfo" && ref.ID == "" && slices.Contains(allowed, ref) {
			m.prefetch[[2]string{ref.BookID, ref.UID}] = true
		}
	}
}
