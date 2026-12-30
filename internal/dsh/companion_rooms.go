package dsh

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

const fullCompanionPreset = "dsh-go-companion-full"

var (
	errFullUnavailable = errors.New("companion/full-unavailable")
	errWrongRoom       = errors.New("companion/wrong-session")
	errPhoneRoom       = errors.New("companion/phone-bound")
)

func roomFailure(err error) error {
	if errors.Is(err, ErrChatPresetUnconfirmed) || EndpointAbsent(err, "agentPresets/list") {
		return errFullUnavailable
	}
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		switch remote.Code {
		case "companion/not-found", "companion/unavailable", "gateway/method-not-found", "gateway/not-found":
			return errFullUnavailable
		case "companion/wrong-session", "companion/session-unavailable", "session/not-found":
			return errWrongRoom
		}
	}
	return companionFailure(err)
}

// A notification identifies a session, never a memory store. Pin the current
// store on the first read and run the same checks as an explicit room open.
func (c *Client) CheckAlertRoom(ctx context.Context, id string) error {
	_, err := c.companionRooms(ctx, "openRoom", "", id)
	return err
}

// The authenticated bridge owns the store and the room. A room picker never
// adopts a phone archive, changes the permission policy or posts a prompt.
func (c *Client) companionRooms(ctx context.Context, op, storeID, id string) (object, error) {
	if c.paired || c.tunnel != nil {
		return nil, errFullUnavailable
	}
	if op == "openRoom" && strings.TrimSpace(id) == "" {
		return nil, errors.New("companion/invalid-request")
	}
	state, err := c.companion(ctx, http.MethodGet, "", storeID, nil)
	if err != nil {
		return nil, err
	}
	storeID = str(state["storeId"])
	catalog, err := c.Call(ctx, "agentPresets/list", nil)
	if err != nil {
		return nil, roomFailure(err)
	}
	if !slices.ContainsFunc(list(obj(catalog)["presets"]), func(raw any) bool {
		p := obj(raw)
		return p["id"] == fullCompanionPreset && p["broken"] == nil
	}) {
		return nil, errFullUnavailable
	}

	var result object
	switch op {
	case "rooms":
		rooms, err := c.roomCandidates(ctx, "")
		if err != nil {
			return nil, err
		}
		result = object{"rooms": rooms}
	case "openRoom":
		if _, err = c.roomCandidates(ctx, id); err != nil {
			return nil, err
		}
	case "createRoom":
		// A refusal or mismatched acknowledgement must not retry as a plain chat.
		id, err = c.createSession(ctx, "", "", fullCompanionPreset)
		if err != nil {
			return nil, roomFailure(err)
		}
	}
	if op != "rooms" {
		// An explicit open or create may precede the drawer's first list.
		// Remember the preset, never the access decision.
		c.mu.Lock()
		if c.rooms == nil {
			c.rooms = make(map[string]roomHint)
		}
		c.rooms[id] = fullRoom
		c.mu.Unlock()
		if err := c.checkRoom(ctx, id); err != nil {
			return nil, err
		}
		result = object{"sessionId": id}
	}
	if _, err := c.companion(ctx, http.MethodGet, "", storeID, nil); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) checkRoom(ctx context.Context, id string) error {
	const path = companionPath + "/prompt-context?sessionId="
	value, err := c.Bridge(ctx, http.MethodGet, path+url.QueryEscape(id), nil)
	if err != nil {
		return roomFailure(err)
	}
	cap := obj(value)
	if cap["sessionId"] != id {
		return errWrongRoom
	}
	revision, ok := integer(cap["profileRevision"])
	if cap["v"] != 1.0 || cap["supported"] != true || str(cap["instanceId"]) == "" || !ok || revision < 0 {
		return errFullUnavailable
	}
	switch cap["memoryMode"] {
	case "phone":
		return errPhoneRoom
	case "query", "automatic":
		return nil
	case nil:
		// Earlier Hosts used query memory and omitted the mode.
		if _, present := cap["memoryMode"]; !present {
			return nil
		}
	}
	return errFullUnavailable
}

// Listing uses cold projections. Only an explicit open resolves the Agent.
// Re-read its preset even if session/list already supplied a cached one.
func (c *Client) roomCandidates(ctx context.Context, target string) ([]object, error) {
	value, err := c.Call(ctx, "session/list", object{"_request": object{}})
	if err != nil {
		return nil, roomFailure(err)
	}
	rows := list(obj(value)["items"])
	if rows == nil {
		return nil, errProtocol
	}
	if target != "" {
		for _, raw := range rows {
			if row := obj(raw); row["sessionId"] == target {
				_, err := c.roomSummary(ctx, row, true)
				return nil, err
			}
		}
		return nil, errWrongRoom
	}
	// As in the original picker, an unreadable cold session doesn't hide
	// unrelated rooms. Bound the number of concurrent projection reads.
	rooms := make([]object, len(rows))
	var wg sync.WaitGroup
	workers := min(len(rows), 4)
	for start := range workers {
		wg.Go(func() {
			for i := start; i < len(rows) && ctx.Err() == nil; i += workers {
				rooms[i], _ = c.roomSummary(ctx, obj(rows[i]), false)
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rooms = slices.DeleteFunc(rooms, func(room object) bool { return room == nil })
	slices.SortStableFunc(rooms, func(a, b object) int { return cmp.Compare(b["updatedAt"].(int64), a["updatedAt"].(int64)) })
	return rooms, nil
}

func (c *Client) roomSummary(ctx context.Context, row object, opening bool) (object, error) {
	id := str(row["sessionId"])
	if id == "" || row["origin"] == "side" || row["origin"] == "subagent" || row["parentSessionId"] != nil {
		return nil, errWrongRoom
	}
	hints := obj(row["projections"])
	values := obj(hints["values"])
	if hints["kind"] == "migration-required" || values["subagent"] != nil || values["agentPreset"] != nil && values["agentPreset"] != fullCompanionPreset {
		return nil, errWrongRoom
	}
	title := str(values["title"])
	if opening || values["agentPreset"] == nil || strings.TrimSpace(title) == "" {
		snapshot, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
		if err != nil {
			return nil, roomFailure(err)
		}
		values = obj(obj(snapshot)["values"])
		if obj(snapshot)["kind"] == "migration-required" || values["agentPreset"] != fullCompanionPreset || values["subagent"] != nil {
			return nil, errWrongRoom
		}
		title = cmp.Or(str(values["title"]), title)
	}
	at, _ := integer(row["updatedAt"])
	return object{"id": id, "title": title, "updatedAt": at, "running": row["running"] == true, "blank": row["blank"] == true}, nil
}
