package desktop

import (
	"bufio"
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Exercise both ends of the repository's relay, with LAN addresses removed so
// a successful session cannot be explained by accidentally dialing directly.
func TestConnectRelayEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, _ := pairFixture(t, ctx)
	s.computers = new(memoryStore)
	key := rand.Text()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", `
		import {createRelayServer} from "./services/gateway-relay/src/server.js"
		const server=createRelayServer({host:"127.0.0.1",port:0,basePath:"/relay",relayToken:process.env.TEST_AUTH})
		console.log((await server.start()).httpUrl)
	`)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TEST_AUTH=" + key}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	scan := bufio.NewScanner(out)
	if !scan.Scan() {
		t.Fatal("could not start private relay")
	}
	_, err = s.Gateway(ctx, map[string]any{"action": "relay", "url": scan.Text(), "token": key, "enabled": true})
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.Gateway(ctx, map[string]any{"action": "pair"})
	if err != nil {
		t.Fatal(err)
	}
	if state["relay"].(map[string]any)["status"] != "connected" {
		t.Fatal("gateway was not registered with local relay")
	}
	link, err := url.Parse(state["pairing"].(map[string]any)["link"].(string))
	if err != nil {
		t.Fatal("invalid pairing link")
	}
	q := link.Query()
	q.Del("a")
	link.RawQuery = q.Encode()
	if _, err := s.ConnectPair(ctx, link.String(), "test", "", false); err == nil || err.Error() != "gateway/relay-auth" {
		t.Fatal("unauthenticated relay session was not refused", err)
	}
	if _, err := s.ConnectPair(ctx, link.String(), "test", key, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal(err)
	}
	state, err = s.Gateway(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	devices := state["devices"].([]any)
	if len(devices) != 1 || devices[0].(map[string]any)["path"] != "relay" {
		t.Fatal("wrong transport")
	}
	s.Disconnect()
	next := New(func(string, any) {})
	next.computers = s.computers
	defer next.ServiceShutdown()
	list, err := next.SavedComputers()
	if err != nil || len(list) != 1 {
		t.Fatal("missing relay computer", err)
	}
	if _, err := next.ConnectSaved(ctx, list[0].ID, false); err != nil {
		t.Fatal("relay authentication after restart", err)
	}
	view, err := next.ReadComputerSettings(list[0].ID)
	if err != nil || !view.HasToken || view.Relay != scan.Text() {
		t.Fatal("missing self-hosted relay", err)
	}
	if err := next.SaveComputerSettings(list[0].ID, view.Revision, "Office", view.Relay, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err = next.Sessions(ctx); err != nil {
		t.Fatal("editing interrupted the active session", err)
	}
	next.Disconnect()
	if _, err := next.ConnectPair(ctx, "", "test", "", false); err == nil || err.Error() != "gateway/relay-auth" {
		t.Fatal("reconnect reused cleared token", err)
	}
	if _, err := next.ConnectSaved(ctx, list[0].ID, false); err == nil || err.Error() != "gateway/relay-auth" {
		t.Fatal("saved connection reused cleared token", err)
	}
	changed, err := next.ReadComputerSettings(list[0].ID)
	if err != nil || changed.Name != "Office" || changed.HasToken {
		t.Fatal("missing edit", err)
	}
	if err := next.SaveComputerSettings(list[0].ID, changed.Revision, "", changed.Relay, key, false); err != nil {
		t.Fatal(err)
	}
	if _, err := next.ConnectSaved(ctx, list[0].ID, false); err != nil {
		t.Fatal("updated credential did not reach relay", err)
	}
}
