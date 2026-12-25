package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The stdio exchange from runtime/tests/agent-host-custom.test.mjs plus the
// device prompt from agent-host-login.test.mjs. Neither program leaves HOME.
const localACP = `
const rl = require('node:readline').createInterface({input:process.stdin})
const send = value => process.stdout.write(JSON.stringify({jsonrpc:'2.0', ...value})+'\n')
rl.on('line', line => {
 const {id, method} = JSON.parse(line)
 if (method === 'initialize') send({id,result:{protocolVersion:1, agentCapabilities:{}}})
 if (method === 'session/new') send({id,result:{sessionId:process.argv[2] === 'literal & spaces' && process.env.OPENAI_API_KEY ? 'configured' : 'empty'}})
})`
const localCodex = `#!/usr/bin/env node
if (process.argv[3] === 'status') { console.log('Not logged in'); process.exit(1) }
if (process.argv[3] !== '--device-auth') process.exit(1)
console.log('Open this link in your browser\n  https://auth.openai.com/codex/device\nEnter this one-time code\n  '+process.env.FIXTURE_DEVICE)
setTimeout(()=>process.exit(0),30000)
`

func configHost(t *testing.T, ctx context.Context, device string) (*Channel, string) {
	t.Helper()
	node, root := isolatedHost(t, ctx)
	home := filepath.Dir(root)
	if err := os.Symlink(node, filepath.Join(home, "node")); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"codex": localCodex, "acp.cjs": localACP} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	cli, err := filepath.Abs("../../runtime/agent-host/bin/dsh-go-agents.js")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, node, cli, "serve", "--host", "127.0.0.1", "--port", "0")
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "DSH_GO_GATEWAY_HOST=127.0.0.1", "DSH_GO_NO_HOST_ENV_PROBE=1", "FIXTURE_DEVICE=" + device}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
	})
	file := filepath.Join(root, "agents", "host.json")
	for {
		c, err := discover(ctx, file)
		if err == nil {
			t.Cleanup(c.Close)
			ch, err := c.Agents(ctx, func(fields) {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(ch.Close)
			return ch, home
		}
		select {
		case <-ctx.Done():
			t.Fatal("isolated Host did not start")
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func TestHostAgentConfiguration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	device, secret, header := rand.Text(), rand.Text()+"!$~!", rand.Text()
	ch, home := configHost(t, ctx, device)
	call := func(t *testing.T, op string, args fields) fields {
		t.Helper()
		out, err := ch.Call(ctx, op, args)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		body, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{device, secret, "!$~!", header, "https://auth.openai.com", "keyTail", "literal & spaces"} {
			if strings.Contains(string(body), forbidden) {
				t.Fatalf("%s leaked private data", op)
			}
		}
		return out
	}
	t.Run("login", func(t *testing.T) {
		if call(t, "auth", fields{"backend": "codex", "action": "status"})["auth"] != "missing" {
			t.Fatal("unexpected login status")
		}
		flow := call(t, "auth", fields{"backend": "codex", "action": "login"})
		id := flow["loginId"].(string)
		for flow["state"] == "starting" {
			time.Sleep(35 * time.Millisecond)
			flow = call(t, "auth", fields{"backend": "codex", "action": "status", "loginId": id})
		}
		if flow["site"] != "auth.openai.com" || flow["hasCode"] != true {
			t.Fatal("missing device prompt")
		}
		challenge, err := ch.Challenge(ctx, "codex", id)
		if err != nil || challenge.Code != device || challenge.URL != "https://auth.openai.com/codex/device" {
			t.Fatal("wrong native challenge", err)
		}
		if call(t, "auth", fields{"backend": "codex", "action": "cancel", "loginId": id})["state"] != "cancelled" {
			t.Fatal("login not cancelled")
		}
		if _, err := ch.Challenge(ctx, "codex", id); err == nil {
			t.Fatal("stale challenge returned")
		}
	})
	t.Run("keys", func(t *testing.T) {
		args := fields{"backend": "codex", "name": "Local", "key": secret, "baseUrl": "https://model.invalid/v1", "model": "first"}
		key := call(t, "api-key-save", args)["active"]
		if key == nil {
			t.Fatal("not activated")
		}
		args["model"] = "second"
		call(t, "api-key-save", args)
		keys := call(t, "api-keys", args)["keys"].([]any)
		if len(keys) != 1 || keys[0].(fields)["model"] != "second" {
			t.Fatal("key not updated")
		}
		for _, id := range []any{nil, key} {
			if call(t, "api-key-use", fields{"backend": "codex", "keyId": id})["active"] != id {
				t.Fatal("wrong active key")
			}
		}
		call(t, "api-key-remove", fields{"backend": "codex", "keyId": key})
		if len(call(t, "api-keys", args)["keys"].([]any)) != 0 {
			t.Fatal("key not deleted")
		}
	})
	t.Run("channels and live ACP", func(t *testing.T) {
		endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-Test") != header {
				t.Error("wrong local model-list request")
			}
			fmt.Fprint(w, `{"data":[{"id":"local"}]}`)
		}))
		defer endpoint.Close()
		spec := fields{"label": "Isolated ACP", "command": filepath.Join(home, "node"), "args": []string{filepath.Join(home, "acp.cjs"), "literal & spaces"}}
		backend := call(t, "custom-agent-add", fields{"agent": spec})["id"]
		if len(call(t, "custom-agents", nil)["agents"].([]any)) != 1 {
			t.Fatal("registration missing")
		}
		endpoints := fields{"openai": endpoint.URL + "/v1"}
		initial, err := ch.request(ctx, "channel-save", fields{"name": "Local private", "key": secret, "endpoints": endpoints, "headers": fields{"X-Test": header}, "extraEnv": fields{"EXAMPLE": header}})
		if err != nil {
			t.Fatal(err)
		}
		id := initial["channel"].(fields)["id"]
		call(t, "channel-save", fields{"channelId": id, "name": "Updated", "models": []string{"local"}})
		for _, op := range []string{"channel-models", "channel-test"} {
			result := call(t, op, fields{"channelId": id, "probe": "chat", "baseUrl": "https://unused.invalid/"})
			if len(result["models"].([]any)) != 1 {
				t.Fatal("model list missing")
			}
		}
		if _, err := ch.Call(ctx, "channel-save", fields{"channelId": id, "endpoints": fields{"openai": "https://unused.invalid/"}}); err == nil {
			t.Fatal("existing headers redirected")
		}
		toggle := fields{"channelId": id, "backend": backend, "on": true}
		call(t, "channel-use", toggle)
		start := func() string {
			return call(t, "open", fields{"backend": backend, "target": fields{"kind": "create", "cwd": home}})["key"].(string)
		}
		if !strings.HasSuffix(start(), "/configured") {
			t.Fatal("channel not passed to new session")
		}
		toggle["on"] = false
		if call(t, "channel-use", toggle)["restartRequired"] != true {
			t.Fatal("existing direct route disrupted")
		}
		toggle["restartLive"] = true
		if call(t, "channel-use", toggle)["closedLive"] != float64(1) {
			t.Fatal("existing session not closed on confirmation")
		}
		if !strings.HasSuffix(start(), "/empty") {
			t.Fatal("disabled key leaked to new session")
		}
		call(t, "channel-remove", fields{"channelId": id})
		id = call(t, "channel-save", fields{"name": "clean", "key": secret, "endpoints": endpoints})["channel"].(fields)["id"]
		if _, err := ch.Call(ctx, "channel-save", fields{"channelId": id, "endpoints": fields{"openai": "https://unused.invalid/"}}); err == nil {
			t.Fatal("existing key redirected")
		}
		call(t, "channel-remove", fields{"channelId": id})
		call(t, "custom-agent-remove", fields{"backend": backend})
		if len(call(t, "custom-agents", nil)["agents"].([]any)) != 0 || len(call(t, "channels", nil)["channels"].([]any)) != 0 {
			t.Fatal("settings not removed")
		}
	})
}

func TestAgentSettingsLocalOnly(t *testing.T) {
	ch := &Channel{}
	for _, op := range []string{"channels", "channel-save", "channel-use", "channel-remove", "channel-models", "channel-test", "api-keys", "api-key-save", "api-key-use", "api-key-remove", "custom-agents", "custom-agent-add", "custom-agent-remove", "auth"} {
		if _, err := ch.Call(t.Context(), op, nil); err == nil || err.Error() != "gateway/unsupported-operation" {
			t.Fatalf("paired %s allowed", op)
		}
	}
}
