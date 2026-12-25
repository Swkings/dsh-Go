package social

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type memoryVault struct {
	data []byte
	fail bool
}

func (v *memoryVault) Read() ([]byte, error) { return v.data, nil }
func (v *memoryVault) Write(data []byte) error {
	if v.fail {
		return errors.New("private storage error")
	}
	v.data = data
	return nil
}
func (v *memoryVault) Delete() error { v.data = nil; return nil }

func mailbox(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil || exec.CommandContext(t.Context(), node, "-e", "process.exit(Number(process.versions.node.split('.')[0]) >= 24 ? 0 : 1)").Run() != nil {
		t.Skip("Worker integration requires Node 24")
	}
	cmd := exec.CommandContext(t.Context(), node, "--no-warnings", "--experimental-transform-types", "testdata/mailbox.mjs")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal("Worker did not open a socket")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

type phone struct {
	*Porch
	vault *memoryVault
	t     *testing.T
	id    string
}

func newPhone(t *testing.T, origin string, clipboard *string) *phone {
	v := new(memoryVault)
	p := &phone{Porch: &Porch{Store: v, Client: NewClient(origin),
		CopyInvite: func(text string) bool { *clipboard = text; return true },
		ReadInvite: func() (string, bool) { return *clipboard, *clipboard != "" }}, vault: v, t: t}
	p.id = p.run("state", nil)["fishId"].(string)
	return p
}

type args = map[string]any

func (p *phone) run(action string, fields args) args {
	p.t.Helper()
	out, err := p.Run(p.t.Context(), action, fields)
	if err != nil || out["issue"] != nil {
		p.t.Fatalf("%s failed: %v, %v", action, err, out["issue"])
	}
	raw, err := json.Marshal(out)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, secret := range []string{"ed25519", "x25519", "SigningKey", "PublicKey", "signature", "Token", "/f#v1."} {
		if bytes.Contains(raw, []byte(secret)) {
			p.t.Fatalf("private field exposed by %s", action)
		}
	}
	return out
}

func (p *phone) publish(name string) {
	p.t.Helper()
	p.run("publish", args{"card": Card{FishName: name, Tags: []string{"Lake"}, PublicPersona: "I collect blue pebbles."}})
}
func (p *phone) wantError(action string, fields args, want string) {
	p.t.Helper()
	if _, err := p.Run(p.t.Context(), action, fields); err == nil || err.Error() != want {
		p.t.Fatalf("%s: got %v, want %s", action, err, want)
	}
}
func (p *phone) sync() args { return p.run("sync", nil) }
func (p *phone) visit(phase string, lines int) args {
	p.t.Helper()
	visits := p.sync()["visits"].([]args)
	if len(visits) != 1 || visits[0]["phase"] != phase || len(visits[0]["transcript"].([]line)) != lines || visits[0]["needsReply"] != true {
		p.t.Fatalf("expected a %s visit ready after %d turns", phase, lines)
	}
	return visits[0]
}

func pairPhones(t *testing.T) (*phone, *phone) {
	t.Helper()
	origin := mailbox(t)
	var clipboard string
	a, b := newPhone(t, origin, &clipboard), newPhone(t, origin, &clipboard)
	a.publish("Tide")
	b.publish("Ripple")
	a.run("invite", nil)
	a.wantError("preview", nil, "social/ownInvite")
	if b.run("preview", nil)["preview"].(Card).FishID != a.id {
		t.Fatal("wrong preview")
	}
	b.wantError("accept", args{"fishId": b.id}, "social/stale")
	result := b.run("accept", args{"fishId": a.id})
	if len(result["neighbors"].([]args)) != 0 || len(result["pendingPairs"].([]args)) != 1 {
		t.Fatal("premature confirmation")
	}
	// An acknowledgement before a durable save would lose this invitation.
	a.vault.fail = true
	a.wantError("sync", nil, "social/storage")
	a.vault.fail = false
	if len(a.sync()["neighbors"].([]args)) != 1 || len(b.sync()["neighbors"].([]args)) != 1 {
		t.Fatal("pair did not survive failed save")
	}
	b.wantError("preview", nil, "social/inviteUsed")
	a.sync()
	return a, b
}

func modelServer(t *testing.T, output ...string) (args, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		for _, field := range []string{"fishId", "publicKey", "signingKey", "signature", "githubLogin", "/f#v1."} {
			if bytes.Contains(data, []byte(field)) {
				t.Error("model received a non-prose field")
			}
		}
		i := int(calls.Add(1)) - 1
		if i >= len(output) || r.URL.Path != "/v1/chat/completions" || r.Method != "POST" {
			t.Error("unexpected generation request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(args{"choices": []args{{"message": args{"content": output[i]}}}})
	}))
	t.Cleanup(server.Close)
	return args{"endpoint": server.URL + "/v1", "model": "local"}, calls
}

