package tavern

import (
	"cmp"
	"crypto/rand"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type Library struct {
	// Mobile storage becomes available only after the native host has started.
	StoragePath        func() string
	mu                 sync.Mutex
	busy               map[string]bool
	directors          map[string][]*directorJob
	directorSaveErrors map[string]bool
	scriptOffer        *scriptOffer
	panel              *activeScriptPanel
	listener           *activeScriptListener
	closed             bool
	continuing         map[string]int
	deletions          map[string]deletedBranch
	selection          *legacySelection
	dir                string
}

type Summary struct {
	GroupTitle string `json:"groupTitle,omitempty"`
	ID         string `json:"id"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type Character struct {
	Card  Card      `json:"card"`
	Chats []Summary `json:"chats"`
}

type Chat struct {
	// Only the next reviewed event may inherit a foreground listener.
	ScriptContinuation  string   `json:"scriptContinuation,omitempty"`
	ScriptContinuations []string `json:"scriptContinuations,omitempty"`

	ScriptReply     string    `json:"scriptReply,omitempty"`
	ScriptSent      string    `json:"scriptSent,omitempty"`
	RememberPending int       `json:"rememberPending,omitempty"`
	DirectorEnabled bool      `json:"directorEnabled"`
	UpdatedAt       int64     `json:"updatedAt"`
	UndoToken       string    `json:"undoToken,omitempty"`
	Group           *Group    `json:"group,omitempty"`
	RegexSkipped    int       `json:"regexSkipped"`
	PackIssues      []string  `json:"packIssues,omitempty"`
	Title           string    `json:"title"`
	Continuations   []Choice  `json:"continuations"`
	ID              string    `json:"id"`
	User            string    `json:"user"`
	Messages        []Message `json:"messages"`
	Branches        []Branch  `json:"branches"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var idPattern = regexp.MustCompile(`^[A-Z2-7]+$`)

func (l *Library) root() (string, error) {
	if l.dir != "" {
		return l.dir, nil
	}
	if l.StoragePath != nil {
		base := l.StoragePath()
		if base == "" {
			return "", errors.New("tavern/storage")
		}
		return filepath.Join(base, "tavern"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dsh-go", "tavern"), nil
}

func (l *Library) directory(id string) (string, error) {
	dir, err := l.root()
	if err != nil {
		return "", err
	}
	if !idPattern.MatchString(id) {
		return "", errors.New("tavern/invalid-id")
	}
	return filepath.Join(dir, id), nil
}

// Records are replaced as a unit. An interrupted or rejected generation
// must not commit a partial assistant reply to subsequent prompts.
func save(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func (l *Library) Import(raw []byte) (Card, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.importCard(raw)
}

func (l *Library) importCard(raw []byte) (Card, error) {
	id := rand.Text()
	card, err := decodeCard(id, raw)
	if err != nil {
		return Card{}, err
	}
	dir, err := l.directory(id)
	if err != nil {
		return Card{}, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return Card{}, err
	}
	// Keep the original container, including unknown extensions and assets.
	return card, save(filepath.Join(dir, "card"), raw)
}

func (l *Library) card(id string) (Card, error) {
	parsed, err := l.macroCard(id)
	return parsed.Card, err
}

func (l *Library) macroCard(id string) (macroCard, error) {
	dir, err := l.directory(id)
	if err != nil {
		return macroCard{}, err
	}
	raw, err := l.currentCard(dir)
	if err != nil {
		return macroCard{}, err
	}
	card, err := decodeMacroCard(id, raw)
	if err == nil {
		err = card.readProfile(dir)
	}
	return card, err
}

func (l *Library) Shelf() ([]Character, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	dirs, err := os.ReadDir(root)
	shelf := []Character{}
	if errors.Is(err, os.ErrNotExist) {
		return shelf, nil
	}
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		id := dir.Name()
		if !dir.IsDir() || !idPattern.MatchString(id) {
			continue
		}
		card, err := l.card(id)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files, err := os.ReadDir(filepath.Join(root, id))
		if err != nil {
			return nil, err
		}
		entry := Character{Card: card, Chats: []Summary{}}
		for _, f := range files {
			chatID, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || !idPattern.MatchString(chatID) {
				continue
			}
			path := filepath.Join(root, id, chatID+".tree")
			info, err := os.Stat(path)
			var title string
			if err == nil {
				title = groupTitle(path)
			}
			if errors.Is(err, os.ErrNotExist) {
				info, err = f.Info()
			}
			if err != nil {
				return nil, err
			}
			entry.Chats = append(entry.Chats, Summary{ID: chatID, UpdatedAt: info.ModTime().UnixMilli(), GroupTitle: title})
		}
		slices.SortFunc(entry.Chats, func(a, b Summary) int { return cmp.Compare(b.UpdatedAt, a.UpdatedAt) })
		shelf = append(shelf, entry)
	}
	slices.SortFunc(shelf, func(a, b Character) int { return strings.Compare(a.Card.Name, b.Card.Name) })
	return shelf, nil
}

// An explicit name overrides the library default. A new chat retains its
// own copy so later changes cannot alter a character's existing history.
func (l *Library) newHeader(host, user string) (node, error) {
	user = strings.TrimSpace(user)
	var header node
	if user == "" {
		p, err := l.defaultPersona()
		if err != nil {
			return node{}, err
		}
		if p.ID != "" {
			header.Prompts = &PromptChoice{Persona: p}
			user = p.Name
		}
	}
	header.Row = fields{"user_name": encoded(cmp.Or(user, "User")), "character_name": encoded(host), "chat_metadata": encoded(fields{})}
	return header, nil
}

func (l *Library) New(cardID, user, history string) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clearScriptContext()
	card, err := l.macroCard(cardID)
	if err != nil {
		return Chat{}, err
	}
	id := rand.Text()
	dir, err := l.directory(cardID)
	if err != nil {
		return Chat{}, err
	}
	path := filepath.Join(dir, id)
	if history != "" {
		t, err := parseTree([]byte(history))
		if err != nil {
			return Chat{}, err
		}
		view, err := l.displayChat(cardID, id, t, nil)
		if err != nil {
			return Chat{}, err
		}
		return view.stored(path, save(path+".jsonl", []byte(history)))
	}
	header, err := l.newHeader(card.Name, user)
	if err != nil {
		return Chat{}, err
	}
	t := tree{header}
	before, err := l.globalVars()
	if err != nil {
		return Chat{}, err
	}
	after := before
	packs, err := l.capturePacks(cardID, "", nil, false)
	if err != nil {
		return Chat{}, err
	}
	var selected regexSet
	for _, greeting := range append([]string{card.Greeting}, card.Alternates...) {
		if greeting == "" {
			continue
		}
		// Only the selected greeting may publish global writes. Each
		// alternate starts with its own empty local variable environment.
		m := newMacros(card, header.user())
		m.persona = header.prompts().Persona.Description
		m.chatID, m.global = id, maps.Clone(before)
		m.packs = packs
		if err = m.configureRegex(l, card.profile); err != nil {
			return Chat{}, err
		}
		text := strings.ReplaceAll(m.expand(m.applyRegex(greeting, regexCall{placement: regexAI})), "\r", "")
		i := t.append(0, messageRow(card.Name, text, false))
		if err = t[i].putMacroState(m.snapshot()); err != nil {
			return Chat{}, err
		}
		if i == 1 {
			after = m.global
			selected = m.regex
		}
		t[0].Next = 1
	}
	if err = l.initializeGreetings(path, t); err != nil {
		return Chat{}, err
	}
	if header.Prompts != nil || len(t[0].PackStates) != 0 {
		return l.publishTree(cardID, id, path, t, before, after)
	}
	if err = l.saveTurn(path+".jsonl", t.jsonl(), before, after); err != nil {
		return Chat{}, err
	}
	return l.storedChat(path, cardID, id, t, selected)
}

func (l *Library) Open(cardID, id string) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clearScriptContext()
	path, err := l.path(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return Chat{}, err
	}
	chat, err := l.displayChat(cardID, id, t, nil)
	if err == nil {
		chat.UndoToken = l.pendingDeletion(path, t)
	}
	return chat.stored(path, err)
}

func (l *Library) publishTree(cardID, id, path string, t tree, before, after macroVars) (Chat, error) {

	// The shelf discovers .jsonl files. Publish it last to avoid exposing
	// a group as a single chat if the application closes between writes.
	if err := save(path+".tree", encoded(t)); err != nil {
		return Chat{}, err
	}
	if err := l.saveTurn(path+".jsonl", t.jsonl(), before, after); err != nil {
		return Chat{}, errors.Join(err, os.Remove(path+".tree"))
	}
	return l.storedChat(path, cardID, id, t, nil)
}

// Use the same file as Shelf, including after the first edit of an imported chat.
// Some mutations project the view before publishing; stat only after the save.
func (chat Chat) stored(path string, err error) (Chat, error) {
	if err != nil {
		return Chat{}, err
	}
	info, err := os.Stat(path + ".tree")
	if errors.Is(err, os.ErrNotExist) {
		info, err = os.Stat(path + ".jsonl")
	}
	if err != nil {
		return Chat{}, err
	}
	chat.UpdatedAt = info.ModTime().UnixMilli()
	return chat, nil
}

func (l *Library) storedChat(path, cardID, id string, t tree, previous regexSet) (Chat, error) {
	chat, err := l.displayChat(cardID, id, t, previous)
	return chat.stored(path, err)
}
