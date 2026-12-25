package tavern

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Recent struct {
	CardID    string `json:"cardId"`
	ChatID    string `json:"chatId"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Preview   string `json:"preview"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Only the original .jsonl publishes a chat. Its tree, when present, owns
// the modification time. Sort before opening any cards or reading histories.
func recentChats(ctx context.Context, root string) ([]Recent, error) {
	cards, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errShelfStorage
	}
	var chats []Recent
	for _, card := range cards {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !card.IsDir() || !idPattern.MatchString(card.Name()) {
			continue
		}
		dir := filepath.Join(root, card.Name())
		files, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, errShelfStorage
		}
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			id, ok := strings.CutSuffix(file.Name(), ".jsonl")
			if !ok || !idPattern.MatchString(id) || !file.Type().IsRegular() {
				continue
			}
			info, err := os.Stat(filepath.Join(dir, id+".tree"))
			if errors.Is(err, os.ErrNotExist) {
				info, err = file.Info()
			}
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, errShelfStorage
			}
			chats = append(chats, Recent{CardID: card.Name(), ChatID: id, UpdatedAt: info.ModTime().UnixMilli()})
		}
	}
	slices.SortFunc(chats, func(a, b Recent) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), strings.Compare(a.ChatID, b.ChatID), strings.Compare(a.CardID, b.CardID))
	})
	return chats, nil
}

func (l *Library) Recent(ctx context.Context, query string) ([]Recent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	chats, err := recentChats(ctx, root)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(trimWorldSpace(query))
	matches := func(s string) bool { return strings.Contains(strings.ToLower(s), needle) }
	names := map[string]string{}
	out := []Recent{}
	for _, chat := range chats {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, ok := names[chat.CardID]
		if !ok {
			// Read the current container under the editor's lock; parsing it
			// and streaming histories need not stall writes to unrelated chats.
			l.mu.Lock()
			raw, err := l.currentCard(filepath.Join(root, chat.CardID))
			l.mu.Unlock()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			card, err := decodeCard(chat.CardID, raw)
			if err != nil {
				return nil, err
			}
			name = card.Name
			names[chat.CardID] = name
		}
		chat.Name = name
		err := chat.read(ctx, filepath.Join(root, chat.CardID, chat.ChatID))
		if errors.Is(err, os.ErrNotExist) {
			continue // Deleted since the directory scan.
		}
		if err != nil {
			return nil, err
		}
		chat.Preview = recentPlain(chat.Preview)
		if needle != "" && !matches(name) && !matches(chat.Name) && !matches(chat.Title) && !matches(chat.Preview) {
			continue
		}
		// Search the whole line but retain at most the four-line card's text.
		chat.Preview = strings.Clone(deepSeekExcerpt(chat.Preview, 4*300, ""))
		out = append(out, chat)
		if needle == "" && len(out) == 8 {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Both formats are streamed. ST's mes already holds the selected swipe.
// In a tree each chosen child follows its parent on disk, so we never
// need to load siblings, expand macros or construct a rendered chat.
func (c *Recent) read(ctx context.Context, path string) error {
	file, err := os.Open(path + ".tree")
	branched := !errors.Is(err, os.ErrNotExist)
	if !branched {
		file, err = os.Open(path + ".jsonl")
	}
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	if prefix, _ := reader.Peek(3); string(prefix) == "\xef\xbb\xbf" {
		reader.Discard(3)
	}
	d := json.NewDecoder(reader)
	var skipped, last json.RawMessage
	var header node
	if branched {
		if token, err := d.Token(); err != nil || token != json.Delim('[') || d.Decode(&header) != nil {
			return errNode
		}
		if header.Deleted || header.Row == nil || header.Parent < 0 || header.Next < 0 {
			return errNode
		}
		c.Title = header.Title
		if header.Group != nil {
			c.Name = header.Group.Title
		}
	} else if d.Decode(&skipped) != nil {
		return errNode
	}
	parent, next := 0, header.Next
	for i := 1; !branched || next != 0; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var n node
		if branched {
			if i < next {
				if d.Decode(&skipped) != nil {
					return errNode
				}
				continue
			}
			if d.Decode(&n) != nil || n.Parent != parent || n.Deleted || n.Next != 0 && n.Next <= i {
				return errNode
			}
			parent, next = i, n.Next
		} else if err := d.Decode(&n.Row); err == io.EOF {
			break
		} else if err != nil {
			return errNode
		}
		if n.Row == nil {
			return errNode
		}
		if !n.visible() {
			continue
		}
		n.bindPortable(false)
		if n.visible() {
			last = n.Row["mes"]
		}
	}
	if last != nil && json.Unmarshal(last, &c.Preview) != nil {
		return errNode
	}
	return nil
}

var (
	recentScript   = regexp.MustCompile(`(?is)<(?:script|style)\b[^>]*>.*?</(?:script|style)>`)
	recentTags     = regexp.MustCompile(`<[^>]*>`)
	recentLink     = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	recentBullet   = regexp.MustCompile(`(?m)^\s{0,3}(?:#{1,6}\s+|>\s*|[-*+]\s+)`)
	recentMarkup   = strings.NewReplacer("*", "", "_", "", "`", "", "~", "", "#", "", ">", "")
	recentEntities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", "\"", "&#39;", "'", "&nbsp;", " ", "&amp;", "&")
)

func recentPlain(text string) string {
	text = recentScript.ReplaceAllString(text, "")
	text = recentTags.ReplaceAllString(text, "")
	text = recentLink.ReplaceAllString(text, "$1")
	text = recentBullet.ReplaceAllString(text, " ")
	text = recentTags.ReplaceAllString(recentEntities.Replace(text), "")
	return strings.Join(strings.Fields(recentMarkup.Replace(text)), " ")
}
