package workshop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type pullOAuth struct{ server *authorServer }

func (p pullOAuth) RoundTrip(req *http.Request) (*http.Response, error) {
	t := p.server.t
	if req.URL.Host != "github.com" {
		return p.server.RoundTrip(req)
	}
	if req.Method != "POST" || req.Header.Get("Authorization") != "" || req.ParseForm() != nil || req.Form.Get("client_id") != "public_id" {
		t.Fatal("unexpected OAuth request")
	}
	w := httptest.NewRecorder()
	switch req.URL.Path {
	case "/login/device/code":
		if req.Form.Get("scope") != "repo" {
			t.Fatal("missing private repo consent")
		}
		w.WriteString(`{"device_code":"device_fixture","user_code":"CODE-1234","verification_uri":"https://github.com/login/device","expires_in":300,"interval":1}`)
	case "/login/oauth/access_token":
		if req.Form.Get("device_code") != "device_fixture" {
			t.Fatal("wrong poll code")
		}
		w.WriteString(`{"access_token":"fake_test_value","scope":"repo"}`)
	default:
		t.Fatal("unknown endpoint")
	}
	return w.Result(), nil
}

type cancelPullVault struct {
	authorMemory
	cancel context.CancelFunc
}

func (v *cancelPullVault) Write(b []byte) error {
	v.value = b
	if v.cancel != nil {
		v.cancel()
	}
	return nil
}

func TestPullAccount(t *testing.T) {
	l, _, server, authorVault := authorFixture(t)
	l.transport = pullOAuth{server}
	store := new(cancelPullVault)
	p := NewPullAccount(store)
	ctx := t.Context()
	if _, err := p.Change(ctx, l, "login", "", false); err == nil || p.state.flow != nil {
		t.Fatal("login without consent")
	}
	login := func() string {
		response, err := p.Change(ctx, l, "login", "", true)
		if err != nil {
			t.Fatal(err)
		}
		wire, _ := json.Marshal(response)
		if bytes.Contains(wire, []byte("device_fixture")) || response["userCode"] != "CODE-1234" {
			t.Fatal("unsafe device challenge")
		}
		if p.state.flow == nil || l.author.flow != nil {
			t.Fatal("PR device code crossed into Workshop")
		}
		p.state.flow.next = time.Now()
		return response["flowId"].(string)
	}
	old := login()
	if _, err := p.Change(ctx, l, "cancel", old, false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Change(ctx, l, "poll", old, false); err == nil || store.value != nil {
		t.Fatal("late poll accepted")
	}
	stopped, cancel := context.WithCancel(ctx)
	store.cancel = cancel
	if _, err := p.Change(stopped, l, "poll", login(), false); err == nil || store.value != nil {
		t.Fatal("cancelled login survived keychain write")
	}
	store.cancel = nil
	result, err := p.Change(ctx, l, "poll", login(), false)
	wire, _ := json.Marshal(result)
	if err != nil || result["ok"] != true || bytes.Contains(wire, []byte("fake_test_value")) {
		t.Fatal("login failed or exposed token", err)
	}
	name, token, err := p.Credentials()
	if err != nil || name != "Example" || token != "fake_test_value" || authorVault.value != nil || l.author.flow != nil {
		t.Fatal("wrong account or Workshop identity affected")
	}
	if _, err := p.Change(ctx, l, "logout", "other", false); err == nil || store.value == nil {
		t.Fatal("wrong logout target")
	}
	if _, err := p.Change(ctx, l, "logout", name, false); err != nil || store.value != nil {
		t.Fatal("credential not cleared")
	}
}
