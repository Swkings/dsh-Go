package host

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	agenthost "github.com/Swkings/dsh-Go/runtime/agent-host"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Start with the standalone package, without the additional Wails host sources.
// No Wails client touches the installation until the standalone CLI starts it.
func TestLegacyHostIdentityUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	t.Setenv("NODE_OPTIONS", "")
	t.Setenv("NODE_PATH", "")
	t.Setenv("NODE_USE_ENV_PROXY", "0")
	t.Setenv("DSH_GO_NO_HOST_ENV_PROBE", "1")
	t.Setenv("DSH_GO_DISABLE_NATIVE_RTC", "1")
	t.Setenv("DSH_GO_STUN_URLS", "")
	t.Setenv("DSH_PREFIX", "")
	node, root := isolatedHost(t, ctx)
	old := t.TempDir()
	t.Chdir(old)
	if err := os.CopyFS(old, agenthost.Files); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	p, err := localPaths()
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(old, entry)
	const previousID = "1.0.0"
	if err := p.runHost(ctx, node, cli, "update", "--id", previousID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		if err := p.runHost(stop, node, cli, "stop"); err != nil {
			t.Error(err)
		}
	}()
	if err := p.runHost(ctx, node, cli, "start", "--json"); err != nil {
		t.Fatal(err)
	}
	before, err := discover(ctx, p.file)
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	newHash := packageHash()
	if before.build == "" || before.build == newHash {
		t.Fatal("expected standalone build before the Wails update")
	}
	if _, err := before.Gateway(ctx, map[string]any{"action": "rename", "name": "Fixture desk"}); err != nil {
		t.Fatal(err)
	}
	gateway, err := before.Gateway(ctx, map[string]any{"action": "pair"})
	if err != nil {
		t.Fatal(err)
	}
	link, _ := pick(gateway["pairing"], "link")["link"].(string)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "dshgo" || u.Query().Get("r") != "" {
		t.Fatal("expected local pairing")
	}
	host, _, err := net.SplitHostPort(u.Query().Get("a"))
	if err != nil || host != "127.0.0.1" {
		t.Fatal("pairing must stay on loopback")
	}
	identity, err := before.request(ctx, "remote-account", nil)
	id, _ := identity["hostDeviceId"].(string)
	key := u.Query().Get("k")
	if err != nil || id == "" || key == "" || identity["hostIdentityKey"] != key || identity["gatewayId"] != gateway["id"] {
		t.Fatal("standalone gateway and remote identities disagree")
	}
	connect := legacyPeer(t, ctx, node, old)
	connect(link, before.build)
	paired := func(c *Client) string {
		t.Helper()
		state, err := c.Gateway(ctx, nil)
		devices, _ := state["devices"].([]any)
		if err != nil || state["id"] != gateway["id"] || state["name"] != "Fixture desk" || len(devices) != 1 {
			t.Fatal("gateway or paired device lost")
		}
		if len(pick(state["pairing"], "expires")) != 0 {
			t.Fatal("pairing code was not consumed")
		}
		device := pick(devices[0], "name", "id")
		deviceID, _ := device["id"].(string)
		if deviceID == "" || device["name"] != "Fixture phone" {
			t.Fatal("paired client not recognized")
		}
		return deviceID
	}
	device := paired(before)
	account := &legacyAccount{device: id, key: key, password: rand.Text(), login: rand.Text(), host: rand.Text(), client: rand.Text()}
	server := httptest.NewServer(account)
	t.Cleanup(server.Close)
	if _, err := before.Remote(ctx, map[string]any{
		"action": "login-password", "serverUrl": server.URL, "email": "visitor@example.test", "password": account.password,
	}); err != nil {
		t.Fatal("standalone host login failed", err)
	}
	verify := func(c *Client) {
		t.Helper()
		for {
			state, err := c.request(ctx, "remote-account", nil)
			if err != nil || state["hostDeviceId"] != id || state["hostIdentityKey"] != key || state["gatewayId"] != gateway["id"] ||
				state["serverUrl"] != server.URL || state["account"] != "visitor@example.test" || state["signedIn"] != true || state["hostOnly"] != false {
				t.Fatal("host identity or remote account changed")
			}
			if state["status"] == "connected" {
				break
			}
			if ctx.Err() != nil || state["status"] == "error" {
				t.Fatal("host role failed to connect")
			}
			time.Sleep(50 * time.Millisecond)
		}
		reads := account.reads.Load()
		if _, err := c.Remote(ctx, map[string]any{"action": "refresh-hosts"}); err != nil || account.reads.Load() <= reads {
			t.Fatal("client role failed to list devices")
		}
		for _, name := range []string{"gateway/identity.json", "gateway/devices.json", "remote/account.json"} {
			file, err := os.Stat(filepath.Join(root, "agents", name))
			if err != nil || file.Mode().Perm() != 0600 {
				t.Fatal("missing or insecure private host store", name)
			}
		}
	}
	verify(before)

	if _, err := Installation(ctx, "host-update", map[string]any{"id": previousID, "hash": before.build}); err != nil {
		t.Fatal(err)
	}
	for {
		status, err := Installation(ctx, "host-status", nil)
		if err == nil && status["running"] == newHash && status["restarting"] == false {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("Wails host did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	after, err := Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	if before.Current() || after.build != newHash || after.file != before.file || paired(after) != device {
		t.Fatal("update did not restart in the same home with the original pairing")
	}
	verify(after)
	if account.enrolled.Load() != 2 {
		t.Fatal("roles enrolled again after upgrade")
	}
	connect("", newHash)
}

// The original client retains its key and the host endpoint in memory. Send
// the one-time link through stdin on the first dial only, never in argv.
func legacyPeer(t *testing.T, ctx context.Context, node, old string) func(string, string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", `
import { createInterface } from 'node:readline';
import { dialGateway, parseLink, fingerprint } from './lib/gateway/gateway.js';
import { generateKey } from './lib/gateway/noise.js';
const identity = generateKey();
let hostKey, addresses;
for await (const line of createInterface({ input: process.stdin })) {
  const { link, build } = JSON.parse(line);
  const hello = { name: 'Fixture phone', platform: 'android', caps: [] };
  if (link) {
    const parsed = parseLink(link);
    hostKey = Buffer.from(parsed.publicKey, 'base64url');
    addresses = parsed.addresses;
    hello.pair = parsed.secret;
  }
  const { wire, reply } = await dialGateway({ identity, hostKey, addresses, hello });
  if (reply.id !== fingerprint(hostKey)) process.exit(2);
  const stream = wire.open('agents');
  stream.write('GET /dsh-go/v1/agent-host?ping=1 HTTP/1.1\r\nHost: 127.0.0.1\r\n' +
    'Connection: close\r\nAuthorization: Bearer ' + reply.token + '\r\n\r\n');
  let response = '';
  for await (const chunk of stream) response += chunk;
  wire.close();
  const [headers, body] = response.split('\r\n\r\n');
  if (!headers.startsWith('HTTP/1.1 200') || JSON.parse(body).build !== build) process.exit(3);
  console.log('ok');
}`)
	cmd.Dir = old
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "DSH_GO_DISABLE_NATIVE_RTC=1", "DSH_GO_STUN_URLS="}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	scanner := bufio.NewScanner(out)
	return func(link, build string) {
		t.Helper()
		if json.NewEncoder(in).Encode(map[string]string{"link": link, "build": build}) != nil || !scanner.Scan() || scanner.Text() != "ok" {
			t.Fatal("legacy gateway peer failed to read authenticated host build")
		}
	}
}

type legacyAccount struct {
	device, key, password, login, host, client string
	enrolled, reads                            atomic.Int32
}

func (a *legacyAccount) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	send := func(body any) { _ = json.NewEncoder(w).Encode(body) }
	bearer := r.Header.Get("Authorization")
	switch r.URL.Path {
	case "/api/v1/auth/login":
		var credentials struct{ Email, Password string }
		if json.NewDecoder(r.Body).Decode(&credentials) == nil && credentials.Email == "visitor@example.test" && credentials.Password == a.password {
			send(map[string]string{"token": a.login, "account": credentials.Email})
			return
		}
	case "/api/v1/devices/register", "/api/v1/devices/register-owned-role":
		var registration struct {
			Device struct{ Role, DeviceID, IdentityKey string }
		}
		if json.NewDecoder(r.Body).Decode(&registration) != nil {
			break
		}
		device := registration.Device
		var token string
		if r.URL.Path == "/api/v1/devices/register" && device.Role == "host" && bearer == "Bearer "+a.login &&
			device.DeviceID == a.device && device.IdentityKey == a.key {
			token = a.host
		} else if r.URL.Path == "/api/v1/devices/register-owned-role" && device.Role == "client" && bearer == "Bearer "+a.host {
			token = a.client
		} else {
			break
		}
		a.enrolled.Add(1)
		expiry := time.Now().Add(time.Hour).UnixMilli()
		send(map[string]any{"accessToken": token, "refreshToken": rand.Text(), "accessTokenExpiresAt": expiry, "refreshTokenExpiresAt": expiry})
		return
	case "/api/v1/devices":
		if bearer == "Bearer "+a.client {
			a.reads.Add(1)
			send(map[string]any{"items": []any{}})
			return
		}
	case "/api/v1/routing/hosts/" + a.device:
		w.WriteHeader(http.StatusNotFound)
		return
	case "/ws/v1/connect":
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		var hello struct {
			Type    string
			Payload struct {
				Role, DeviceID, AccessToken string
				Capabilities                []string
			}
		}
		ctx := r.Context()
		if wsjson.Read(ctx, ws, &hello) != nil || hello.Type != "hello" || hello.Payload.Role != "host" ||
			hello.Payload.DeviceID != a.device || hello.Payload.AccessToken != a.host {
			return
		}
		if wsjson.Write(ctx, ws, map[string]any{
			"v": 1, "id": rand.Text(), "type": "hello.ack", "timestamp": time.Now().UnixMilli(),
			"payload": map[string]any{"protocol": 1, "serverVersion": "1.0", "connectionSessionId": rand.Text(), "heartbeatIntervalMs": 25000,
				"maxControlFrameBytes": 64 << 10, "maxRelayFrameBytes": 1 << 20, "capabilities": hello.Payload.Capabilities, "webrtcEnabled": false},
		}) == nil {
			<-ws.CloseRead(ctx).Done()
		}
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}
