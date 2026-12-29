package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"github.com/Swkings/dsh-Go/internal/version"
)

var (
	errPanelsUnavailable = errors.New("panels/unavailable")
	errPanelsUnsupported = errors.New("panels/unsupported")
	errPanelsDenied      = errors.New("panels/denied")
	errPanelStale        = errors.New("panels/stale")
	errPanelView         = errors.New("panels/unsupported-view")

	// Match native/limits.js, including scoped packages with two segments.
	panelPackage = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
	panelID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)
)

type NativePanel struct {
	Package         string `json:"package"`
	Title           string `json:"title"`
	Revision        string `json:"revision"`
	id              string
	bridge, version string
}

type NativePanels struct {
	Items []NativePanel `json:"items"`
}

type NativePanelView struct {
	View       map[string]any   `json:"view"`
	CopyAction *NativePanelCopy `json:"copyAction,omitempty"`
}

func nativePanelQuery(locale string) string {
	switch locale {
	case "zh":
		locale = "zh-CN"
	case "en", "ja", "ko", "es", "ru":
	default:
		return ""
	}
	components := append(slices.Sorted(maps.Keys(pluginDisplay)), slices.Sorted(maps.Keys(pluginDisplayV2))...)
	return "?" + url.Values{
		"v": {"1"}, "app": {version.Version}, "locale": {locale}, "surfaces": {"panels"},
		"components": {strings.Join(components, ",")},
	}.Encode()
}

// Only a direct owner can use the bridge. No arbitrary routes, stream,
// client capabilities, redirects or raw error bodies.
func (c *Client) nativePanelGet(ctx context.Context, route, query string) (object, error) {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 8*time.Second)
	defer timeout()
	res, err := c.request(ctx, http.MethodGet, "/dsh-go/v1/"+route+query, nil)
	if err != nil {
		return nil, errPanelsUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, errPanelsDenied
	}
	// Bound the complete envelope independently of the SDK's per-field budgets.
	limit := int64(128 << 10)
	if route == "contributions" {
		limit = 4 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errPanelsUnavailable
	}
	format, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	var body object
	valid := format == "application/json" && json.Unmarshal(raw, &body) == nil && body["v"] == float64(1)
	switch res.StatusCode {
	case http.StatusOK:
		if valid {
			return body, nil
		}
		if route == "contributions" && format == "text/html" {
			return nil, errPanelsUnsupported
		}
	case http.StatusNotFound:
		if strings.HasPrefix(route, "views/") {
			return nil, errPanelStale
		}
		switch str(obj(body["error"])["code"]) {
		case "route-not-found":
			return nil, errPanelsUnsupported
		case "":
			// A legacy bridge has no capability negotiation. A bridge
			// advertising native-ui must serve its contributions route.
			if route == "capabilities" {
				return nil, errPanelsUnsupported
			}
			caps, e := c.nativePanelGet(ctx, "capabilities", "")
			if e != nil {
				return nil, e
			}
			if features, ok := caps["capabilities"].([]any); ok && !slices.Contains(features, any("native-ui")) {
				return nil, errPanelsUnsupported
			}
		}
	case http.StatusConflict:
		if strings.HasPrefix(route, "views/") {
			return nil, errPanelStale
		}
	}
	return nil, errPanelsUnavailable
}

type panelSession struct {
	id, key string
}

func (c *Client) ReadSessionPanels(ctx context.Context, id, scope, locale string) (*NativePanels, error) {
	return c.nativePanels(ctx, locale, &panelSession{id, scope})
}

func (c *Client) ReadNativePanels(ctx context.Context, locale string) (*NativePanels, error) {
	return c.nativePanels(ctx, locale, nil)
}

