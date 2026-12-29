package host

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Real AgentHub, commands, inventory vendor, upgrade and instruction file I/O.
// The fixture only reads and writes in the test HOME and never runs a CLI.
const contextServer = `
import {createServer} from 'node:http'
import {existsSync,appendFileSync} from 'node:fs'
import {join} from 'node:path'
import {AgentHub} from './lib/agents/hub.js'
import {createAgentRoutes} from './lib/agents/routes.js'
import {inventory} from './lib/vendor/agent-backends/agent-backends.mjs'
const cwd = process.env.HOME
const listing = () => ({
  mcpServers:[{name:'local',status:'pending',env:'private'}], skills:[], subagents:[],
  instructionFiles:['AGENTS.md','New file.md'].map(name => ({path:join(cwd,name), scope:'project',exists:existsSync(join(cwd,name))}))
})
const backend = {id:'codex',descriptor:{label:'Fixture'}, async open(target){
  let emit
  return {ref:{backendId:'codex',sessionId:target.sessionId}, cwd, status:'idle',
    capabilities:{native:{},inventory:listing,
      tasks:{
        async readOutput(id){return 'tail '+id},
        async stop(id){emit([{type:'task.end',taskId:id,status:'stopped'}]);return id==='compile'},
      },
      subagents:{
        async interrupt(id){return id==='child'},
        async history(id,window){
          if(!window) return {events:[{type:'assistant.message',text:id}],hasOlder:true,skippedFromStart:40,sourceCursor:'opaque'}
          if(window.count!==400||window.skipFromStart!==40||window.sourceCursor!=='opaque')throw new Error('bad window')
          return {events:[{type:'user.message',text:'older'}],hasOlder:false}
        },
      }
    },subscribe(fn){emit=fn;return()=>{}},async dispose(){},
    async submit(input,placement){
      appendFileSync(join(cwd,'deliveries'),JSON.stringify({input,placement})+'\n')
      return {accepted:true}
    },
    async history(){return [
      {type:'task.start',taskId:'compile'},
      {type:'task.start',taskId:'internal',hidden:true},
      {type:'subagent.start',agentId:'child',parentCallId:'launch'},
      {type:'subagent.start',agentId:'missing'},
      {type:'goal.change', operation:'set',goal:{id:'g',objective:'target',phase:'active'}},
      {type:'todo.write',items:[{content:'done',status:'completed'}, {content:'next',status:'pending'}]},
      {type:'tool.result',callId:'one',presentation:{card:'terminal',title:'check',output:'private',exitCode:3},isError:true},
      {type:'tool.result',callId:'two',presentation:{card:'diff',diffs:[{path:'edit.js',patch:'private'}]},isError:false},
    ]},
  }
}}
const hub = new AgentHub({dataRoot:join(cwd,'host'), load:async()=>({
  codexBackend:backend,claudeBackend:{id:'claude'},ACP_PRESETS:[],inventory
})})
await hub.start({backendId:'codex',target:{kind:'resume',sessionId:'one',cwd}})
const routes=createAgentRoutes({getHub:()=>hub})
const server=createServer().on('upgrade',(req,socket,head)=>routes.upgrade(req,socket,head))
server.listen(0,'127.0.0.1',()=>console.log(server.address().port))
`

func agentFixture(t *testing.T) (context.Context, *Client, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	node, root := isolatedHost(t, ctx)
	home := filepath.Dir(root)
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", contextServer)
	cmd.Dir = "../../runtime/agent-host"
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "DSH_GO_NO_HOST_ENV_PROBE=1"}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	port, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatal("isolated AgentHub did not start")
	}
	return ctx, &Client{endpoint: "http://127.0.0.1:" + strings.TrimSpace(port), http: &http.Client{}}, home
}

