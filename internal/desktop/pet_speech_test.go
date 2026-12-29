package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

type petSpeechHost struct {
	s               *Service
	port            int
	catalog         atomic.Value
	checks, uploads atomic.Int32
	hold            func(context.Context)
}

func petVoiceCatalog() commandObject {
	return commandObject{
		"selection": commandObject{"providerId": "cloud", "language": "zh"},
		"providers": []commandObject{
			{"id": "cloud", "location": "cloud"},
			{"id": "sensevoice-local", "location": "host-local", "preparation": commandObject{"phase": "standby"}},
		},
		"maxAudioBytes": len(silentWave()),
	}
}

// Only a loopback test driver, a synthetic 300 ms silent frame and an in-memory
// transcript. Fail any attempt to probe the cloud bridge or create/send a chat.
func newPetSpeechHost(t *testing.T, hold func(context.Context)) *petSpeechHost {
	t.Helper()
	h := &petSpeechHost{hold: hold}
	h.catalog.Store(petVoiceCatalog())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
			return
		}
		var rpc struct {
			ID      string `json:"rpcId"`
			Payload struct {
				Args struct {
					Request struct{ AudioBase64, ProviderID, Language string }
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("invalid RPC")
			return
		}
		var value any
		switch r.URL.Path {
		case "/api/speech/catalog":
			h.checks.Add(1)
			value = h.catalog.Load()
		case "/api/speech/transcribe":
			h.uploads.Add(1)
			req := rpc.Payload.Args.Request
			if req.AudioBase64 != base64.StdEncoding.EncodeToString(silentWave()) || req.ProviderID != "sensevoice-local" || req.Language != "zh" {
				t.Error("wrong speech route or recording")
			}
			if h.hold != nil {
				h.hold(r.Context())
			}
			value = commandObject{"text": "  测试🐋 "}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(commandObject{"type": "server-response", "rpcId": rpc.ID, "result": commandObject{"ok": true, "value": value}})
	}))
	t.Cleanup(server.Close)
	h.port, _ = strconv.Atoi(server.URL[len("http://127.0.0.1:"):])
	h.s = NewWithPlatform(nil, func(_ context.Context, action string) (string, error) {
		if action != "credentials" {
			t.Error("unexpected engine action")
		}
		return fmt.Sprintf(`{"phase":"ready","port":%d,"token":"fixture"}`, h.port), nil
	}, Platform{})
	t.Cleanup(func() { h.s.ServiceShutdown() })
	if _, err := h.s.ConnectMobile(t.Context()); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *petSpeechHost) call(t *testing.T, action, ticket string) mobile.PetAskReply {
	req := mobile.PetAskRequest{Action: action, Offer: ticket}
	if action == "transcribe" {
		req.Audio = base64.StdEncoding.EncodeToString(silentWave())
	}
	return h.s.petAsk(t.Context(), req)
}

func TestPetSpeechLocalOnly(t *testing.T) {
	h := newPetSpeechHost(t, nil)
	ask := h.call(t, "new", "")
	if !ask.Dictation || ask.Offer == "" || h.checks.Load() != 0 {
		t.Fatal("dictation should be available without probing")
	}
	call := func(action string) mobile.PetAskReply { return h.call(t, action, ask.Offer) }
	if call("transcribe").Issue != "stale" || call("appendSpeech").CanAppend || h.checks.Load() != 0 {
		t.Fatal("accepted before handoff")
	}
	if call("speech").SpeechFrames != 3 || h.checks.Load() != 1 || h.uploads.Load() != 0 {
		t.Fatal("incorrect preflight")
	}
	for _, action := range []string{"speech", "send", "respond", "computers", "appendSpeech"} {
		if call(action).Issue != "stale" {
			t.Fatalf("accepted old or premature action %s", action)
		}
	}
	if got := call("transcribe"); got.Transcript != "测试🐋" || h.uploads.Load() != 1 || h.checks.Load() != 2 {
		t.Fatal("wrong local transcript", got.Issue)
	}
	if call("transcribe").Issue != "stale" || h.call(t, "appendSpeech", "other").CanAppend {
		t.Fatal("replay or wrong draft")
	}
	if !call("appendSpeech").CanAppend || call("appendSpeech").CanAppend || h.uploads.Load() != 1 {
		t.Fatal("append should only be approved once")
	}
	// A manual connection to the very same loopback server is not the embedded phone engine.
	if _, err := h.s.Connect(t.Context(), fmt.Sprintf("http://127.0.0.1:%d/?token=fixture", h.port)); err != nil {
		t.Fatal(err)
	}
	remote := h.call(t, "new", "")
	if remote.Dictation || h.call(t, "speech", remote.Offer).Issue != "stale" || h.checks.Load() != 2 {
		t.Fatal("manual connection probed or trusted as phone")
	}
}

