package tavern

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Swkings/dsh-Go/internal/tavern/deepseek"
)

const (
	deepSeekContext = 65536
	deepSeekReply   = 2000
)

type DeepSeekImported struct {
	SessionID string `json:"sessionId"`
	CardID    string `json:"cardId"`
	ChatID    string `json:"chatId"`
}

func (n node) deepSeekSessionID() string {
	var metadata struct {
		DSHGo struct{ DeepSeek struct{ SessionID string } }
	}
	json.Unmarshal(n.Row["chat_metadata"], &metadata)
	return metadata.DSHGo.DeepSeek.SessionID
}

func (l *Library) DeepSeekImported(sessions []deepseek.Summary) (map[string]DeepSeekImported, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	return deepSeekChats(root, sessions)
}

// The header is authoritative, including for chats migrated from Dart.
// A deleted chat leaves neither an index entry nor a reservation on its card.
func deepSeekChats(root string, sessions []deepseek.Summary) (map[string]DeepSeekImported, error) {
	wanted := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		wanted[s.ID] = true
	}
	found := map[string]DeepSeekImported{}
	if len(wanted) == 0 {
		return found, nil
	}
	cards, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return found, nil
	}
	if err != nil {
		return nil, errShelfStorage
	}
	for _, card := range cards {
		if !card.IsDir() || !idPattern.MatchString(card.Name()) {
			continue
		}
		dir := filepath.Join(root, card.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, errShelfStorage
		}
		for _, file := range files {
			id, ok := strings.CutSuffix(file.Name(), ".jsonl")
			if !ok || !idPattern.MatchString(id) || !file.Type().IsRegular() {
				continue
			}
			session, err := deepSeekSource(filepath.Join(dir, id))
			if err != nil {
				return nil, errShelfStorage
			}
			if wanted[session] {
				found[session] = DeepSeekImported{session, card.Name(), id}
				if len(found) == len(wanted) {
					return found, nil
				}
			}
		}
	}
	return found, nil
}

func deepSeekSource(path string) (string, error) {
	var header node
	file, err := os.Open(path + ".tree")
	if errors.Is(err, os.ErrNotExist) {
		file, err = os.Open(path + ".jsonl")
		if err != nil {
			return "", err
		}
		defer file.Close()
		r := bufio.NewReader(file)
		if bom, _ := r.Peek(3); string(bom) == "\ufeff" {
			r.Discard(3)
		}
		if err = json.NewDecoder(r).Decode(&header.Row); err != nil {
			return "", err
		}
	} else {
		if err != nil {
			return "", err
		}
		defer file.Close()
		d := json.NewDecoder(file)
		if token, err := d.Token(); err != nil || token != json.Delim('[') || d.Decode(&header) != nil {
			return "", errShelfStorage
		}
	}
	return header.deepSeekSessionID(), nil
}

