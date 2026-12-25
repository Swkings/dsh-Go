package dsh

import (
	"slices"
	"strconv"
	"strings"
)

type editBlock struct {
	before, after []string
}

func editTextBlock(before any, after string) editBlock {
	b := editBlock{after: strings.Split(after, "\n")}
	if old, ok := before.(string); ok {
		b.before = strings.Split(old, "\n")
	}
	return b
}

func changeBlocks(name, editor string, args, meta object) []editBlock {
	var blocks []editBlock
	for _, raw := range list(meta["diffs"]) {
		row := obj(raw)
		if text, ok := row["newText"].(string); ok {
			blocks = append(blocks, editTextBlock(row["oldText"], text))
		}
	}
	if len(blocks) > 0 {
		return blocks
	}
	var oldKey, newKey string
	switch {
	case name == "edit":
		oldKey, newKey = "old_string", "new_string"
	case editor == "str_replace":
		oldKey, newKey = "old_str", "new_str"
	default:
		return nil
	}
	old, from := args[oldKey].(string)
	next, to := args[newKey].(string)
	if !from || !to {
		return nil
	}
	return []editBlock{editTextBlock(old, next)}
}

func contentLines(content string) []string {
	return strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

func addedLines(text string) []string {
	if text == "" {
		return []string{}
	}
	lines := contentLines(text)
	for i, line := range lines {
		lines[i] = "+" + line
	}
	return lines
}

// Match the viewer's LCS tie break (deletions first). Above 400² cells
// replace the whole block without allocating a quadratic table.
func (b editBlock) lines() []string {
	a, z := b.before, b.after
	if len(a) == 1 && a[0] == "" {
		a = nil
	}
	if len(z) == 1 && z[0] == "" {
		z = nil
	}
	out := make([]string, 0, len(a)+len(z))
	i, j := 0, 0
	if len(z) > 0 && len(a) > 0 && len(a) <= 400*400/len(z) {
		width := len(z) + 1
		dp := make([]int, (len(a)+1)*width)
		for x := len(a) - 1; x >= 0; x-- {
			for y := len(z) - 1; y >= 0; y-- {
				at := x*width + y
				if a[x] == z[y] {
					dp[at] = dp[at+width+1] + 1
				} else {
					dp[at] = max(dp[at+width], dp[at+1])
				}
			}
		}
		for i < len(a) && j < len(z) {
			at := i*width + j
			switch {
			case a[i] == z[j]:
				out = append(out, " "+a[i])
				i++
				j++
			case dp[at+width] >= dp[at+1]:
				out = append(out, "-"+a[i])
				i++
			default:
				out = append(out, "+"+z[j])
				j++
			}
		}
	}
	for _, line := range a[i:] {
		out = append(out, "-"+line)
	}
	for _, line := range z[j:] {
		out = append(out, "+"+line)
	}
	return out
}

type fileWindow struct {
	start int64
	lines []string
}

func readWindow(meta object, text string) *fileWindow {
	window := &fileWindow{}
	for _, item := range list(meta["lines"]) {
		row := obj(item)
		n, ok := integer(row["number"])
		line, valid := row["text"].(string)
		if !ok || !valid || n < 1 {
			continue
		}
		if len(window.lines) == 0 {
			window.start = n
		}
		if window.start+int64(len(window.lines)) != n {
			break
		}
		window.lines = append(window.lines, line)
	}
	if len(window.lines) > 0 {
		return window
	}
	for line := range strings.SplitSeq(text, "\n") {
		prefix, body, found := strings.Cut(line, ":")
		n, err := strconv.ParseInt(prefix, 10, 64)
		if !found || err != nil || n < 1 {
			if len(window.lines) > 0 {
				break
			}
			continue
		}
		if len(window.lines) == 0 {
			window.start = n
		}
		if window.start+int64(len(window.lines)) != n {
			break
		}
		window.lines = append(window.lines, strings.TrimPrefix(body, " "))
	}
	if len(window.lines) == 0 {
		return nil
	}
	return window
}

// Host metadata has no line numbers. A repeated block or a partial window
// cannot establish a location, so leave the corresponding starts unset.
func (w *fileWindow) find(lines []string, from int) int {
	if w == nil || len(lines) == 0 {
		return -1
	}
	found := -1
	for i := from; i+len(lines) <= len(w.lines); i++ {
		if slices.Equal(w.lines[i:i+len(lines)], lines) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func (w *fileWindow) insert(start int64, text string) bool {
	if w == nil || start < w.start || start-w.start > int64(len(w.lines)) {
		return false
	}
	w.lines = slices.Insert(w.lines, int(start-w.start), contentLines(text)...)
	return true
}

func (w *fileWindow) place(blocks []editBlock) ([]DiffHunk, bool) {
	hunks := make([]DiffHunk, len(blocks))
	var delta int64
	tracked := w != nil
	for i, b := range blocks {
		h := &hunks[i]
		h.Lines = b.lines()
		if !tracked {
			continue
		}
		at := w.find(b.before, 0)
		if at < 0 {
			tracked = false
			continue
		}
		w.lines = slices.Replace(w.lines, at, at+len(b.before), b.after...)
		h.NewStart = w.start + int64(at)
		h.OldStart = h.NewStart - delta
		delta += int64(len(b.after) - len(b.before))
	}
	return hunks, tracked
}

// A whole-file write provides an independent after image. Use it only when
// every new block has an unambiguous location in file order.
func (w *fileWindow) placeAfter(blocks []editBlock, hunks []DiffHunk) {
	placed := slices.Clone(hunks)
	var from int
	var delta int64
	for i, b := range blocks {
		at := w.find(b.after, from)
		if at < 0 {
			return
		}
		placed[i].NewStart = w.start + int64(at)
		placed[i].OldStart = placed[i].NewStart - delta
		from = at + len(b.after)
		delta += int64(len(b.after) - len(b.before))
	}
	copy(hunks, placed)
}
