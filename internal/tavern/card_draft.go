package tavern

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Only the editor's text fields cross the WebView. Unrecognised extensions
// and media stay with the source and are checked again at publication.
type CardDraft struct {
	ID            string   `json:"id"`
	Revision      int      `json:"revision"`
	UpdatedAt     int64    `json:"updatedAt"`
	Base          Card     `json:"base"`
	Proposed      Card     `json:"proposed"`
	Source        string   `json:"source"`
	Changes       []string `json:"changes"`
	Current       *Card    `json:"current,omitempty"`
	CurrentSource string   `json:"currentSource,omitempty"`
}

type CardDraftInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Revision  int    `json:"revision"`
	UpdatedAt int64  `json:"updatedAt"`
}

var errCardDraftStale = errors.New("tavern/card-draft-stale")

const cardDraftSuffix = ".card-draft"

type draftSource struct {
	card          Card
	tag           string
	original, raw []byte
}

func draftCard(dir, cardID string) (draftSource, error) {
	original, err := os.ReadFile(filepath.Join(dir, "card"))
	if err != nil {
		return draftSource{}, errPackStorage
	}
	raw, err := os.ReadFile(filepath.Join(dir, "card.json"))
	if errors.Is(err, os.ErrNotExist) {
		raw, err = cardJSON(original)
	}
	if err != nil {
		return draftSource{}, errPackStorage
	}
	card, err := decodeCard(cardID, raw)
	if err != nil {
		return draftSource{}, err
	}
	fingerprint := sha256.Sum256(original)
	current := sha256.Sum256(raw)
	tag := sha256.Sum256(append(fingerprint[:], current[:]...))
	return draftSource{card, hex.EncodeToString(tag[:]), original, raw}, nil
}

func (s draftSource) start() CardDraft {
	return CardDraft{Base: s.card, Proposed: s.card, Source: s.tag, Changes: []string{}}
}

func readCardDraft(dir, cardID, id string) (CardDraft, error) {
	raw, err := readAuthorPart(dir, id, cardDraftSuffix)
	var d CardDraft
	if err != nil || json.Unmarshal(raw, &d) != nil || d.ID != id || d.Base.ID != cardID || d.Proposed.ID != cardID {
		return CardDraft{}, errCardDraftStale
	}
	return d, nil
}

func (l *Library) CardDrafts(cardID string) ([]CardDraftInfo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errPackStorage
	}
	out := []CardDraftInfo{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), cardDraftSuffix)
		if !ok {
			continue
		}
		d, err := readCardDraft(dir, cardID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, CardDraftInfo{id, d.Proposed.Name, d.Revision, d.UpdatedAt})
	}
	slices.SortFunc(out, func(a, b CardDraftInfo) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (l *Library) OpenCardDraft(cardID, id string) (CardDraft, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return CardDraft{}, err
	}
	live, err := draftCard(dir, cardID)
	if err != nil {
		return CardDraft{}, err
	}
	if id == "" {
		return live.start(), nil
	}
	d, err := readCardDraft(dir, cardID, id)
	if err != nil {
		return CardDraft{}, err
	}
	if d.Source != live.tag {
		d.Current, d.CurrentSource = &live.card, live.tag
	}
	return d, nil
}

func (d CardDraft) save(dir string, proposed Card) (CardDraft, error) {
	if strings.TrimSpace(proposed.Name) == "" {
		return CardDraft{}, errCard
	}
	proposed.Talkativeness = d.Base.Talkativeness
	if len(proposed.Alternates) == 0 && len(d.Base.Alternates) == 0 {
		proposed.Alternates = d.Base.Alternates
	}
	before := cardFields(d.Base)
	d.Changes = []string{}
	for k, value := range cardFields(proposed) {
		if !bytes.Equal(before[k], value) {
			d.Changes = append(d.Changes, k)
		}
	}
	slices.Sort(d.Changes)
	d.Proposed = proposed
	d.Revision++
	d.UpdatedAt = time.Now().UnixMilli()
	if err := save(filepath.Join(dir, d.ID+cardDraftSuffix), encoded(d)); err != nil {
		return CardDraft{}, errPackStorage
	}
	return d, nil
}

func (l *Library) SaveCardDraft(id string, revision int, source string, proposed Card) (CardDraft, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(proposed.ID)
	if err != nil {
		return CardDraft{}, err
	}
	var d CardDraft
	if id == "" {
		live, err := draftCard(dir, proposed.ID)
		if err != nil {
			return CardDraft{}, err
		}
		d = live.start()
		d.ID = rand.Text()
	} else {
		d, err = readCardDraft(dir, proposed.ID, id)
		if err != nil {
			return CardDraft{}, err
		}
	}
	if d.Revision != revision || d.Source != source {
		return CardDraft{}, errCardDraftStale
	}
	return d.save(dir, proposed)
}

func (l *Library) DeleteCardDraft(cardID, id string, revision int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return err
	}
	d, err := readCardDraft(dir, cardID, id)
	if err != nil || d.Revision != revision {
		return errCardDraftStale
	}
	if os.Remove(filepath.Join(dir, id+cardDraftSuffix)) != nil {
		return errPackStorage
	}
	return nil
}
