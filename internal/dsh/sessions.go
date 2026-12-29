package dsh

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

type Session struct {
	SessionID       string `json:"sessionId"`
	Title           string `json:"title"`
	Cwd             string `json:"cwd"`
	UpdatedAt       int64  `json:"updatedAt"`
	Running         bool   `json:"running"`
	Blank           bool   `json:"blank"`
	Origin          string `json:"origin"`
	ParentSessionID string `json:"parentSessionId"`
	petAvailable    bool
}

// An idle cold session is not a live Agent. A running Agent may still have
// a pending question, so the caller checks Running separately before send.
func (s Session) CanPetAsk() bool {
	return s.petAvailable && s.ParentSessionID == "" && s.Origin != "subagent" && s.Origin != "side"
}

type Image struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

type subagent struct{ parent, mode string }

func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	c.mu.Lock()
	c.listRead++
	read := c.listRead
	c.mu.Unlock()

	raw, err := c.Call(ctx, "session/list", object{"_request": object{}})
	if err != nil {
		return nil, err
	}
	rows, ok := obj(raw)["items"].([]any)
	if !ok {
		return nil, errProtocol
	}
	sessions := make([]Session, 0, len(rows))
	routes := make(map[string]subagent)
	corpus := make([]searchRow, 0, len(rows))
	for _, row := range rows {
		record := obj(row)
		projections := obj(obj(record["projections"])["values"])
		updated, _ := integer(record["updatedAt"])
		s := Session{
			SessionID: str(record["sessionId"]), Title: str(projections["title"]),
			Cwd: str(record["cwd"]), UpdatedAt: updated, Running: record["running"] == true,
			Origin: str(record["origin"]), ParentSessionID: str(record["parentSessionId"]), Blank: record["blank"] == true,
			petAvailable: record["agentAvailable"] == true && projections["subagent"] == nil &&
				!InternalPreset(str(projections["agentPreset"])),
		}
		if s.SessionID == "" {
			return nil, errProtocol
		}
		sessions = append(sessions, s)
		if !s.Blank && s.Origin != "subagent" && s.Origin != "side" {
			corpus = append(corpus, searchSnapshot(s, projections))
		}
		if s.Origin == "subagent" && s.ParentSessionID != "" {
			mode := str(obj(projections["subagent"])["mode"])
			if mode != "continuable" && mode != "one-shot" {
				mode = "unknown"
			}
			routes[s.SessionID] = subagent{s.ParentSessionID, mode}
		}
	}
	c.mu.Lock()
	// A slower read must not undo a newer successful list from another view.
	if read > c.listApplied {
		c.listApplied = read
		c.routes = routes
		c.search.replace(corpus)
		c.starters.update(sessions)
	}
	c.mu.Unlock()
	return sessions, nil
}

func (c *Client) route(id string) subagent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.routes[id]
}

func (c *Client) address(id string) object {
	if child := c.route(id); child.parent != "" {
		return object{"kind": "subagent", "childSessionId": id, "parentSessionId": child.parent, "mode": child.mode}
	}
	return object{"kind": "session", "sessionId": id}
}

func (c *Client) Create(ctx context.Context, cwd, workspaceID string) (string, error) {
	preset, err := c.chatDefault(ctx)
	if err != nil {
		return "", err
	}
	return c.createSession(ctx, cwd, workspaceID, preset)
}

var ErrChatPresetUnconfirmed = errors.New("dsh/chat-preset-unconfirmed")
var errChatOptionInvalid = errors.New("dsh/chat-option-invalid")

func InternalPreset(id string) bool {
	return id == "dsh-go-diagnostics" || id == fullCompanionPreset
}

func (c *Client) CreateWithPreset(ctx context.Context, cwd, workspaceID, preset string) (string, error) {
	if InternalPreset(preset) {
		return "", errChatOptionInvalid
	}
	if preset == "" {
		return c.Create(ctx, cwd, workspaceID)
	}
	return c.createSession(ctx, cwd, workspaceID, preset)
}

// An unloaded plugin or an internal default can leave ordinary chats without
// a usable starting preset, even if the picker was never opened.
func (c *Client) chatDefault(ctx context.Context) (string, error) {
	catalog, err := c.Call(ctx, "agentPresets/list", nil)
	if err != nil {
		return "", nil // Older Hosts may not expose the catalog.
	}
	first := ""
	internalDefault := false
	for _, raw := range list(obj(catalog)["presets"]) {
		item := obj(raw)
		id := str(item["id"])
		if InternalPreset(id) {
			internalDefault = internalDefault || item["isDefault"] == true
			continue
		}
		if id == "" || item["broken"] != nil {
			continue
		}
		if item["isDefault"] == true {
			return "", nil
		}
		if first == "" {
			first = id
		}
	}
	if first == "" && internalDefault {
		return "", errChatOptionInvalid
	}
	return first, nil
}

func (c *Client) createSession(ctx context.Context, cwd, workspaceID, preset string) (string, error) {
	request := object{}
	if cwd != "" {
		request["cwd"] = cwd
	}
	if workspaceID != "" {
		request["workspaceId"] = workspaceID
	}
	if preset != "" {
		request["agentPreset"] = preset
	}
	result, err := c.Call(ctx, "session/create", object{"request": request})
	if err != nil {
		return "", err
	}
	id := str(obj(result)["sessionId"])
	if strings.TrimSpace(id) == "" {
		return "", errProtocol
	}
	// A Host default can change between the catalog and creation. Older
	// Hosts may omit the acknowledgement for an implicit ordinary preset.
	selected := str(obj(result)["agentPreset"])
	if selected != preset && (preset != "" || InternalPreset(selected)) {
		return "", ErrChatPresetUnconfirmed
	}
	return id, nil
}

