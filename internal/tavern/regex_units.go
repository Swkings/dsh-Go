package tavern

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

type regexPattern struct {
	*regexp.Regexp
	units, crlf bool
}

var captureName = regexp.MustCompile(`^[$_\p{L}][$_\p{L}\p{M}\p{Nd}]*$`)

// A non-Unicode JS regexp advances by UTF-16 code unit. Map both halves of
// every supplementary rune to separate valid runes outside the BMP for RE2.
func codeUnits(text string) string {
	i := strings.IndexFunc(text, func(r rune) bool { return r > 0xffff })
	if i < 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text[:i])
	for _, r := range text[i:] {
		if r <= 0xffff {
			b.WriteRune(r)
		} else {
			hi, lo := utf16.EncodeRune(r)
			b.WriteRune(hi + 0x10000)
			b.WriteRune(lo + 0x10000)
		}
	}
	return b.String()
}

func joinUnits(text string) string {
	i := strings.IndexFunc(text, func(r rune) bool { return r > 0xffff })
	if i < 0 {
		return text
	}
	var u []uint16
	for _, r := range text[i:] {
		u = append(u, uint16(r))
	}
	return text[:i] + string(utf16.Decode(u))
}
