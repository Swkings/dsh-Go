package dsh

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/Swkings/dsh-Go/internal/remote"
)

func TestChatAlertsPromptRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newAlerts(t, func(method string, args object) object {
			if method == "session/list" {
				return alertOK(object{"items": []object{
					{"sessionId": "normal", "running": false},
					{"sessionId": "room", "running": false, "projections": object{"values": object{"agentPreset": fullCompanionPreset}}},
					{"sessionId": "helper", "running": false, "origin": "side"},
				}})
			}
			if method != "session/prompt" {
				t.Error("rejection must not poll history or resubmit")
			}
			return object{"ok": false, "error": object{"code": "session/agent-busy", "message": "private details"}}
		}, false)
		ctx := t.Context()
		for _, id := range []string{"room", "helper", "normal"} {
			err := f.c.Prompt(ctx, id, "private", "req")
			if err == nil {
				t.Fatal("lost the original refusal")
			}
			f.c.ReportPromptRefusal(ctx, id, "req", err)
		}
		f.expect(ChatAlert{Kind: "failed", SessionID: "normal", ID: "rejected:req"})
		f.edge("removed", "normal")
		f.expect(ChatAlert{Kind: "gone", SessionID: "normal", ID: "rejected:req"})
		canceled, stop := context.WithCancel(ctx)
		stop()
		f.c.ReportPromptRefusal(canceled, "other", "req", &HTTPError{401})
		f.c.ReportPromptRefusal(ctx, "normal", "late", &HTTPError{403})
		f.expect()
	})
}

func TestChatAlertsPromptDecision(t *testing.T) {
	args := object{"request": object{"sessionId": "chat", "requestId": "r"}}
	rejected := func(code string, details object) object {
		return object{"ok": false, "error": object{"code": code, "details": details}}
	}
	decision := func(code string, details object) error {
		return callRejection("session/prompt", args, rejected(code, details))
	}
	for _, err := range []error{
		&HTTPError{401}, &HTTPError{403}, &remote.Refused{Endpoint: "session/prompt", Code: "METHOD_NOT_ALLOWED"},
		decision("session/attachment-invalid", nil), decision("session/agent-busy", object{"sessionId": "chat"}), decision("gateway/forbidden", nil),
	} {
		if !promptRefusal(err) {
			t.Error("lost explicit refusal")
		}
	}
	ambiguous := rejected("session/agent-busy", nil)
	ambiguous["value"] = object{"accepted": true}
	for _, err := range []error{
		&HTTPError{502}, &HTTPError{408}, context.Canceled, context.DeadlineExceeded, errDisconnected, errProtocol,
		&remote.Refused{Endpoint: "session/create", Code: "METHOD_NOT_ALLOWED"},
		remoteError(rejected("session/agent-busy", nil)["error"]), // uncorrelated rpcId
		decision("gateway/forbidden", object{"endpoint": "session/create"}),
		decision("gateway/internal", nil), decision("gateway/cancelled", nil), decision("RESPONSE_TOO_LARGE", nil),
		decision("session/not-found", object{"sessionId": "another"}), decision("session/agent-busy", object{"requestId": "another"}),
		callRejection("session/prompt", args, ambiguous), callRejection("session/create", args, rejected("session/agent-busy", nil)),
	} {
		if promptRefusal(err) {
			t.Error("unknown outcome misreported as a rejection")
		}
	}
}