func (l *Library) ImportDeepSeek(ctx context.Context, archive *deepseek.Archive, selected []deepseek.Summary) ([]DeepSeekImported, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	imported, err := deepSeekChats(root, selected)
	if err != nil {
		return nil, err
	}
	result := make([]DeepSeekImported, 0, len(selected))
	seen := map[string]bool{}
	var plan migration
	for _, summary := range selected {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if seen[summary.ID] {
			continue
		}
		seen[summary.ID] = true
		conversation, err := archive.Read(summary)
		if err != nil {
			return nil, err
		}
		if existing, ok := imported[summary.ID]; ok {
			result = append(result, existing)
			continue
		}
		if plan.snapshot == "" {
			if os.MkdirAll(root, 0700) != nil {
				return nil, errShelfStorage
			}
			plan.snapshot, err = os.MkdirTemp(root, ".deepseek-")
			if err != nil {
				return nil, errShelfStorage
			}
			defer os.RemoveAll(plan.snapshot)
		}
		item := DeepSeekImported{summary.ID, rand.Text(), rand.Text()}
		dir := filepath.Join(plan.snapshot, item.CardID)
		if err = l.stageDeepSeek(ctx, dir, item, summary.UpdatedAt, conversation); err != nil {
			return nil, err
		}
		plan.moves = append(plan.moves, move{dir, filepath.Join(root, item.CardID)})
		result = append(result, item)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = plan.publish(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func (l *Library) stageDeepSeek(ctx context.Context, dir string, item DeepSeekImported, updated time.Time, c deepseek.Conversation) error {
	name := deepSeekExcerpt(cmp.Or(c.Title, "DeepSeek 对话"), 40, "")
	header, err := l.newHeader(name, "")
	if err != nil {
		return err
	}
	header.Title = cmp.Or(c.Title, name)
	header.Row["chat_metadata"] = encoded(map[string]any{"dshgo": map[string]any{"deepseek": map[string]any{"version": 1, "sessionId": item.SessionID}}})
	user := header.user()
	t := make(tree, len(c.Messages)+1)
	t[0] = header
	for i, message := range c.Messages {
		if err = ctx.Err(); err != nil {
			return err
		}
		speaker := name
		if message.User {
			speaker = user
		}
		row := messageRow(speaker, message.Text, message.User)
		if message.Hidden {
			row["is_system"] = encoded(true)
		}
		if !message.At.IsZero() {
			row["send_date"] = encoded(message.At.UTC().Format(time.RFC3339Nano))
		}
		if message.Reasoning != "" {
			row["extra"] = encoded(map[string]string{"reasoning": message.Reasoning})
		}
		t[i+1] = node{Parent: message.Parent, Row: row, Swipe: message.Text}
		if !message.User {
			t[i+1].SpeakerID = item.CardID
		}
		t[message.Parent].Next = i + 1
	}
	// Parent/id order already selected the newest child on
	// every other branch. An explicitly empty selected path stays empty.
	t[c.Current].Next = 0
	for i := c.Current; i != 0; i = t[i].Parent {
		t[t[i].Parent].Next = i
	}
	if os.Mkdir(dir, 0700) != nil || os.WriteFile(filepath.Join(dir, "card"), deepSeekCard(name, c, t), 0600) != nil {
		return errShelfStorage
	}
	for _, suffix := range []string{".tree", ".jsonl"} {
		if err = ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(dir, item.ChatID+suffix)
		var raw []byte
		if suffix == ".tree" {
			raw = encoded(t)
		} else {
			raw = t.jsonl()
		}
		if os.WriteFile(path, raw, 0600) != nil {
			return errShelfStorage
		}
		if !updated.IsZero() && os.Chtimes(path, updated, updated) != nil {
			return errShelfStorage
		}
	}
	return nil
}

// Original Dart card projection, with the same UTF-16 limits.
const deepSeekPrompt = "这是一段已经进行了很久的对话，下面是它的记录。你就是记录里一直在回应用户的那一方：" +
	"保持同样的身份、性格、语气和对用户的称呼，记得你们之间发生过的事，接着最后一条自然地聊下去。" +
	"不要提到“记录”“导入”或换了地方。"

func deepSeekExcerpt(s string, limit int, suffix string) string {
	for i, r := range s {
		limit -= utf16.RuneLen(r)
		if limit < 0 {
			return s[:i] + suffix
		}
	}
	return s
}

func deepSeekCard(name string, c deepseek.Conversation, t tree) []byte {
	var opening []string
	size := 0
	for i := t[0].Next; i != 0; i = t[i].Next {
		message := c.Messages[i-1]
		if message.Hidden {
			continue
		}
		if len(opening) < 2 {
			who := "你"
			if message.User {
				who = "用户"
			}
			opening = append(opening, who+"："+deepSeekExcerpt(message.Text, 4000, "…"))
		}
		size += utf16Length(message.Text)
	}
	description := ""
	if size > deepSeekContext {
		description = "这段对话最开始的内容，一直作为设定保留：\n\n" + strings.Join(opening, "\n\n")
	}
	return encoded(map[string]any{
		"spec": "chara_card_v2", "spec_version": "2.0",
		"data": map[string]any{
			"name": name, "description": description, "personality": "", "scenario": "", "first_mes": "", "mes_example": "",
			"creator_notes": "从 DeepSeek 的对话接回。", "system_prompt": deepSeekPrompt, "post_history_instructions": "",
			"alternate_greetings": []string{}, "tags": []string{"DeepSeek"}, "creator": "", "character_version": "", "extensions": fields{},
		},
	})
}