func TestPetSpeechRevalidate(t *testing.T) {
	for _, kind := range []string{"wrong-location", "model-missing", "not-ready", "language", "duplicate", "too-short", "invalid-audio", "pending", "other-chat", "reconnect", "close"} {
		t.Run(kind, func(t *testing.T) {
			h := newPetSpeechHost(t, nil)
			ticket := h.call(t, "new", "").Offer
			call := func(action string) mobile.PetAskReply { return h.call(t, action, ticket) }
			if kind == "pending" {
				h.s.petAsks.active.pending = &mobile.PetPending{Kind: "approval"}
				if call("speech").Issue != "stale" || h.checks.Load() != 0 {
					t.Fatal("pending approval allowed speech")
				}
				return
			}
			if call("speech").SpeechFrames != 3 {
				t.Fatal("preflight")
			}
			cat := petVoiceCatalog()
			providers := cat["providers"].([]commandObject)
			switch kind {
			case "wrong-location":
				providers[1]["location"] = "cloud"
			case "model-missing":
				cat["providers"] = providers[:1]
			case "not-ready":
				providers[1]["preparation"] = commandObject{"phase": "downloading"}
			case "language":
				cat["selection"].(commandObject)["language"] = "es"
			case "duplicate":
				cat["providers"] = append(providers, providers[1])
			case "too-short":
				cat["maxAudioBytes"] = len(silentWave()) - 1
			case "invalid-audio":
				if h.s.petAsk(t.Context(), mobile.PetAskRequest{Action: "transcribe", Offer: ticket, Audio: "broken"}).Issue == "" {
					t.Fatal("malformed audio accepted")
				}
			case "other-chat":
				ctx, cancel := context.WithCancel(t.Context())
				st := &stream{ctx: ctx, cancel: cancel}
				h.s.streams["chat"] = st
				h.s.updateChatScope(st, "changed", "snapshot")
			case "reconnect":
				if _, err := h.s.ConnectMobile(t.Context()); err != nil {
					t.Fatal(err)
				}
			case "close":
				call("close")
			}
			h.catalog.Store(cat)
			if result := call("transcribe"); result.Issue == "" || result.Transcript != "" || h.uploads.Load() != 0 || call("appendSpeech").CanAppend {
				t.Fatal("stale, unauthorized or unavailable recording was processed")
			}
		})
	}
}

func TestPetSpeechCancelled(t *testing.T) {
	for _, kind := range []string{"close", "switch", "before-append"} {
		t.Run(kind, func(t *testing.T) {
			started := make(chan struct{})
			finish := make(chan struct{})
			h := newPetSpeechHost(t, func(ctx context.Context) {
				close(started)
				select {
				case <-finish:
				case <-ctx.Done():
				}
			})
			ticket := h.call(t, "new", "").Offer
			if h.call(t, "speech", ticket).SpeechFrames != 3 {
				t.Fatal("preflight")
			}
			done := make(chan mobile.PetAskReply, 1)
			go func() { done <- h.call(t, "transcribe", ticket) }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				close(finish)
				t.Fatal("transcription did not start")
			}
			switch kind {
			case "close":
				h.call(t, "close", ticket)
			case "switch":
				h.s.Disconnect()
			}
			close(finish)
			result := <-done
			if kind == "before-append" {
				if result.Transcript == "" {
					t.Fatal("missing preview")
				}
				if _, err := h.s.ConnectMobile(t.Context()); err != nil {
					t.Fatal(err)
				}
			} else if result.Transcript != "" || result.Issue != "stale" {
				t.Fatal("late response escaped")
			}
			if h.call(t, "appendSpeech", ticket).CanAppend {
				t.Fatal("appended to changed host")
			}
		})
	}
}