func (c *Client) SelectModel(ctx context.Context, id, provider, model, effort string) error {
	request := object{"sessionId": id, "provider": provider, "model": model}
	if effort != "" {
		request["reasoningEffort"] = effort
	}
	value, err := c.Call(ctx, "session/selectModel", object{"request": request})
	if err != nil {
		return err
	}
	// The default for future sessions is saved independently by the Host.
	selected := obj(obj(value)["selected"])
	if str(selected["provider"]) != provider || str(selected["model"]) != model ||
		effort != "" && str(selected["reasoningEffort"]) != effort {
		return errProtocol
	}
	return nil
}

func (c *Client) Rename(ctx context.Context, id, title string) error {
	_, err := c.Call(ctx, "session/rename", object{"request": object{"sessionId": id, "title": title}})
	return err
}

func (c *Client) Prompt(ctx context.Context, id, text, requestID string) error {
	return c.PromptWithImages(ctx, id, text, requestID, nil)
}

func (c *Client) PromptWithImages(ctx context.Context, id, text, requestID string, images []Image) error {
	return c.PromptWithAttachments(ctx, id, text, requestID, images, nil)
}

func (c *Client) PromptWithAttachments(ctx context.Context, id, text, requestID string, images []Image, receipts []string) error {
	send, err := c.PreparePrompt(id, text, requestID, images, receipts)
	if err != nil {
		return err
	}
	return send(ctx, "queue")
}

// PreparePrompt validates the content and pins its route before an optional
// interrupt. Whether to queue or steer depends on the outcome of that stop.
func (c *Client) PreparePrompt(id, text, requestID string, images []Image, receipts []string) (func(context.Context, string) error, error) {
	if strings.TrimSpace(text) == "" && len(images) == 0 && len(receipts) == 0 {
		return nil, errors.New("dsh/empty-prompt")
	}
	if requestID == "" {
		return nil, errors.New("dsh/missing-request-id")
	}
	content := make([]object, 0, 1+len(images)+len(receipts))
	if text != "" {
		content = append(content, object{"type": "text", "text": text})
	}
	for _, image := range images {
		part := object{"type": "image", "mediaType": image.MediaType, "data": image.Data}
		if image.Name != "" {
			part["name"] = image.Name
		}
		content = append(content, part)
	}
	for _, receipt := range receipts {
		if strings.TrimSpace(receipt) == "" {
			return nil, errFileInvalid
		}
		content = append(content, object{"type": "file", "receiptId": receipt})
	}
	child := c.route(id)
	if child.parent != "" {
		if len(receipts) != 0 {
			return nil, errFileUnsupported
		}
		if child.mode == "one-shot" {
			return nil, errors.New("subagent/not-resumable")
		}
	}
	return func(ctx context.Context, delivery string) error {
		// The inbox deduplicates requestId, not the fresh rpcId on the envelope.
		request := object{"requestId": requestID, "content": content}
		method := "session/prompt"
		if child.parent != "" {
			method = "subagents/prompt"
			request["parentSessionId"] = child.parent
			request["childSessionId"] = id
			request["mode"] = "continuable"
			request["delivery"] = delivery
		} else {
			request["sessionId"] = id
			request["mode"] = delivery
		}
		_, err := c.Call(ctx, method, object{"request": request})
		return err
	}, nil
}

func (c *Client) Cancel(ctx context.Context, id string) error {
	if child := c.route(id); child.parent != "" {
		if child.mode == "one-shot" {
			return errors.New("subagent/not-resumable")
		}
		_, err := c.Call(ctx, "subagents/interruptByParent", object{
			"parentSessionId": child.parent, "childSessionId": id, "mode": "continuable",
		})
		if EndpointAbsent(err, "subagents/interruptByParent") {
			_, err = c.Call(ctx, "subagents/interruptByUser", object{"childSessionId": id})
		}
		return err
	}
	_, err := c.Call(ctx, "session/cancel", object{"request": object{"sessionId": id}})
	return err
}

func (c *Client) CanDelete(ctx context.Context) (bool, error) {
	if c.tunnel != nil {
		return false, nil
	}
	result, err := c.Bridge(ctx, http.MethodGet, "/dsh-go/v1/sessions/deletion", nil)
	if errors.Is(err, errProtocol) {
		return false, nil
	}
	if refusal, ok := errors.AsType[*HTTPError](err); ok {
		switch refusal.Status {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			return false, nil
		}
	}
	if remote, ok := errors.AsType[*RemoteError](err); ok && remote.Code == "route-not-found" {
		return false, nil
	}
	return obj(result)["supported"] == true && obj(result)["version"] == float64(1), err
}

func (c *Client) Delete(ctx context.Context, id string) error {
	if id == "" || utf8.RuneCountInString(id) > 256 || strings.IndexFunc(id, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return errors.New("dsh/invalid-session-id")
	}
	ok, err := c.CanDelete(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("dsh/deletion-unavailable")
	}
	result, err := c.Bridge(ctx, http.MethodPost, "/dsh-go/v1/sessions/delete", object{"sessionId": id})
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		return &RemoteError{Code: remote.Code, Message: "Host refused session deletion"}
	}
	if err != nil {
		return err
	}
	if obj(result)["deleted"] != true || obj(result)["sessionId"] != id {
		return errProtocol
	}
	return nil
}
