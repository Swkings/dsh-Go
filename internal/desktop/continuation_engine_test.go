package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Use the installed Host's actual Session writer, so the projection is
// reconstructed from native JSONL and not supplied by this test.
const continuationFixture = `
import {join} from "node:path"
import {pathToFileURL} from "node:url"
const load = name => import(pathToFileURL(join(process.argv[1], "node_modules/@deepseek-ai", name, "lib/index.js")))
const {Context}=await load("cordis"), {Session}=await load("dsh-session-store")
const {default:SessionData}=await load("dsh-session-data-persisted")
const jsonl=await load("dsh-session-persistence-jsonl"), {createUserMessage}=await load("dsh-llm")
const ctx=new Context()
try {
  await ctx.plugin(SessionData).await()
  await ctx.plugin(jsonl,{root:join(process.cwd(),"sessions"),compression:"none"}).await()
  const data=await ctx.sessionData.create("retry-fixture",{cwd:process.cwd()})
  try {
    const session=Session.fromData(data,{mode:"create"})
    session.append("turn/start",{turn:1})
    session.append("step/start",{turn:1,step:1})
    session.append("user/message",createUserMessage({content:[{type:"text",text:"fixture"}],source:{kind:"user"}}),{surfaceOp:"append"})
    session.append("assistant/attempt",{turn:1,step:1,stream:[]})
    session.append("todo/write",{todos:[{content:"retry",status:"in_progress"}]})
    session.append("step/end",{turn:1,step:1})
    session.append("turn/end",{turn:1,reason:{kind:"error",error:{code:"TIMEOUT",message:"test timeout"}}})
    await data.flush()
  } finally {await data.close()}
} finally {await ctx.fiber.dispose()}
`

func TestContinuationEngine(t *testing.T) {
	prefix := os.Getenv("DSH_PREFIX")
	if prefix == "" {
		t.Skip("DSH_PREFIX is unset, real DSH was not run")
	}
	prefix, err := filepath.Abs(prefix)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", continuationFixture, prefix)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "DSH_HOME=" + filepath.Join(dir, ".dsh"), "PATH=" + os.Getenv("PATH")}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("could not create isolated fixture: %s", out)
	}
	patch := filepath.Join(dir, "profile.json")
	config, _ := json.Marshal([]any{map[string]any{"id": "session-persistence-jsonl", "config": map[string]any{"root": filepath.Join(dir, "sessions"), "compression": "none"}}})
	if err = os.WriteFile(patch, config, 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	events := make(chan dsh.Event, 64)
	s := New(func(name string, v any) {
		if name == "chat" {
			select {
			case events <- v.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err = s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	const id = "retry-fixture"
	const ending = 6
	open := func() string {
		t.Helper()
		if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		var scope string
		for {
			select {
			case event := <-events:
				switch event.Type {
				case "snapshot":
					if len(event.Messages) != 2 || event.Messages[1].Seq != ending || event.Messages[1].Role != "system" {
						t.Fatal("fixture failure missing")
					}
					if len(event.Todos) != 1 || event.Todos[0] != (dsh.TodoItem{Content: "retry", Status: "in_progress"}) {
						t.Fatal("failed turn lost its unfinished todo list")
					}
					scope = event.Scope
				case "continuation":
					if scope != "" && event.Scope == scope && event.Continuation != nil && *event.Continuation == ending {
						return scope
					}
				case "disconnected":
					t.Fatal("lost session follow")
				}
			case <-ctx.Done():
				t.Fatal("Host did not authorize the failed turn")
			}
		}
	}
	first := open()
	s.Unwatch(watchConnection(t, s))
	second := open()
	if err = s.ContinueConversation(ctx, id, first, ending); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted stale scope", err)
	}
	if err = s.ContinueConversation(ctx, id, second, ending-1); !errors.Is(err, dsh.ErrContinuationExpired) {
		t.Fatal("accepted wrong turn", err)
	}
	if err = s.ContinueConversation(ctx, id, second, ending); err != nil {
		t.Fatal("retry not accepted", err)
	}
	if err = s.ContinueConversation(ctx, id, second, ending); !errors.Is(err, dsh.ErrContinuationExpired) {
		t.Fatal("accepted duplicate retry", err)
	}
	restarted := false
	for {
		select {
		case event := <-events:
			if event.Type == "status" && event.Running {
				if event.Scope != second || len(event.Todos) != 0 {
					t.Fatal("retry retained an earlier scope or todo list")
				}
				restarted = true
			}
			if event.Type == "append" && event.Message.Role == "user" {
				t.Fatal("continued as a new user message")
			}
			if event.Type == "append" && event.Message.Role == "system" {
				if !restarted {
					t.Fatal("missing retry turn start")
				}
				// The unconfigured provider fails locally. Inspect the native
				// log to tell a true retry from an ordinary empty chat turn.
				c, err := s.active()
				if err != nil {
					t.Fatal(err)
				}
				type dict = map[string]any
				value, err := c.Call(ctx, "session/page", dict{"request": dict{
					"address": dict{"kind": "session", "sessionId": id}, "throughSeq": event.Message.Seq,
				}})
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range value.(dict)["records"].([]any) {
					e := row.(dict)["event"].(dict)
					if e["type"] != "user/message" || e["seq"].(float64) <= ending {
						continue
					}
					message := e["data"].(dict)
					if message["source"].(dict)["kind"] != "retry" || len(message["content"].([]any)) != 0 {
						t.Fatal("not an empty native retry")
					}
					return
				}
				t.Fatal("retry record not persisted")
			}
		case <-ctx.Done():
			t.Fatal("retry was never started")
		}
	}
}
