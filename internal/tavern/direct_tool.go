package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type DirectOutput struct {
	Notes       string               `json:"notes"`
	Beat        string               `json:"beat"`
	Prefetch    []DirectorReference  `json:"prefetch"`
	Suggestions []DirectorSuggestion `json:"suggestions"`
	Events      []DirectorEvent      `json:"events"`
}

type DirectorReference struct {
	Kind   string `json:"kind"`
	BookID string `json:"bookId,omitempty"`
	UID    string `json:"uid,omitempty"`
	ID     string `json:"id,omitempty"`
}

type DirectorSuggestion struct {
	Text string `json:"text"`
	Risk string `json:"risk"`
}

type DirectorEvent struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

var errInvalidDirectOutput = errors.New("tavern/invalid-director-output")

// Match the original jsonEncode byte budgets. Escaped backslashes must survive
// even if the literal text following them happens to spell a line separator.
var directEscapes = strings.NewReplacer(`\\`, `\\`, `\u2028`, "\u2028", `\u2029`, "\u2029")

func directJSON(value any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return "", err
	}
	return directEscapes.Replace(strings.TrimSuffix(b.String(), "\n")), nil
}

// The schema is closed and case-sensitive. Struct decoding alone would allow
// null strings, folded keys and extra fields in a reference union.
func parseDirectOutput(raw []byte, persona string) (*DirectOutput, error) {
	var v map[string]any
	if !utf8.Valid(raw) || json.Unmarshal(raw, &v) != nil || len(v) != 5 {
		return nil, errInvalidDirectOutput
	}
	notes, nOK := v["notes"].(string)
	beat, bOK := v["beat"].(string)
	refs, rOK := v["prefetch"].([]any)
	suggestions, sOK := v["suggestions"].([]any)
	events, eOK := v["events"].([]any)
	if !nOK || len(notes) > 64*1024 || !bOK || len(beat) > 16*1024 ||
		!rOK || len(refs) > 64 || !sOK || len(suggestions) != 3 || !eOK || len(events) > 32 {
		return nil, errInvalidDirectOutput
	}
	out := &DirectOutput{Notes: notes, Beat: beat, Prefetch: make([]DirectorReference, len(refs)), Suggestions: make([]DirectorSuggestion, 3), Events: make([]DirectorEvent, len(events))}
	for i, value := range refs {
		row, _ := value.(map[string]any)
		kind, _ := row["kind"].(string)
		ref := DirectorReference{Kind: kind}
		switch kind {
		case "worldInfo":
			ref.BookID, _ = row["bookId"].(string)
			ref.UID, _ = row["uid"].(string)
			if len(row) != 3 || ref.BookID == "" || len(ref.BookID) > 1024 || ref.UID == "" || len(ref.UID) > 1024 {
				return nil, errInvalidDirectOutput
			}
		case "memory":
			ref.ID, _ = row["id"].(string)
			if len(row) != 2 || ref.ID == "" || len(ref.ID) > 1024 {
				return nil, errInvalidDirectOutput
			}
		default:
			return nil, errInvalidDirectOutput
		}
		out.Prefetch[i] = ref
	}
	for i, value := range suggestions {
		row, _ := value.(map[string]any)
		text, _ := row["text"].(string)
		risk, ok := row["risk"].(string)
		if len(row) != 2 || text == "" || len(text) > 4*1024 || !ok || len(risk) > 1024 {
			return nil, errInvalidDirectOutput
		}
		out.Suggestions[i] = DirectorSuggestion{Text: text, Risk: risk}
	}
	for i, value := range events {
		row, _ := value.(map[string]any)
		name, _ := row["name"].(string)
		data, ok := row["data"].(string)
		if len(row) != 2 || name == "" || len(name) > 1024 || !ok || len(data) > 16*1024 {
			return nil, errInvalidDirectOutput
		}
		out.Events[i] = DirectorEvent{Name: name, Data: data}
	}
	compact, _ := directJSON(out)
	if len(compact) > 256*1024 {
		return nil, errInvalidDirectOutput
	}
	out.Beat = sanitizeDirectorBeat(beat, persona)
	return out, nil
}

func directorSpace(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }

func directorAction(rest string) bool {
	first, _ := utf8.DecodeRuneInString(rest)
	if directorSpace(first) || first == ':' || first == '：' {
		return true
	}
	for _, verb := range []string{"转身", "点头", "摇头", "决定", "回答", "选择", "同意", "拒绝", "走", "说", "拿", "问", "推", "冲", "握"} {
		if strings.HasPrefix(rest, verb) {
			return true
		}
	}
	return false
}

// Only a literal sentence-initial action is removed. Punctuation inside a
// persona name cannot split the sentence, and indentation belongs to the text.
func sanitizeDirectorBeat(beat, persona string) string {
	if beat == "" || strings.TrimFunc(persona, directorSpace) == "" {
		return beat
	}
	const newline = "\r\n\u2028\u2029"
	const punctuation = ".!?。！？"
	var out strings.Builder
	for beat != "" {
		content := beat
		if !strings.HasPrefix(content, persona) {
			content = strings.TrimLeftFunc(content, func(r rune) bool { return directorSpace(r) && !strings.ContainsRune(newline, r) })
		}
		tail, named := strings.CutPrefix(content, persona)
		rest := ""
		if pos := strings.IndexAny(tail, newline+punctuation); pos >= 0 {
			rest = strings.TrimLeft(tail[pos:], punctuation)
		}
		if named && directorAction(tail) {
			out.WriteString(beat[:len(beat)-len(content)])
		} else {
			out.WriteString(beat[:len(beat)-len(rest)])
		}
		if strings.HasPrefix(rest, "\r\n") {
			out.WriteString("\r\n")
			rest = rest[2:]
		} else if r, size := utf8.DecodeRuneInString(rest); strings.ContainsRune(newline, r) {
			out.WriteRune(r)
			rest = rest[size:]
		}
		beat = rest
	}
	return out.String()
}
