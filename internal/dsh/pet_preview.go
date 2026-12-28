package dsh

import (
	"regexp"
	"strings"
)

var (
	previewHidden = regexp.MustCompile(`(?is)<dsh-note>.*?(?:</dsh-note>|$)|<!--.*?(?:-->|$)|<think>.*?(?:</think>|$)|\$\$.*?(?:\$\$|$)`)
	previewQuote  = regexp.MustCompile(`^(?:>\s*)+`)
	previewMark   = regexp.MustCompile(`^(?:(?:#{1,6}|[-*+]|[0-9]+[.)])\s+)+`)
	previewSkip   = regexp.MustCompile(`^(?:[-*_]\s*){3,}$|^\|.*\|$|^\[[^\]]+\]:\s*`)
	previewImage  = regexp.MustCompile(`!\[[^\]]*\](?:\((?:[^()]|\([^()]*\))*\)|\[[^\]]*\])`)
	previewLink   = regexp.MustCompile(`\[([^\]]+)\](?:\((?:[^()]|\([^()]*\))*\)|\[[^\]]*\])`)
	previewItalic = regexp.MustCompile(`(^|[^\w])_([^_]+)_($|[^\w])|\*([^*]+)\*`)
	previewBold   = strings.NewReplacer("**", "", "__", "", "~~", "")

	// The overlay is visible outside the app. Omit raw plugin data, markup,
	// file paths and credential assignments that have no safe public label.
	previewPrivate = regexp.MustCompile(`[{}\\]|</?[a-zA-Z!]|\[\s*"|\]\s*\(|://|(?:^|[^\pL\pN_.])/\S|(?:~|\.\.?)/|(?:^|[^\w.])/[\w.-]+/` +
		`|[\w.-]+/[\w.-]+(?:\.[a-zA-Z0-9]+|/[a-zA-Z_.-])` +
		`|(?i:(?:密码|口令|密钥|令牌|私钥|验证码|passphrase|api key|access key|private key)\s*[:：=])`)
)

// PetPreview returns only assistant prose. Inspect the whole visible text
// before clipping so a credential crossing the cut cannot expose its prefix.
func PetPreview(text string) string {
	text = previewHidden.ReplaceAllString(text, "")
	text = previewProse(text)
	text = previewImage.ReplaceAllString(text, "")
	text = previewLink.ReplaceAllString(text, "$1")
	text = strings.Join(strings.Fields(text), " ")
	// A key can contain "__", while "**token**:" is an assignment only
	// after emphasis is removed. Check both representations.
	if petSensitive.MatchString(text) {
		return ""
	}
	text = previewItalic.ReplaceAllString(previewBold.Replace(text), "$1$2$3$4")
	if petSensitive.MatchString(strings.ReplaceAll(text, "：", ":")) || previewPrivate.MatchString(text) {
		return ""
	}
	if runes := []rune(text); len(runes) > 120 {
		return string(runes[:119]) + "…"
	}
	return text
}

// Only a matching fence at least as long as the opener can end a plugin
// payload. An incomplete response can legitimately end inside a fence.
func previewProse(text string) string {
	var out strings.Builder
	var fence string
	var quoted bool
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		quote := strings.HasPrefix(line, ">")
		if quote {
			line = previewQuote.ReplaceAllString(line, "")
		}
		if fence != "" {
			if quote == quoted && strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		line = previewMark.ReplaceAllString(line, "")
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			quoted = quote
			continue
		}
		if line != "" && !strings.HasPrefix(raw, "    ") && !strings.HasPrefix(raw, "\t") && !previewSkip.MatchString(line) {
			out.WriteString(line)
			out.WriteByte(' ')
		}
	}

	// A multi-backtick span can itself contain shorter runs of backticks.
	text = out.String()
	out.Reset()
	var ticks int
	for {
		before, after, found := strings.Cut(text, "`")
		if ticks == 0 {
			out.WriteString(before)
		}
		if !found {
			return out.String()
		}
		text = strings.TrimLeft(after, "`")
		n := 1 + len(after) - len(text)
		if ticks == 0 {
			ticks = n
		} else if ticks == n {
			ticks = 0
		}
	}
}
