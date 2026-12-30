package dsh

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestChatAlertsRecoverOffline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists := 0
		f := newAlerts(t, func(method string, args object) object {
			switch method {
			case "session/list":
				lists++
				return alertOK(object{"items": []object{{"sessionId": "s", "running": lists == 1}}})
			case "session/projections":
				return alertOK(object{"asOfSeq": 15})
			case "session/page":
				return alertPage(15, "completed", "")
			}
			return nil
		}, false)
		rpc := f.c.http.Transport
		var calls atomic.Int32
		f.c.http.Transport = panelTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/remote.mux" {
				return rpc.RoundTrip(r)
			}
			calls.Add(1)
			return nil, io.ErrUnexpectedEOF
		})
		f.c.mu.Lock()
		close(f.m.done)
		f.c.mux = nil
		f.c.mu.Unlock()
		f.expect(ChatAlert{Kind: "reset"})
		for i, delay := range []time.Duration{250, 500, 1000, 2000, 4000, 8000, 10000, 10000} {
			time.Sleep(delay * time.Millisecond)
			f.expect()
			if int(calls.Load()) != i+1 {
				t.Fatalf("attempt %d lost or retried too early", i+1)
			}
		}
		// Another subscriber has already restored the mux. Reuse it and
		// reconcile the turn that was running before the outage.
		f.c.mu.Lock()
		f.m = alertMux()
		f.c.mux = f.m
		f.c.mu.Unlock()
		time.Sleep(10 * time.Second)
		f.expect(ChatAlert{Kind: "completed", SessionID: "s", ID: "s@15"})
		if calls.Load() != 8 || lists != 2 {
			t.Fatal("did not reuse the recovered mux")
		}
	})
}

func TestChatAlertsRejectNewDial(t *testing.T) {
	for _, status := range []int{401, 403} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := profileClient(t, nil)
				calls := 0
				c.http.Transport = panelTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					return &http.Response{StatusCode: status, Body: http.NoBody}, nil
				})
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				err := c.WatchChatAlerts(ctx, func(ChatAlert) { t.Error("emitted without ready") })
				refusal, ok := errors.AsType[*HTTPError](err)
				if !ok || refusal.Status != status || calls != 1 {
					t.Fatal("authorization refusal was lost or retried")
				}
			})
		})
	}
}

func TestChatAlertsWaitForAncestry(t *testing.T) {
	for _, mode := range []string{"listed", "fallback", "retired"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				f := newAlerts(t, func(method string, args object) object {
					if method != "session/list" {
						t.Error("unexpected RPC")
					}
					<-release
					if mode == "fallback" {
						return nil
					}
					return alertOK(object{"items": []object{
						{"sessionId": "leaf", "origin": "subagent", "parentSessionId": "child", "running": false},
						{"sessionId": "child", "origin": "subagent", "parentSessionId": "root", "running": false},
						{"sessionId": "root", "running": false},
					}})
				}, false)
				if mode == "fallback" {
					f.c.mu.Lock()
					f.c.routes = map[string]subagent{"leaf": {parent: "root"}}
					f.c.mu.Unlock()
				}
				f.edge("status", "leaf", true)
				ask := func(id string) ChatAlert {
					f.m.hostEvent(t.Context(), object{"type": "waterfall", "event": "approval/request", "eventId": id, "agentId": id})
					return ChatAlert{Kind: "approval", ID: id, SessionID: id, Request: f.m.pending[id].EventID}
				}
				child := ask("leaf")
				f.edge("added", object{"sessionId": "known"})
				main := ask("known")
				time.Sleep(800 * time.Millisecond)
				f.expect(main)
				if mode == "retired" {
					f.m.hostEvent(t.Context(), object{"type": "cancel", "eventId": "leaf"})
				}
				close(release)
				if mode == "retired" {
					f.expect()
				} else {
					child.RootID = "root"
					f.expect(child)
				}
				f.edge("status", "leaf", true)
				f.expect()
			})
		})
	}
}
