package dsh

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

// Mirrors app/test/notify/turn_end_race_test.dart. The old request can
// complete even after the next running edge, removal or generation change.
func TestChatAlertsIdleRace(t *testing.T) {
	for _, change := range []string{"running", "next", "removed", "duplicate", "reconnect", "cancel"} {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := make(chan struct{})
				pages, lists := 0, 0
				f := newAlerts(t, func(method string, args object) object {
					switch method {
					case "session/list":
						lists++
						return alertOK(object{"items": []object{{"sessionId": "s", "running": lists == 1}}})
					case "session/projections":
						return alertOK(object{"asOfSeq": 18})
					case "session/page":
						pages++
						if pages == 1 {
							<-first
							return alertPage(8, "error", "")
						}
						return alertPage(18, "completed", "")
					}
					t.Error("unexpected RPC")
					return nil
				}, false)
				f.edge("status", "s", false)
				f.expect()
				if pages != 1 {
					t.Fatal("missing pending read")
				}
				switch change {
				case "running":
					f.edge("status", "s", true)
				case "next":
					f.edge("status", "s", true)
					f.edge("status", "s", false)
				case "removed":
					f.edge("removed", "s")
				case "duplicate":
					f.edge("status", "s", false)
				case "reconnect":
					f.reconnect()
				case "cancel":
					f.cancel()
				}
				synctest.Wait()
				close(first)
				switch change {
				case "next", "reconnect":
					f.expect(ChatAlert{Kind: "completed", SessionID: "s", ID: "s@18"})
				case "duplicate":
					f.expect(ChatAlert{Kind: "failed", SessionID: "s", ID: "s@8"})
				default:
					f.expect()
				}
			})
		})
	}
}

func TestChatAlertsLateSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		reads, lists := 0, 0
		f := newAlerts(t, func(method string, args object) object {
			switch method {
			case "session/list":
				lists++
				if lists == 2 {
					<-release
				}
				return alertOK(object{"items": []object{{"sessionId": "s", "running": false, "updatedAt": lists}}})
			case "session/projections":
				reads++
				return alertOK(object{"asOfSeq": 12})
			case "session/page":
				return alertPage(12, "completed", "")
			}
			return nil
		}, false)
		f.reconnect()
		f.edge("status", "s", true)
		close(release)
		f.expect()
		if reads != 0 {
			t.Fatal("delayed list overrode a running edge")
		}
		f.edge("status", "s", false)
		f.expect(ChatAlert{Kind: "completed", SessionID: "s", ID: "s@12"})
	})
}

func TestChatAlertsRetries(t *testing.T) {
	for _, mode := range []string{"retry", "permanent", "interrupted", "exhausted", "newer-start", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads, lists := 0, 0
				f := newAlerts(t, func(method string, args object) object {
					switch method {
					case "session/list":
						lists++
						return alertOK(object{"items": []object{{"sessionId": "s", "running": lists == 1}}})
					case "session/projections":
						reads++
						if lists == 1 {
							switch mode {
							case "permanent":
								return object{"ok": false, "error": object{"code": "session/not-found"}}
							case "exhausted", "interrupted":
								return object{"ok": false, "error": object{"code": "gateway/internal"}}
							case "retry":
								if reads == 1 {
									return nil
								}
								if reads == 2 {
									return object{"ok": false, "error": object{"code": "host/busy", "details": object{"retryable": true}}}
								}
							}
						}
						return alertOK(object{"asOfSeq": 12})
					case "session/page":
						if mode == "newer-start" {
							return alertOK(object{"records": []object{
								{"event": object{"seq": 8, "type": "turn/end", "data": object{"reason": object{"kind": "error"}}}},
								{"event": object{"seq": 9, "type": "turn/start"}},
							}})
						}
						return alertPage(12, "completed", "")
					}
					return nil
				}, false)
				if mode == "timeout" {
					transport := f.c.http.Transport
					f.c.http.Transport = panelTransport(func(r *http.Request) (*http.Response, error) {
						if r.URL.Path == "/api/session/projections" && reads == 0 {
							reads++
							<-r.Context().Done()
							return nil, r.Context().Err()
						}
						return transport.RoundTrip(r)
					})
				}
				f.edge("status", "s", false)
				f.expect()
				if mode == "interrupted" {
					f.edge("status", "s", true)
				}
				time.Sleep(10 * time.Second)
				expected := ChatAlert{Kind: "completed", SessionID: "s", ID: "s@12"}
				switch mode {
				case "interrupted", "newer-start", "permanent":
					f.expect()
					if mode != "interrupted" {
						f.reconnect()
						f.expect()
					}
					if reads != 1 {
						t.Fatal("retired or permanent request retried")
					}
				case "exhausted":
					f.expect()
					if reads != 4 {
						t.Fatal("incorrect retry limit")
					}
					f.reconnect()
					f.expect(expected)
				default:
					f.expect(expected)
					f.reconnect()
					f.expect()
				}
			})
		})
	}
}

func TestChatAlertsComputer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists := 0
		f := newAlerts(t, func(method string, args object) object {
			switch method {
			case "session/list":
				lists++
				return alertOK(object{"items": []object{
					{"sessionId": "cold", "running": false, "updatedAt": 3},
					{"sessionId": "live", "running": false, "updatedAt": lists, "agentAvailable": true},
				}})
			case "session/projections":
				return alertOK(object{"asOfSeq": 18})
			case "session/page":
				id := obj(obj(args["request"])["address"])["sessionId"]
				seq := 8
				if id == "cold" && lists > 2 {
					seq = 18
				}
				return alertPage(seq, "completed", "")
			}
			return nil
		}, true)
		f.expect()
		f.reconnect()
		f.expect(ChatAlert{Kind: "completed", SessionID: "live", ID: "live@8"})
		time.Sleep(15 * time.Second)
		f.expect(ChatAlert{Kind: "completed", SessionID: "cold", ID: "cold@18"})
		time.Sleep(15 * time.Second)
		f.expect()
	})
}
