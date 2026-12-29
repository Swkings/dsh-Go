package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errDraftMissing   = errors.New("draft-import/missing")
	errDraftSensitive = errors.New("draft-import/sensitive")
)

// Flutter keyed chat_drafts_v1 by session alone. Never infer an owner,
// return the whole file, or write the selected text without a local preview.
func (s *Service) PreviewLegacyDraft(ctx context.Context, scope, id string) (string, error) {
	target := s.draftTarget()
	if scope == "" || scope != target.key {
		return "", errDisconnected
	}
	if legacyHostSuffix(target.owner) == "" || id == "new" {
		return "", errDrawerUnavailable
	}
	var chat *chatScope
	if id != "" {
		_, current, err := s.chatTarget(id)
		if err != nil {
			return "", err
		}
		chat = current
	} else {
		id = "new"
	}
	data, err := s.pickPreferences(ctx, errDraftMissing)
	if err != nil || data == nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.draftTarget() != target || (chat != nil && chat.ctx.Err() != nil) {
		return "", errDisconnected
	}
	raw, err := preferenceValue(data, "chat_drafts_v1", errDraftMissing)
	var rows map[string]json.RawMessage
	var draft struct {
		Text string `json:"t"`
		At   *int64 `json:"at"`
	}
	if err != nil || json.Unmarshal(raw, &rows) != nil || json.Unmarshal(rows[id], &draft) != nil || draft.At == nil {
		return "", errDraftMissing
	}
	text := draft.Text
	if prefix, _, binary := strings.Cut(text, "\x00"); binary {
		prefix, _, _ = strings.Cut(prefix, "\ufffd")
		text = strings.TrimRightFunc(prefix, func(r rune) bool { return r < ' ' || unicode.IsSpace(r) })
	}
	if text == "" {
		return "", errDraftMissing
	}
	if privacy.Sensitive(text) {
		return "", errDraftSensitive
	}
	return text, nil
}
