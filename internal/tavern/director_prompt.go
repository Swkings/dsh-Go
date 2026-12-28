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

func (row worldRow) directorReference() DirectorReference {
	if row.book.directorMemory {
		return DirectorReference{Kind: "memory", ID: row.uid}
	}
	return DirectorReference{Kind: "worldInfo", BookID: row.bookID, UID: row.uid}
}

// A file can carry the legacy memory source label. Only the private
// book created for this chat can authorize a memory reference.
func directorCounts(rows []worldRow) map[[2]string]int {
	counts := make(map[[2]string]int, len(rows))
	for _, row := range rows {
		if row.book.source != "memory" || row.book.directorMemory {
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
			Reference: row.directorReference(),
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
	m.prefetch = make(map[DirectorReference]bool, len(allowed))
	for _, ref := range output.Prefetch {
		if slices.Contains(allowed, ref) {
			m.prefetch[ref] = true
		}
	}
}
