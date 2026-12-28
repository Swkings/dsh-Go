package tavern

import "errors"

var errPackBookIdentity = errors.New("tavern/pack-book-identity")

// Legacy links can repeat a book. A bound ID must be exclusive before the
// scanner deduplicates books and associates timers by book and entry ID.
func mergePackBooks(legacy, bound []worldBook) ([]worldBook, error) {
	if len(bound) == 0 {
		return legacy, nil
	}
	seen := make(map[string]bool, len(legacy)+len(bound))
	for _, book := range legacy {
		seen[book.id] = true
	}
	for _, book := range bound {
		if seen[book.id] {
			return nil, errPackBookIdentity
		}
		seen[book.id] = true
	}
	return append(legacy, bound...), nil
}
