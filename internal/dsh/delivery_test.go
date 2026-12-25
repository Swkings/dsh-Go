package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Read the actual insertion, not just the admission ACK. The isolated Host
// can claim a message before the caller has time to query its inbox.
func TestDeliveryEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("login failed")
	}
	defer c.Close()
	for mode, slot := range map[string]string{"steer": "next-step", "queue": "next-turn"} {
		id, err := c.Create(ctx, "", "")
		if err != nil {
			t.Fatal("create failed")
		}
		requestID := uuid()
		send, err := c.PreparePrompt(id, "local test", requestID, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := send(ctx, mode); err != nil {
				t.Fatalf("%s admission failed", mode)
			}
		}
		var matches int
		read := errors.New("snapshot")
		err = c.stream(ctx, "session/follow", object{"request": object{"address": c.address(id), "maxMessages": 100}}, nil, "", func(d delivery) error {
			for _, row := range list(obj(d.item)["records"]) {
				event := obj(obj(row)["event"])
				if event["type"] != "agent/inbox/spliced" {
					continue
				}
				data := obj(event["data"])
				for _, entry := range list(data["inserted"]) {
					if obj(obj(entry)["source"])["rpcId"] == requestID {
						matches++
						if data["target"] != slot {
							t.Errorf("%s entered the wrong inbox", mode)
						}
					}
				}
			}
			return read
		})
		if !errors.Is(err, read) || matches != 1 {
			t.Fatalf("%s: expected one durable insertion, got %d", mode, matches)
		}
	}

	// This local profile has no agent tree. The current Host should accept a
	// no-op interrupt and refuse delivery at membership, not request parsing.
	child := "session-" + uuid()
	c.mu.Lock()
	c.routes = map[string]subagent{child: {"session-" + uuid(), "continuable"}}
	c.mu.Unlock()
	if err := c.Cancel(ctx, child); err != nil {
		if remote, ok := errors.AsType[*RemoteError](err); ok {
			t.Fatal("child interruption failed", remote.Code)
		}
		t.Fatal("child interruption failed")
	}
	send, err := c.PreparePrompt(child, "local test", uuid(), nil, nil)
	if err != nil {
		t.Fatal("could not prepare a child prompt")
	}
	if remote, ok := errors.AsType[*RemoteError](send(ctx, "steer")); !ok {
		t.Fatal("missing child should be refused")
	} else if remote.Code != "subagent/not-resumable" && remote.Code != "subagent/unauthorized" {
		t.Fatal("unexpected child refusal", remote.Code)
	}

}

func TestDeliverySubagent(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		req := obj(args["request"])
		if r.URL.Path != "/api/subagents/prompt" || req["childSessionId"] != "child" || req["parentSessionId"] != "parent" ||
			req["delivery"] != req["requestId"] || req["mode"] != "continuable" || req["sessionId"] != nil ||
			obj(list(req["content"])[0])["type"] != "image" {
			t.Error("subagent route, mode or content lost")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
	})
	c.routes = map[string]subagent{"child": {"parent", "continuable"}, "shot": {"parent", "one-shot"}}
	for _, mode := range []string{"steer", "queue"} {
		send, err := c.PreparePrompt("child", "", mode, []Image{{Data: "AA==", MediaType: "image/png"}}, nil)
		if err != nil || send(t.Context(), mode) != nil {
			t.Fatal("subagent delivery failed")
		}
	}
	if _, err := c.PreparePrompt("child", "", "stable", nil, []string{"receipt"}); !errors.Is(err, errFileUnsupported) {
		t.Fatal("accepted files on routed child")
	}
	if _, err := c.PreparePrompt("shot", "message", "stable", nil, nil); err == nil || err.Error() != "subagent/not-resumable" {
		t.Fatal("accepted a one-shot child")
	}
}