func (c *Client) nativePanels(ctx context.Context, locale string, session *panelSession) (*NativePanels, error) {
	if session != nil && (session.id == "" || session.key == "") {
		return nil, errPanelStale
	}
	query := nativePanelQuery(locale)
	if query == "" || c.tunnel != nil || c.paired || c.http == nil || c.cookie == nil {
		return nil, errPanelsUnsupported
	}
	body, err := c.nativePanelGet(ctx, "contributions", query)
	if err != nil {
		return nil, err
	}
	plugins, ok := body["plugins"].([]any)
	if !ok {
		return nil, errPanelsUnavailable
	}
	result := &NativePanels{Items: []NativePanel{}}
	if len(plugins) == 0 {
		return result, nil
	}
	bundles, err := c.ReadHostPlugins(ctx, true)
	if err != nil {
		return nil, errPanelsUnavailable
	}
	directory := pluginKey(str(body["rev"]), locale)
	placement := "features"
	if session != nil {
		// The local snapshot key changes even on reconnect to the same chat.
		directory = pluginKey(directory, session.id, session.key)
		placement = "session.tab"
	}
	blocked := map[string]bool{}
	for _, b := range bundles.Items {
		if !b.Enabled {
			blocked[b.ID] = true
		}
	}
	// A repeated package or panel ID has no unambiguous action target.
	packages := make(map[string]int)
	for _, raw := range plugins {
		packages[str(obj(raw)["pkg"])]++
	}
	for _, raw := range plugins {
		p := obj(raw)
		pkg := str(p["pkg"])
		if blocked[pkg] || !panelPackage.MatchString(pkg) || privacy.UnsafeLabel(pkg) {
			continue
		}
		blocked[pkg] = true
		if (p["state"] != nil && p["state"] != "ok") || (p["native"] != nil && p["native"] != true) {
			continue
		}
		identity := pluginKey(directory, pkg, str(p["version"]))
		ids := map[string]bool{}
		panels := list(obj(p["contributes"])["panels"])
		for _, entry := range panels {
			panel := obj(entry)
			id := str(panel["id"])
			if !panelID.MatchString(id) || ids[id] || id == "settings.items" || (panel["ready"] != nil && panel["ready"] != true) {
				continue
			}
			if req, ok := panel["requires"].([]any); panel["requires"] != nil && (!ok || len(req) != 0) {
				continue
			}
			ids[id] = true
			if len(ids) > 4 {
				break
			}
			where := panel["placement"]
			if where == nil {
				where = "session.tab"
			}
			if where != placement && !slices.Contains(list(where), any(placement)) {
				continue
			}
			targets := list(panel["backends"])
			if len(targets) > 0 && !slices.Contains(targets, any("dsh")) && !slices.Contains(targets, any("*")) {
				continue
			}
			title := strings.TrimSpace(str(panel["title"]))
			if title == "" {
				title = id
			}
			if privacy.UnsafeLabel(title) || strings.Contains(title, "://") {
				continue
			}
			chars := []rune(title)
			item := NativePanel{
				Package:  pkg,
				Title:    string(chars[:min(16, len(chars))]),
				id:       id,
				Revision: pluginKey(identity, panel),
			}
			if session == nil && str(body["rev"]) != "" && p["state"] == "ok" && p["native"] == true && panel["ready"] == true &&
				packages[pkg] == 1 && uniquePanelID(panels, id) {
				item.bridge, item.version = str(body["bridge"]), str(p["version"])
			}
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}

func (c *Client) ReadSessionPanel(ctx context.Context, id, scope, locale, revision string) (*NativePanelView, error) {
	return c.nativePanel(ctx, locale, revision, &panelSession{id, scope})
}

func (c *Client) readNativePanel(ctx context.Context, locale, revision string) (*NativePanelView, error) {
	return c.nativePanel(ctx, locale, revision, nil)
}

// Resolve the opaque selection on a fresh inventory. Only the Host supplies
// the two route components, never the WebView.
func (c *Client) nativePanel(ctx context.Context, locale, revision string, session *panelSession) (*NativePanelView, error) {
	catalog, err := c.nativePanels(ctx, locale, session)
	if err != nil {
		return nil, err
	}
	for _, p := range catalog.Items {
		if p.Revision != revision {
			continue
		}
		query := nativePanelQuery(locale)
		if session != nil {
			query += "&sessionId=" + url.QueryEscape(session.id)
		}
		body, err := c.nativePanelGet(ctx, "views/"+p.Package+"/"+p.id, query)
		if err != nil {
			return nil, err
		}
		if body["pkg"] != p.Package || body["id"] != p.id {
			return nil, errPanelStale
		}
		view := readOnlyPluginView(obj(body["view"]), body["data"], "panel")
		if view == nil {
			return nil, errPanelView
		}
		result := &NativePanelView{View: view}
		if session == nil {
			result.CopyAction = c.nativeCopyAction(ctx, p, body)
		}
		return result, nil
	}
	return nil, errPanelStale
}
