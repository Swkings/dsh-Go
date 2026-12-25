package dsh

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Isolated profile: never prepare a model, upload audio or call a cloud API.
func TestSpeechEngine(t *testing.T) {
	base, token := testengine.Start(t)
	c, err := Login(t.Context(), base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cat, err := c.SpeechCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c.SpeechBridge(t.Context()) == "ready" {
		t.Fatal("unexpected credential in isolated profile")
	}
	if cat == nil {
		bundles, err := c.Call(t.Context(), "pluginManager/listBundles", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range list(bundles) {
			name := str(obj(entry)["name"])
			if name != "@deepseek-ai/dsh-experimental-voice-input-bundle" || obj(entry)["optional"] != true {
				continue
			}
			receipt, err := c.Call(t.Context(), "pluginManager/setBundleEnabled", object{"name": name, "enabled": true})
			if err != nil {
				t.Fatal(err)
			}
			t.Log("speech bundle", name, str(obj(receipt)["application"]))
			cat, err = c.SpeechCatalog(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if obj(receipt)["application"] == "applied" && cat == nil {
				t.Fatal("speech bundle applied but still unavailable")
			}
			break
		}
		if cat == nil {
			t.Log("optional speech bundle not served by isolated profile")
			return
		}
	}
	if err := c.SpeechConfigure(t.Context(), "sensevoice-local", "zh"); err != nil {
		t.Fatal("configure isolated profile", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err = c.SpeechFollow(ctx, func(snapshot *SpeechCatalog) {
		if len(snapshot.Providers) != len(cat.Providers) || snapshot.MaxAudioBytes != cat.MaxAudioBytes {
			t.Error("follow not a full catalog")
		}
		if snapshot.Selection.ProviderID != "sensevoice-local" || snapshot.Selection.Language != "zh" {
			t.Error("configuration did not reach follow")
		}
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("speech follow did not deliver a snapshot", err)
	}
}

// A zero-filled 300 ms boundary input, only used by the local protocol fixture.
func silentWave() []byte {
	data := make([]byte, 44+9600)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for offset, field := range map[int]int{4: len(data) - 8, 16: 16, 24: 16000, 28: 32000, 40: len(data) - 44} {
		binary.LittleEndian.PutUint32(data[offset:], uint32(field))
	}
	for offset, field := range map[int]int{20: 1, 22: 1, 32: 2, 34: 16} {
		binary.LittleEndian.PutUint16(data[offset:], uint16(field))
	}
	return data
}

func TestSpeechWave(t *testing.T) {
	encode := base64.StdEncoding.EncodeToString
	wav := silentWave()
	if _, err := speechWave(encode(wav), len(wav), 0.3); err != nil {
		t.Fatal(err)
	}
	for _, frame := range [][]byte{nil, wav[:44], wav[:len(wav)-2], append(wav, 0, 0)} {
		if _, err := speechWave(encode(frame), 4<<20, 120); err == nil {
			t.Error("accepted truncated or padded audio")
		}
	}
	for _, offset := range []int{0, 4, 8, 12, 16, 20, 22, 24, 28, 32, 34, 36, 40} {
		wav[offset] ^= 1
		if _, err := speechWave(encode(wav), 4<<20, 120); err == nil {
			t.Error("did not validate WAV field at", offset)
		}
		wav[offset] ^= 1
	}
	if _, err := speechWave(encode(wav), len(wav)-1, 120); err == nil {
		t.Error("byte limit ignored")
	}
	if _, err := speechWave(encode(wav), 4<<20, 0.299); err == nil {
		t.Error("duration limit ignored")
	}
}

func TestSpeechProtocol(t *testing.T) {
	const model = "sensevoice-local"
	const source = "https://huggingface.co"
	wav := base64.StdEncoding.EncodeToString(silentWave())
	var writes atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		var want object
		var result any
		switch r.URL.Path {
		case "/api/speech/catalog":
			want = object{}
			result = object{
				"providers": []object{{"id": model, "location": "host-local", "downloadSources": []string{source, source + "?private=value"}}},
				"selection": object{"providerId": model, "language": "zh", "mode": "auto"},
			}
		case "/api/speech/prepare":
			want = object{"providerId": model, "options": object{"downloadSource": source}}
		case "/api/speech/cancelPreparation":
			want = object{"providerId": model}
		case "/api/speech/configure":
			want = object{"patch": object{"providerId": model, "language": "zh"}}
		case "/api/speech/transcribe":
			writes.Add(1)
			want = object{"request": object{"audioBase64": wav, "providerId": model, "language": "zh"}}
			result = object{"text": " 语音草稿 ", "audioSeconds": 0.3}
		default:
			t.Error("unexpected action")
		}
		if !reflect.DeepEqual(args, want) {
			t.Error("unexpected payload", r.URL.Path)
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": result}})
	})
	ctx := t.Context()
	cat, err := c.SpeechCatalog(ctx)
	if err != nil || cat == nil || len(cat.Providers) != 1 || len(cat.Providers[0].DownloadSources) != 1 || cat.Providers[0].Preparation.Phase != "ready" || cat.MaxAudioBytes != 4<<20 || cat.MaxDurationSeconds != 120 {
		t.Fatal("invalid catalog", err)
	}
	if err := c.SpeechPrepare(ctx, model, source); err != nil {
		t.Fatal(err)
	}
	if err := c.SpeechCancelPreparation(ctx, model); err != nil {
		t.Fatal(err)
	}
	if err := c.SpeechConfigure(ctx, model, "zh"); err != nil {
		t.Fatal(err)
	}
	for _, sel := range [][3]string{{model, "cloud", "zh"}, {"other", "host-local", "zh"}, {model, "host-local", "en"}} {
		if _, err := c.SpeechTranscribe(ctx, sel[0], sel[1], sel[2], wav); !errors.Is(err, ErrSpeechChanged) {
			t.Fatal("selection drift accepted", err)
		}
	}
	if _, err := c.SpeechTranscribe(ctx, model, "host-local", "zh", ""); err == nil {
		t.Fatal("empty input accepted")
	}
	text, err := c.SpeechTranscribe(ctx, model, "host-local", "zh", wav)
	if err != nil || text != "语音草稿" || writes.Load() != 1 {
		t.Fatal("transcription failed, duplicated, or submitted without authorization", err)
	}
}

func TestSpeechBridge(t *testing.T) {
	var writes atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case speechBridgePath:
			if r.Method != "GET" {
				t.Error("wrong probe method")
			}
			io.WriteString(w, `{"v":1,"credential":"account"}`)
		case speechBridgePath + "/asr":
			writes.Add(1)
			buf, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.Header.Get("Content-Type") != "audio/wav" || !reflect.DeepEqual(buf, silentWave()) {
				t.Error("wrong bridge request")
			}
			io.WriteString(w, `{"text":"  test  ","duration_ms":300}`)
		default:
			t.Error("unexpected fallback")
		}
	})
	if c.SpeechBridge(t.Context()) != "ready" || writes.Load() != 0 {
		t.Fatal("probe had side effects")
	}
	text, err := c.SpeechTranscribe(t.Context(), "deepseek", "bridge", "", base64.StdEncoding.EncodeToString(silentWave()))
	if err != nil || text != "test" || writes.Load() != 1 {
		t.Fatal("bridge ASR failed", err)
	}
}

func TestSpeechCatalogFailures(t *testing.T) {
	for _, status := range []int{404, 403} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
		cat, err := c.SpeechCatalog(t.Context())
		if cat != nil || (err == nil) != (status == 404) {
			t.Error("wrong optional endpoint handling", status)
		}
	}
	cat, err := speechCatalog(object{"providers": []object{{"id": "provider", "preparation": object{"phase": "failed", "message": "private", "download": object{"reason": "network", "status": 404}}}}})
	buf, _ := json.Marshal(cat)
	if err != nil || strings.Contains(string(buf), "private") || cat.Providers[0].Preparation.Download.Status != 404 {
		t.Fatal("unsafe snapshot")
	}
}
