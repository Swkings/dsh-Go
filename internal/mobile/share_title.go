package mobile

import (
	"net/url"
	"strings"
	"unicode"
)

// A share subject belongs only to a bare web link. Providers also use this
// field for filenames and generic app names, which aren't part of the draft.
func ComposeSharedText(body, title string) string {
	text, title := strings.TrimSpace(body), strings.TrimSpace(title)
	if title != "" && !strings.Contains(text, title) && !strings.ContainsFunc(text, unicode.IsSpace) {
		if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
			return title + "\n" + text
		}
	}
	return text
}
