package forum

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Part carries only inert formatting and text. Never send the raw HTML, href,
// src, or other server-supplied attributes across the WebView boundary.
type Part struct {
	Kind  string `json:"kind"`
	Depth int    `json:"depth"`
	Text  string `json:"text,omitempty"`
}

func parse(raw string) []Part {
	out := []Part{}
	if raw == "" {
		return out
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return out
	}
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		switch n.Type {
		case html.TextNode:
			out = append(out, Part{Kind: "text", Depth: depth, Text: n.Data})
			return
		case html.ElementNode:
			kind := n.Data
			switch kind {
			case "script", "style", "iframe", "svg", "math", "video", "audio", "object", "form", "noscript", "template", "canvas":
				return
			case "img":
				class := strings.Fields(attr(n, "class"))
				if slices.Contains(class, "avatar") {
					return
				}
				alt := attr(n, "alt")
				if slices.Contains(class, "emoji") {
					out = append(out, Part{Kind: "text", Depth: depth, Text: alt})
				} else {
					out = append(out, Part{Kind: "image", Depth: depth, Text: alt})
				}
				return
			case "aside":
				kind = "blockquote"
			case "p", "pre", "code", "em", "strong", "b", "i", "s", "sub", "sup", "kbd", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "table", "thead", "tbody", "tr", "th", "td", "details", "summary", "blockquote", "br", "hr", "div":
			default:
				kind = "" // Links and plugin-specific wrappers contribute their visible text only.
			}
			if kind != "" {
				out = append(out, Part{Kind: kind, Depth: depth})
				depth++
			}
		default:
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, depth)
		}
	}
	for _, n := range nodes {
		walk(n, 0)
	}
	return out
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func plain(raw string) string {
	var b strings.Builder
	for _, p := range parse(raw) {
		switch p.Kind {
		case "text":
			b.WriteString(p.Text)
		case "p", "br", "li", "div", "pre", "blockquote", "th", "td":
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
