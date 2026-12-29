package tavern

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type PackCardOffer struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Scope    string `json:"scope"`
	Entries  int    `json:"entries"`
	Required bool   `json:"required"`
	ImageUse string `json:"imageUse,omitempty"`
}

type PackCardOptions struct {
	SourceID    string          `json:"sourceId"`
	Offers      []PackCardOffer `json:"offers"`
	Definitions int             `json:"definitions"`
	CardMedia   bool            `json:"cardMedia"`
}

type PackCardRequest struct {
	CardID        string   `json:"cardId"`
	ChatID        string   `json:"chatId"`
	SourceID      string   `json:"sourceId"`
	ResourceIDs   []string `json:"resourceIds"`
	CopyCardMedia bool     `json:"copyCardMedia"`
}

type PackCardPreview struct {
	PreviewID   string `json:"previewId"`
	Definitions int    `json:"definitions"`
	Books       int    `json:"books"`
	Entries     int    `json:"entries"`
	Regexes     int    `json:"regexes"`
	Images      int    `json:"images"`
	Cast        int    `json:"cast"`
}

var (
	errPackCardUnsupported = errors.New("tavern/pack-card-unsupported")
	errPackCardMedia       = errors.New("tavern/pack-card-media")
	errPackCardSelection   = errors.New("tavern/pack-card-selection")
	errPackCardStale       = errors.New("tavern/pack-card-stale")
	errPackCardEmpty       = errors.New("tavern/pack-card-empty")
)

type cardExportPlan struct {
	options              PackCardOptions
	card, data, ext, own storyObject
	resources            []cardExportResource
	reserved             map[string]bool
	identities           map[cardExportIdentity]string
	hostImages           []cardImageSlot
	bookRows             []byte
}

func (l *Library) PackCardSources(cardID, chatID string) (PackCardOptions, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, err := l.planPackCard(cardID, chatID)
	if err != nil {
		return PackCardOptions{}, err
	}
	return p.options, nil
}

func (l *Library) PreviewPackCard(req PackCardRequest) (PackCardPreview, error) {
	p, _, err := l.preparePackCard(req, time.Now().Unix())
	return p, err
}

func (l *Library) ExportPackCard(req PackCardRequest, expectedPreviewID string) ([]byte, error) {
	// Reuse the captured modification time so the complete previewed JSON
	// is reproducible without storing a private card between bridge calls.
	stamp, _, ok := strings.Cut(expectedPreviewID, ".")
	at, err := strconv.ParseInt(stamp, 10, 64)
	if !ok || err != nil {
		return nil, errPackCardStale
	}
	p, raw, err := l.preparePackCard(req, at)
	if err != nil {
		return nil, err
	}
	if p.PreviewID != expectedPreviewID {
		return nil, errPackCardStale
	}
	return raw, nil
}

func (l *Library) preparePackCard(req PackCardRequest, at int64) (PackCardPreview, []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, err := l.planPackCard(req.CardID, req.ChatID)
	if err != nil {
		if req.SourceID != "" && errors.Is(err, errPackCardEmpty) {
			return PackCardPreview{}, nil, errPackCardStale
		}
		return PackCardPreview{}, nil, err
	}
	if req.SourceID != p.options.SourceID {
		return PackCardPreview{}, nil, errPackCardStale
	}
	if req.CopyCardMedia != p.options.CardMedia {
		return PackCardPreview{}, nil, errPackCardMedia
	}
	if len(req.ResourceIDs) == 0 && p.options.Definitions == 0 {
		return PackCardPreview{}, nil, errPackCardEmpty
	}
	req.ResourceIDs = slices.Clone(req.ResourceIDs)
	slices.Sort(req.ResourceIDs)
	selected := map[string]bool{}
	for _, id := range req.ResourceIDs {
		if selected[id] {
			return PackCardPreview{}, nil, errPackCardSelection
		}
		selected[id] = true
	}
	var chosen []cardExportResource
	for _, r := range p.resources {
		if selected[r.ID] {
			chosen = append(chosen, r)
		} else if r.Required {
			return PackCardPreview{}, nil, errPackCardSelection
		}
	}
	if len(chosen) != len(selected) {
		return PackCardPreview{}, nil, errPackCardSelection
	}
	result := PackCardPreview{Definitions: p.options.Definitions}
	if err := p.mergeResources(chosen, &result); err != nil {
		return PackCardPreview{}, nil, err
	}
	p.data["modification_date"] = at
	// Never add Dart's dshgo_export_sources archive: it includes complete
	// manifests and local identities, even for unselected resources.
	raw := encoded(p.card)
	if len(raw) > packMaxBytes {
		return PackCardPreview{}, nil, errPackLimit
	}
	if _, err := decodeCard("", raw); err != nil {
		return PackCardPreview{}, nil, errPackCardUnsupported
	}
	result.PreviewID = fmt.Sprintf("%d.%x", at, sha256.Sum256(encoded([]any{req, result, sha256.Sum256(raw)})))
	return result, raw, nil
}