func TestSessionContextHost(t *testing.T) {
	ctx, client, home := agentFixture(t)
	path := filepath.Join(home, "AGENTS.md")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	ch, err := client.Agents(ctx, func(fields) {})
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	cmdArgs := fields{"key": "codex/one", "path": path}
	call := func(op string) fields {
		t.Helper()
		out, err := ch.Call(ctx, op, cmdArgs)
		if err != nil {
			t.Fatal(op, err)
		}
		data, err := json.Marshal(out)
		if err != nil || strings.Contains(string(data), "private") {
			t.Fatal("failed to project safe fields", op)
		}
		return out
	}
	packet := call("handoff")
	if packet["source"].(fields)["sessionId"] != "one" || packet["goals"].([]any)[0].(fields)["objective"] != "target" ||
		packet["verifications"].([]any)[0].(fields)["exitCode"] != float64(3) ||
		packet["files"].([]any)[0].(fields)["path"] != "edit.js" || packet["todo"].([]any)[0].(fields)["text"] != "next" {
		t.Fatal("lost handoff provenance or structured facts")
	}
	if _, err := ch.Call(ctx, "instruction-file", cmdArgs); err == nil || err.Error() != "bad-request" {
		t.Fatal("read without a prior inventory", err)
	}
	if rows := call("inventory")["instructionFiles"].([]any); len(rows) != 2 || rows[1].(fields)["exists"] != false {
		t.Fatal("inventory missing the new file")
	}
	if call("instruction-file")["text"] != "original" {
		t.Fatal("wrong initial contents")
	}
	for _, file := range []string{"AGENTS.md", "New file.md"} {
		dest := filepath.Join(home, file)
		cmdArgs["path"] = dest
		for _, text := range []string{"  \r\n中文 " + strings.Repeat("x", 12000) + "\n", ""} {
			cmdArgs["text"] = text
			if call("instruction-file-save")["path"] != dest || call("instruction-file")["text"] != text {
				t.Fatal("host readback mismatch")
			}
			if body, err := os.ReadFile(dest); err != nil || string(body) != text {
				t.Fatal("disk readback mismatch", err)
			}
		}
	}
	cmdArgs["path"] = home + "/./AGENTS.md"
	if _, err := ch.Call(ctx, "instruction-file-save", cmdArgs); err == nil || err.Error() != "bad-request" {
		t.Fatal("unlisted spelling was authorized", err)
	}
	call("close")
	if _, err := ch.Call(ctx, "handoff", cmdArgs); err == nil || err.Error() != "not-live" {
		t.Fatal("closed host session still readable", err)
	}
}

func TestInstructionSaveNeverReplays(t *testing.T) {
	for _, failure := range []string{"instruction-save-unknown", "instruction-readback-failed"} {
		t.Run(failure, func(t *testing.T) {
			var writes atomic.Int32
			client := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
				wsjson.Write(ctx, ws, fields{"op": "ready", "v": 1})
				for {
					var cmd fields
					if wsjson.Read(ctx, ws, &cmd) != nil {
						return
					}
					switch cmd["op"] {
					case "instruction-file-save":
						writes.Add(1)
						if failure == "instruction-save-unknown" {
							return
						}
					case "instruction-file":
						if cmd["text"] != nil {
							t.Error("body forwarded while verifying")
						}
					default:
						t.Error("unexpected operation")
						return
					}
					wsjson.Write(ctx, ws, fields{"ok": true, "id": cmd["id"], "result": fields{"path": cmd["path"], "text": "different"}})
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			ch, err := client.Agents(ctx, func(fields) {})
			if err != nil {
				t.Fatal(err)
			}
			defer ch.Close()
			_, err = ch.Call(ctx, "instruction-file-save", fields{"key": "k", "path": "file", "text": "new"})
			if err == nil || err.Error() != failure || writes.Load() != 1 {
				t.Fatal("incorrect save outcome", err)
			}
		})
	}
}

func TestHandoffSourceBoundary(t *testing.T) {
	const key = "codex/one"
	source := fields{"backendId": "codex", "sessionId": "one", "eventCount": float64(1), "key": key}
	packet := fields{"scope": "retained-session-log", "v": float64(1), "source": source}
	if _, err := handoffView(key, packet); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []struct {
		target fields
		name   string
		value  any
	}{
		{packet, "scope", "full"}, {packet, "v", float64(2)}, {source, "sessionId", "two"},
		{source, "key", "other"}, {source, "eventCount", nil},
	} {
		before := invalid.target[invalid.name]
		invalid.target[invalid.name] = invalid.value
		if _, err := handoffView(key, packet); err == nil {
			t.Fatal("unexpected handoff field accepted", invalid.name)
		}
		invalid.target[invalid.name] = before
	}
}