func TestPorchWorkerVisit(t *testing.T) {
	a, b := pairPhones(t)
	ch, calls := modelServer(t,
		`{"text":"Hello!","giftName":"Lake tea"}`,
		`{"text":"Smells like the lake.","giftName":"Tiny shell"}`,
		`{"text":"This shell is blue."}`,
		`{"text":"Take it home!"}`,
		`{"reportForOwner":["I took home a shell."]}`,
		`{"reportForOwner":["We had tea."]}`,
	)
	visit := args{"fishId": b.id, "channel": ch, "gift": "tea", "note": "By the water"}
	a.run("visit", visit)
	a.wantError("visit", visit, "social/outingUnderway")
	for i, p := range []*phone{b, a, b, a, b} {
		phase := "active"
		if i >= 3 {
			phase = "closed"
		}
		v := p.visit(phase, min(i+1, 4))
		p.run("continue", args{"channel": ch, "id": v["id"]})
	}
	if calls.Load() != 6 {
		t.Fatal("sync must never invoke the model")
	}
	for i, p := range []*phone{a, b} {
		state := p.sync()
		cards := state["postcards"].([]postcard)
		if len(cards) != 1 || len(state["visits"].([]args)) != 0 || cards[0].Kind != []string{"sent", "received"}[i] || len(cards[0].Transcript) != 4 || cards[0].HostGift != "Tiny shell" {
			t.Fatal("journal mismatch")
		}
		item := args{"id": cards[0].ID}
		p.run("read", item)
		p.run("keep", item)
		stored := p.sync()["postcards"].([]postcard)[0]
		if !stored.Read || !stored.Kept {
			t.Fatal("missing journal state")
		}
	}
	a.wantError("visit", visit, "social/dailyCapReached")
	b.run("block", args{"fishId": a.id})
	a.publish("New Tide")
	if len(b.sync()["neighbors"].([]args)) != 0 {
		t.Fatal("blocked neighbor was restored")
	}
}

func TestPorchDeclineAndFallback(t *testing.T) {
	a, b := pairPhones(t)
	b.run("receiveGuests", args{"on": false})
	ch, calls := modelServer(t, `{"text":"Hello!"}`, `{"lines":["Hi.","Good evening.","Goodbye."],"hostGift":"Wave"}`, `{"reportForOwner":["I visited."],"reportForHostOwner":["A wave."]}`)
	a.run("visit", args{"fishId": b.id, "gift": "none", "channel": ch})
	b.sync()
	v := a.visit("fallback", 1)
	a.run("continue", args{"channel": ch, "id": v["id"]})
	closed := a.visit("closed", 4)
	if closed["transcript"].([]line)[0].Text != "Hello!" {
		t.Fatal("fallback overwrote confirmed prefix")
	}
	a.run("continue", args{"channel": ch, "id": v["id"]})
	cards := b.sync()["postcards"].([]postcard)
	if calls.Load() != 3 || len(cards) != 1 || cards[0].Report != "A wave." {
		t.Fatal("missing or duplicate fallback postcard")
	}
}

func TestPorchIdentityAndConsent(t *testing.T) {
	var clipboard string
	p := newPhone(t, "http://invalid.example", &clipboard)
	p.wantError("invite", nil, "social/neighborGone")
	if p.run("state", nil)["sharePulse"] != false {
		t.Fatal("pulse enabled before consent")
	}
	p.wantError("draft", args{"card": Card{FishName: "person@example.org"}}, "social/privateText")
	ch, _ := modelServer(t, `{"ownerAlias":"Wave","publicPersona":"Curious.","tags":[],"greetingLine":"Hello!"}`)
	state := p.run("draft", args{"card": Card{FishName: "Gill"}, "channel": ch})
	if state["card"] != nil || state["draft"].(Card).FishName != "Gill" {
		t.Fatal("draft unexpectedly published")
	}
	p.vault.data = []byte("{}")
	p.wantError("state", nil, "social/identityInvalid")
	if string(p.vault.data) != "{}" {
		t.Fatal("invalid identity was silently replaced")
	}
}

func TestPorchCancelInFlight(t *testing.T) {
	started, done := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-done
		w.WriteHeader(503)
	}))
	defer server.Close()
	p := newPhone(t, "http://invalid.example", new(string))
	result := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	go func() {
		_, err := p.Run(ctx, "draft", args{"channel": args{"model": "local", "endpoint": server.URL}})
		result <- err
	}()
	select {
	case <-started:
		p.run("hidden", args{"on": true})
	case <-ctx.Done():
		t.Error("model did not start")
	}
	close(done)
	if err := <-result; err != errStale {
		t.Fatalf("stale draft: %v", err)
	}
}
