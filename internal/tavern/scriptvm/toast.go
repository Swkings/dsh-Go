package scriptvm

import (
	"strings"
	"unicode"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"golang.org/x/net/html"
)

type toast struct {
	Level, Title, Message string
	Cleared               bool
}

// The canvas has one notice slot. Empty HTML never occupies it and clearing
// the current notice does not bring back the one it replaced.
func lastToast(notices []toast) (string, error) {
	for i := len(notices) - 1; i >= 0; i-- {
		n := notices[i]
		switch n.Level {
		case "info", "success", "warning", "error":
		default:
			return "", errFailed
		}
		title, err := toastText(n.Title)
		if err != nil {
			return "", err
		}
		message, err := toastText(n.Message)
		if err != nil {
			return "", err
		}
		if title == "" && message == "" {
			continue
		}
		if n.Cleared {
			return "", nil
		}
		prefix := "[toastr." + n.Level + "] "
		// A label and a credential can span both fields. Check before clipping.
		if privacy.Sensitive(title + "\n" + message) {
			return prefix + "••••••", nil
		}
		text := clipToast(title, 60) + "\n" + clipToast(message, 300)
		return prefix + strings.TrimSpace(text), nil
	}
	return "", nil
}

// Match the canvas DOMParser text projection offline. Only script echoes
// reach the receipt, never elements, attributes, or privileged host notices.
func toastText(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "", errFailed
	}
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "style", "template", "noscript":
			return
		case "br", "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
			text.WriteByte(' ')
			defer text.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "body" {
			visit(n)
			break
		}
	}
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text.String())
	return strings.Join(strings.Fields(plain), " "), nil
}

func clipToast(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}
