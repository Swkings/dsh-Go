package desktop

import (
	"bufio"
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
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCompanionSignalConsent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Error("an unauthorized operation reached the Host")
			w.WriteHeader(403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
		http.Redirect(w, r, "/test", http.StatusSeeOther)
	}))
	defer server.Close()
	ctx := t.Context()
	s := New(nil)
	defer s.ServiceShutdown()
	connect := func() string {
		if _, err := s.Connect(ctx, server.URL+"/?token=fixture"); err != nil {
			t.Fatal(err)
		}
		_, connection, _ := s.clientConnection()
		return connection
	}
	body := map[string]any{"connection": connect(), "watchId": uuid.NewString(), "generation": uuid.NewString()}
	if _, err := s.Companion(ctx, "watchSignals", body); err == nil || err.Error() != "companion/forbidden" {
		t.Fatal("subscription without explicit consent")
	}
	body["consent"] = true
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.Companion(cancelled, "watchSignals", body); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request started a subscription")
	}
	connect()
	for _, operation := range []string{"signals", "watchSignals", "stopSignals"} {
		if _, err := s.Companion(ctx, operation, body); !errors.Is(err, companionChanged) {
			t.Fatal("stale authorization accepted", operation)
		}
	}
}

// COMPANION_DSH_PREFIX must contain the patched runtime, not an ordinary
// desktop engine. Only the login and ready mux are fixtures. The observer,
// metadata, bash calls, Session commits and companion routes use real modules.
func TestCompanionSignalsEngine(t *testing.T) {
	prefix := os.Getenv("COMPANION_DSH_PREFIX")
	if prefix == "" {
		t.Skip("COMPANION_DSH_PREFIX is unset, patched Host test not run")
	}
	const host = `
import { createServer } from 'node:http'
import { createRequire } from 'node:module'
import { join } from 'node:path'
import { createCompanionRoutes } from '../../runtime/bridge/dsh-go-bridge/lib/companion/routes.js'
import { createSignalsFixture } from '../../runtime/tests/fixtures/companion-signals-engine.mjs'
const {WebSocketServer} = createRequire(join(process.env.DSH_PREFIX,'package.json'))('ws')
const f=await createSignalsFixture()
const send=(res,status,data)=>{ res.writeHead(status,{'content-type':'application/json'});res.end(JSON.stringify(data)) }
const routes=createCompanionRoutes({store:f.store,signals:f.signals,send})
const admitted=req=>req.headers.cookie==='dsh-auth-test=fixture'
await f.execute('node --test success.test.mjs')
let opens=0
const server=createServer(async (req,res)=>{
    if(req.url==='/?token=fixture') {
        res.writeHead(303,{'set-cookie':'dsh-auth-test=fixture',location:'/'});res.end();return
    }
    if(!admitted(req)) {res.writeHead(401);res.end();return}
    const stream=req.url==='/dsh-go/v1/companion/signals/stream'
    if(stream) {
        opens++
        res.on('close',()=>console.log('closed'))
    }
    await routes.handle(req,res,req.url)
    if (stream) await f.execute('node --test failed.test.mjs')
})
const mux=new WebSocketServer({server,path:'/api/remote.mux',verifyClient:({req})=>admitted(req)})
mux.on('connection',socket=>socket.on('message',raw=>{
    const {type,streamId,endpoint}=JSON.parse(raw)
    if(type!=='open')return
    const value=endpoint==='$events'?{type:'ready',clientId:'fixture'}:
        endpoint==='sessionAutoResume/watch'?{previousRun:'fixture',selectionLimit:1,items:[],earlierRuns:[]}:null
    if(!value)throw new Error('unexpected session access')
    socket.send(JSON.stringify({type:'item',streamId,value}))
}))
server.listen(0,'127.0.0.1',()=>console.log(server.address().port))
process.stdin.once('data',async()=>{
    routes.dispose()
    for (const client of mux.clients) client.terminate()
    server.closeAllConnections()
    server.close()
    await f.dispose()
    if(opens!==1 || f.requests.length) process.exitCode=1
})
`
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", host)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home, "USERPROFILE=" + home, "DSH_HOME=" + home, "DSH_PREFIX=" + prefix}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = io.WriteString(in, "exit\n")
		_ = in.Close()
		if cmd.Wait() != nil {
			t.Error("isolated Host failed or observed more than the authorized subscription")
		}
	}()
	stdout := bufio.NewReader(out)
	line, err := stdout.ReadString('\n')
	port, parseErr := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || parseErr != nil || port < 1 {
		t.Fatal("companion Host did not start")
	}
	id := uuid.NewString()
	events := make(chan map[string]any, 8)
	s := New(func(key string, data any) {
		switch key {
		case "auto-resume:fixture":
			events <- map[string]any{"type": "mux"}
		case "companion:signals:" + id:
			events <- data.(map[string]any)
		}
	})
	defer s.ServiceShutdown()
	next := func(kind string) map[string]any {
		t.Helper()
		select {
		case event := <-events:
			if event["type"] != kind {
				t.Fatalf("wanted %s, received %s (%v)", kind, event["type"], event["error"])
			}
			return event
		case <-ctx.Done():
			t.Fatal("timed out waiting for " + kind)
		}
		return nil
	}
	if _, err = s.Connect(ctx, fmt.Sprintf("http://127.0.0.1:%d/?token=fixture", port)); err != nil {
		t.Fatal(err)
	}
	if err = s.WatchAutoResume("fixture"); err != nil {
		t.Fatal(err)
	}
	next("mux")
	state, err := s.Companion(ctx, "state", nil)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"connection": state.(map[string]any)["connection"]}
	cap, err := s.Companion(ctx, "signals", body)
	if err != nil || cap.(map[string]any)["available"] != true {
		t.Fatal("missing result capability", err)
	}
	body["generation"], body["watchId"], body["consent"] = cap.(map[string]any)["generation"], id, true
	if _, err = s.Companion(ctx, "watchSignals", body); err != nil {
		t.Fatal(err)
	}
	next("ready")
	result := next("results")
	data, _ := json.Marshal(result)
	rows := result["items"].([]map[string]any)
	if len(rows) != 1 || rows[0]["result"] != "failed" || rows[0]["runKind"] != "test" || rows[0]["exitCode"] != json.Number("1") ||
		len(rows[0]) != 4 || strings.Contains(string(data), "PRIVATE") || strings.Contains(string(data), "failed.test") {
		t.Fatal("wrong result, replayed old test or leaked command output")
	}
	if _, err = s.Companion(ctx, "stopSignals", body); err != nil {
		t.Fatal(err)
	}
	if line, err = stdout.ReadString('\n'); err != nil || strings.TrimSpace(line) != "closed" {
		t.Fatal("observer survived unsubscribe")
	}
}
