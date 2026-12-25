package desktop

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestSpeechVoiceLifecycle(t *testing.T) {
	for _, mode := range []string{"cancel", "reconnect"} {
		t.Run(mode, func(t *testing.T) {
			ctx, timeout := context.WithTimeout(t.Context(), 5*time.Second)
			defer timeout()
			started, stopped := make(chan struct{}), make(chan struct{})
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
					http.Redirect(w, r, "/test", http.StatusSeeOther)
				case "/dsh-go/v1/speech":
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"v":1,"credential":"account","message":"private"}`)
				case "/dsh-go/v1/speech/tts":
					if writes.Add(1) != 1 {
						t.Error("replayed text")
						return
					}
					io.Copy(io.Discard, r.Body)
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Write(make([]byte, 8))
					w.(http.Flusher).Flush()
					close(started)
					select {
					case <-r.Context().Done():
					case <-ctx.Done():
						t.Error("bridge did not receive cancellation")
					}
					close(stopped)
				default:
					t.Error("unexpected endpoint")
				}
			}))
			defer server.Close()
			s := New(nil)
			defer s.ServiceShutdown()
			login := server.URL + "/?token=fixture"
			if _, err := s.Connect(ctx, login); err != nil {
				t.Fatal(err)
			}
			target, err := s.SpeechVoices(ctx)
			if err != nil || target.Target != "account" || !slices.Equal(target.Voices, []string{"stella", "tide"}) ||
				target.Host != server.Listener.Addr().String() || strings.Contains(target.Generation, "private") {
				t.Fatal("invalid voice target", err)
			}
			request, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				data, err := s.SpeechSynthesize(request, target.Generation, "stella", "test")
				if data != "" {
					t.Error("partial audio escaped")
				}
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("request did not start")
			}
			expected := "speech/interrupted"
			if mode == "cancel" {
				cancel()
			} else {
				if _, err := s.Connect(ctx, login); err != nil {
					t.Fatal(err)
				}
				expected = dsh.ErrSpeechChanged.Error()
				if _, err := s.SpeechSynthesize(ctx, target.Generation, "tide", "test"); !errors.Is(err, dsh.ErrSpeechChanged) {
					t.Fatal("old generation accepted")
				}
			}
			select {
			case err := <-done:
				if err == nil || err.Error() != expected {
					t.Fatal("wrong terminal state", err)
				}
			case <-ctx.Done():
				t.Fatal("request did not finish")
			}
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal("request stayed open")
			}
		})
	}
}

// Use the actual bridge's injected transport. No user profile, network
// upstream, model, or sound device is involved. Its reply is a zero buffer.
func TestSpeechVoiceNodeBridge(t *testing.T) {
	if os.Getenv("DSH_PREFIX") == "" {
		t.Skip("DSH_PREFIX is unset, Node integration was not run")
	}
	const fixture = `
import { createServer } from "node:http"
import { createSpeechRoutes } from "../../runtime/bridge/dsh-go-bridge/lib/speech.js"
globalThis.fetch = async () => { throw new Error("network disabled in speech tests") }
const routes = createSpeechRoutes({
  get: name => name === "credentials" ? {resolve: () => ({value: "fixture"})} : undefined
}, {
  send: (res, status, body) => {
    res.writeHead(status, {"content-type":"application/json"})
    res.end(JSON.stringify(body))
  },
  fetch: async (_, request) => {
    const data = JSON.parse(request.body)
    if (data.voice_id !== "tide" || data.text !== "placeholder" || data.format !== "pcm" || !data.filter_markdown)
      throw new Error("invalid payload")
    return new Response(new Uint8Array(8), { headers: {"content-type":"audio/pcm"} })
  }
})
const server = createServer((req,res) => {
  if (req.url === "/?token=fixture") {
    res.writeHead(303, {"set-cookie":"dsh-auth-test=fixture", location:"/"})
    res.end()
  } else if (req.headers.cookie === "dsh-auth-test=fixture") {
    void routes.handle(req,res,req.url)
  } else {
    res.writeHead(403)
    res.end()
  }
})
server.listen(0,"127.0.0.1",() => console.log(server.address().port))
`
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", fixture)
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "DSH_HOME=" + home, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal("Node speech bridge failed to start")
	}
	port, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || port <= 0 {
		t.Fatal("missing bridge port")
	}
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err = s.Connect(ctx, "http://127.0.0.1:"+strconv.Itoa(port)+"/?token=fixture"); err != nil {
		t.Fatal(err)
	}
	target, err := s.SpeechVoices(ctx)
	if err != nil || target.Target != "api-key" {
		t.Fatal("wrong bridge status", err)
	}
	reply, err := s.SpeechSynthesize(ctx, target.Generation, "tide", "placeholder")
	if err != nil || reply != base64.StdEncoding.EncodeToString(make([]byte, 8)) {
		t.Fatal("invalid bridge reply", err)
	}
}
