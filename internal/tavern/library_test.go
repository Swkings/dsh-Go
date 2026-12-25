package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

const sheet = `{"spec":"chara_card_v3","data":{"name":"阿南","nickname":"南","first_mes":"{{user}}，我是{{char}}","description":"{{char}}是一名船长","scenario":"码头"}}`

func TestCardInput(t *testing.T) {
	fixture := func(ccv3 string) []byte {
		var imageData bytes.Buffer
		if err := png.Encode(&imageData, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
			t.Fatal(err)
		}
		end := bytes.Clone(imageData.Bytes()[imageData.Len()-12:])
		imageData.Truncate(imageData.Len() - 12)
		chunk := func(key, raw string) {
			data := []byte("tEXt" + key + "\x00" + raw)
			binary.Write(&imageData, binary.BigEndian, uint32(len(data)-4))
			imageData.Write(data)
			binary.Write(&imageData, binary.BigEndian, crc32.ChecksumIEEE(data))
		}
		chunk("chara", base64.StdEncoding.EncodeToString([]byte(`{"name":"old"}`)))
		chunk("ccv3", ccv3)
		imageData.Write(end)
		return imageData.Bytes()
	}
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import(fixture(base64.StdEncoding.EncodeToString([]byte(sheet))))
	if err != nil || card.Name != "阿南" {
		t.Fatal("V3 precedence", err)
	}
	if _, err = lib.Import(fixture("!")); err == nil {
		t.Fatal("damaged V3 silently downgraded")
	}
	if _, err = lib.Import([]byte(`{"spec":"chara_card_v2","data":{"name":"V2"}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Import([]byte(`{"name":"V1"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Export("../data", "CHAT"); err == nil {
		t.Fatal("card ID escaped the library")
	}
	if _, err = lib.Export(card.ID, "../../other"); err == nil {
		t.Fatal("chat ID escaped the library")
	}
}

func TestHistoryImport(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	document := "\ufeff" + `{"user_name":"Traveler","extra":1}
{"mes":"hello","is_user":true}
{"mes":"second","swipes":["first","second"]}
{"mes":"hidden","is_system":true}
`
	if _, err = lib.New(card.ID, "", document+"{"); err == nil {
		t.Fatal("partial import")
	}
	chat, err := lib.New(card.ID, "", document)
	if err != nil {
		t.Fatal(err)
	}
	if chat.User != "Traveler" || len(chat.Messages) != 2 || chat.Messages[0].Role != "user" || chat.Messages[1].Content != "second" {
		t.Fatal("wrong chat projection")
	}
	raw, err := lib.Export(card.ID, chat.ID)
	if err != nil || string(raw) != document {
		t.Fatal("lossy export")
	}
	shelf, err := lib.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 || shelf[0].Chats[0].ID != chat.ID {
		t.Fatal("library readback", err)
	}
}

func TestGenerate(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "旅客", "")
	if err != nil {
		t.Fatal(err)
	}
	credential := rand.Text()
	var turn atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+credential {
			t.Error("incorrect channel")
		}
		var body struct {
			Messages []Message
			Model    string
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if !body.Stream || body.Model != "integration" || !strings.Contains(body.Messages[0].Content, "南是一名船长") ||
			body.Messages[1].Content != "旅客，我是南" {
			t.Error("wrong roleplay prompt")
		}
		switch turn.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"来"}}]}`+"\r\n\r\ndata: "+`{"choices":[{"delta":{"content":"了"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		case 2:
			if len(body.Messages) != 5 || body.Messages[3].Content != "来了" {
				t.Error("previous turn missing")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"再见"}}]}`)
		case 3:
			io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
		case 4:
			http.Redirect(w, r, "/capture", http.StatusTemporaryRedirect)
		default:
			t.Error("unexpected replay")
		}
	}))
	defer model.Close()
	var visible strings.Builder
	run := func(text string) error {
		_, err := lib.Generate(t.Context(), card.ID, chat.ID, text, Channel{model.URL + "/v1", "integration", credential}, Channel{}, func(s string) { visible.WriteString(s) })
		return err
	}
	if err := run("起航"); err != nil || visible.String() != "来了" {
		t.Fatal("stream generation", err)
	}
	if err := run("告别"); err != nil {
		t.Fatal("non-stream generation", err)
	}
	if err := run("丢失"); !errors.Is(err, errInvalidReply) {
		t.Fatal("truncated stream committed", err)
	}
	if err := run("重定向"); err == nil {
		t.Fatal("redirect accepted")
	}
	restored, err := lib.Open(card.ID, chat.ID)
	if err != nil || len(restored.Messages) != 5 || restored.Messages[4].Content != "再见" {
		t.Fatal("conversation was not saved atomically")
	}
	raw, err := lib.Export(card.ID, chat.ID)
	if err != nil || bytes.Contains(raw, []byte(credential)) {
		t.Fatal("credential persisted")
	}
}

func TestStreamingBoundary(t *testing.T) {
	data := "data: " + `{"choices":[{"delta":{"content":"你好"}}]}` + "\r\n\r\ndata: [DONE]"
	result, err := streamReply(iotest.OneByteReader(strings.NewReader(data)), func(string) {})
	if err != nil || result != "你好" {
		t.Fatal("split UTF-8 or SSE frame", err)
	}
	if _, err := endpoint("http://example.org/v1"); err == nil {
		t.Fatal("insecure remote channel")
	}
	if url, err := endpoint("https://api.deepseek.com/v1/chat/completions"); err != nil || url != "https://api.deepseek.com/beta/chat/completions" {
		t.Fatal("invalid model endpoint")
	}
}

func TestChatUsesShelfModificationTime(t *testing.T) {
	l, card, chat := searchChat(t, "{}\n"+`{"mes":"before"}`)
	path, _ := l.path(card, chat.ID)
	check := func(view Chat, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		shelf, err := l.Shelf()
		if err != nil || view.UpdatedAt == 0 || shelf[0].Chats[0].UpdatedAt != view.UpdatedAt {
			t.Fatal("view and shelf disagree", view.UpdatedAt, shelf, err)
		}
	}
	check(chat, nil)
	old := time.Unix(123, 0)
	age := func(suffix string) {
		t.Helper()
		if err := os.Chtimes(path+suffix, old, old); err != nil {
			t.Fatal(err)
		}
		check(l.Open(card, chat.ID))
	}
	age(".jsonl")
	check(l.SendOnly(card, chat.ID, "after"))
	age(".tree")
	check(l.SetHidden(card, chat.ID, 1, true))
}
