package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errCopyStale   = errors.New("panels/copy-stale")
	errCopyUnknown = errors.New("panels/copy-unverified")
	errCopyResult  = errors.New("panels/copy-unsupported")
	copyVersion    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
)

// These are the only details shown outside the read-only component tree.
// The WebView cannot supply a package, an action name or its arguments.
type NativePanelCopy struct {
	PanelID string `json:"panelId"`
	Version string `json:"version"`
	Label   string `json:"label"`
	Ticket  string `json:"ticket"`

	pkg, digest, revision string
}

type NativeCopyPreview struct {
	Text string `json:"text"`
}

func uniquePanelID(panels []any, id string) bool {
	count := 0
	for _, entry := range panels {
		if obj(entry)["id"] == id {
			count++
		}
	}
	return count == 1
}

// Accept a literal, argument-free copy button directly on the visible stack.
// In particular, never promote controls out of an inactive tab or a form.
func nativeCopyLabel(view object) string {
	if view["type"] != "stack" || (view["v"] != nil && view["v"] != float64(1) && view["v"] != float64(2)) {
		return ""
	}
	label := ""
	for _, entry := range list(view["children"]) {
		row := obj(entry)
		items := list(row["items"])
		if row["type"] != "actions" || len(items) > 4 {
			continue
		}
		for _, raw := range items {
			button := obj(raw)
			action := button["action"]
			if action != "copy" {
				a := obj(action)
				if a["id"] != "copy" {
					continue
				}
				if args, ok := a["args"].(object); a["args"] != nil && (!ok || len(args) != 0) {
					return ""
				}
			}
			if label != "" {
				return ""
			}
			label = strings.TrimSpace(str(button["label"]))
			if label == "" || utf8.RuneCountInString(label) > 24 || privacy.UnsafeLabel(label) || strings.Contains(label, "://") {
				return ""
			}
		}
	}
	return label
}

func (c *Client) nativeCopyAction(ctx context.Context, p NativePanel, body object) *NativePanelCopy {
	if p.bridge == "" || p.version == "0.0.0" || !copyVersion.MatchString(p.version) || privacy.UnsafeLabel(p.version) || privacy.UnsafeLabel(p.id) {
		return nil
	}
	label := nativeCopyLabel(obj(body["view"]))
	if label == "" {
		return nil
	}
	// The managed read-only bridge serves the same snapshots without
	// advertising the complete native protocol.
	caps, err := c.nativePanelGet(ctx, "capabilities", "")
	features := list(caps["capabilities"])
	if err != nil || caps["bridge"] != p.bridge || !slices.Contains(features, any("native-ui")) ||
		slices.ContainsFunc(features, func(v any) bool { _, ok := v.(string); return !ok }) {
		return nil
	}
	return &NativePanelCopy{
		PanelID: p.id, Version: p.version, Label: label,
		pkg: p.Package, revision: p.Revision,
		digest: pluginKey(p.Revision, p.bridge, body["view"], body["rev"], body["data"]),
	}
}

func (c *Client) ReadNativePanel(ctx context.Context, locale, revision string) (*NativePanelView, error) {
	if !c.pluginMu.TryLock() {
		return nil, errPluginsBusy
	}
	defer c.pluginMu.Unlock()
	c.panelCopy = NativePanelCopy{}
	snapshot, err := c.readNativePanel(ctx, locale, revision)
	if err == nil && snapshot.CopyAction != nil {
		snapshot.CopyAction.Ticket = uuid()
		c.panelCopy = *snapshot.CopyAction
	}
	return snapshot, err
}

// Consume the previous snapshot before any I/O, even on failure. The SDK
// permits gesture effects for three seconds from the user's confirmation.
func (c *Client) InvokeNativePanelCopy(ctx context.Context, locale, revision, ticket string) (*NativeCopyPreview, error) {
	if !c.pluginMu.TryLock() {
		return nil, errPluginsBusy
	}
	defer c.pluginMu.Unlock()
	claim := c.panelCopy
	if ticket == "" || ticket != claim.Ticket {
		return nil, errCopyStale
	}
	c.panelCopy = NativePanelCopy{}
	if revision != claim.revision {
		return nil, errCopyStale
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	snapshot, err := c.readNativePanel(ctx, locale, revision)
	if err != nil && err != errPanelStale && err != errPanelView {
		return nil, err
	}
	if err != nil || snapshot.CopyAction == nil || snapshot.CopyAction.digest != claim.digest || ctx.Err() != nil {
		return nil, errCopyStale
	}
	if locale == "zh" {
		locale = "zh-CN"
	}
	ctx, done := c.scoped(ctx)
	defer done()
	res, err := c.request(ctx, http.MethodPost, "/dsh-go/v1/invoke", object{
		"v": 1, "pkg": claim.pkg, "id": claim.PanelID, "surface": "panel",
		"action": "copy", "scope": object{}, "value": object{}, "locale": locale, "userGesture": true,
	})
	if err != nil {
		return nil, errCopyUnknown
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return nil, errPanelsDenied
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || kind != "application/json" {
		return nil, errCopyUnknown
	}
	const limit = 65536
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var reply object
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &reply) != nil || reply["v"] != float64(1) || ctx.Err() != nil {
		return nil, errCopyUnknown
	}
	return nativeCopyPreview(reply)
}

// Toast text can claim "Copied" before the user has even seen the result.
// Ignore it. Accept no mix of clipboard text with other effects.
func nativeCopyPreview(reply object) (*NativeCopyPreview, error) {
	effects := list(reply["effects"])
	issues, ok := reply["issues"].([]any)
	if !ok || len(issues) != 0 || reply["pending"] != nil || len(effects) < 1 || len(effects) > 2 {
		return nil, errCopyResult
	}
	text := ""
	for _, entry := range effects {
		e := obj(entry)
		switch e["type"] {
		case "copy":
			if text != "" || str(e["text"]) == "" {
				return nil, errCopyResult
			}
			text = str(e["text"])
		case "toast":
			if str(e["text"]) == "" {
				return nil, errCopyResult
			}
		default:
			return nil, errCopyResult
		}
	}
	label := strings.NewReplacer("\n", " ", "\t", " ").Replace(text)
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 8000 || privacy.UnsafeLabel(label) ||
		strings.Contains(text, "://") || strings.Contains(text, "<dsh-note>") {
		return nil, errCopyResult
	}
	return &NativeCopyPreview{Text: text}, nil
}
