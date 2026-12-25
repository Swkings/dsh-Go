package dsh

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestTranslationContract(t *testing.T) {
	var calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		reply := object{"ok": true}
		switch calls.Add(1) {
		case 1:
			if len(args) > 0 || r.URL.Path != "/api/cotTranslation/limits" {
				t.Error("discovery must not transmit content")
			}
			reply["value"] = object{"maxTextChars": 16, "preferences": object{"provider": "google", "targetLanguage": "auto"}, "availableProviders": []string{"bing", "google"}}
		case 2:
			if r.URL.Path != "/api/cotTranslation/translate" || !reflect.DeepEqual(args, object{"request": object{"sessionId": "chat", "text": "First paragraph.", "provider": "google", "targetLanguage": "zh"}}) {
				t.Error("wrong translation target")
			}
			reply["value"] = "第一段。"
		case 3:
			reply = object{"ok": false, "error": object{"code": "failed", "message": "private text"}}
		case 4:
			reply["value"] = object{"preferences": object{"provider": "deepseek-account"}, "availableProviders": []string{"bing"}}
		case 5:
			w.WriteHeader(404)
			return
		default:
			t.Error("unexpected fallback")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": reply})
	})
	ctx := t.Context()
	if limits, err := c.TranslationLimits(ctx); err != nil || limits == nil || *limits != (TranslationLimits{16, "google", "auto"}) {
		t.Fatal("invalid translation preferences")
	}
	if text, err := c.TranslateReasoning(ctx, "chat", "google", "zh", "First paragraph."); err != nil || text != "第一段。" {
		t.Fatal("invalid translated text")
	}
	if _, err := c.TranslateReasoning(ctx, "chat", "google", "zh", "Second paragraph"); !errors.Is(err, errTranslation) {
		t.Fatal("raw translation error escaped")
	}
	for range 2 {
		if limits, err := c.TranslationLimits(ctx); err != nil || limits != nil {
			t.Fatal("offered unavailable service")
		}
	}
}

// Probe only. The isolated Host must never contact a translation provider.
func TestTranslationEngine(t *testing.T) {
	base, token := testengine.Start(t)
	client, err := Login(t.Context(), base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	limits, err := client.TranslationLimits(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if limits == nil {
		_, err = client.Call(t.Context(), "pluginManager/setBundleEnabled", object{"name": "@deepseek-ai/dsh-experimental-cot-translation-bundle", "enabled": true})
		if err != nil {
			t.Fatal(err)
		}
		limits, err = client.TranslationLimits(t.Context())
	}
	if err != nil || limits == nil || limits.MaxTextChars <= 0 || limits.Provider == "" {
		t.Fatal("no translation preferences", err)
	}
}
