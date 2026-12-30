//go:build production && webviewtest

package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/Swkings/dsh-Go/internal/vault"
	agenthost "github.com/Swkings/dsh-Go/runtime/agent-host"
	bridge "github.com/Swkings/dsh-Go/runtime/bridge/dsh-go-bridge"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/zalando/go-keyring"
)

//go:embed build/desktop/webview_test.js
var exerciseWebview string

//go:embed internal/desktop/testdata/profile.dshgo
var exampleProfile []byte

// GTK records the process main thread at package initialization. The testing
// package normally runs each test on another goroutine.
var mainLoop = make(chan func())

func TestMain(m *testing.M) {
	go func() {
		m.Run()
		close(mainLoop)
	}()
	for run := range mainLoop {
		run()
	}
}

// Exercise the packaged HTML, generated bindings and real Host without using
// the operator's profile or a model credential. Requires a graphical session.
func TestWebView(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	checkPacks := webviewPacks(t)
	base, secret := testengine.Start(t, "--patch", webviewPatch(t))
	checkAgent := webviewAgent(t)
	workspace := t.TempDir()
	// Skills are resolved relative to the nearest repository, including ancestors of TMPDIR.
	if err := os.Mkdir(filepath.Join(workspace, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(workspace, ".dsh", "skills")
	if err := os.MkdirAll(skills, 0700); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: project-guide\ndescription: Local skill fixture\ndisable-model-invocation: true\n---\nPrivate skill contents.\n"
	if err := os.WriteFile(filepath.Join(skills, "project-guide.md"), []byte(skill), 0600); err != nil {
		t.Fatal(err)
	}
	uiSkill := filepath.Join(skills, "dsh-go-ui")
	if err := os.Mkdir(uiSkill, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiSkill, "SKILL.md"), []byte("---\nname: dsh-go-ui\ndescription: UI fixture\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workspace, ".dsh", "dsh-go"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "webview.txt"), []byte("native file read"), 0600); err != nil {
		t.Fatal(err)
	}
	var login map[string]string
	var account *wiretest.Account
	if os.Getenv("DSH_TEST_ISOLATED_KEYRING") == "1" {
		server := wiretest.Start(t, base, secret, true)
		account = server.AddAccount(t)
		login = map[string]string{"server": server.URL, "password": account.Password}
	} else {
		keyring.MockInit()
	}
	done := make(chan error, 1)
	var planned, eventPlanned atomic.Bool
	var lightRequested atomic.Bool
	relay := webviewGroupModel(t)
	mcp := &testengine.MCPServer{T: t}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/relay/chat/completions" {
			relay(w, r)
			return
		}
		if r.URL.Path == "/mcp" {
			mcp.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"harbor-ui","name":"Harbor UI"}]}`))
			return
		}
		type tool struct {
			Type     string
			Function struct{ Name string }
		}
		var body struct {
			Temperature *float64 `json:"temperature"`
			MaxTokens   int      `json:"max_tokens"`
			Context     *int     `json:"openai_max_context"`

			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Tools    []tool `json:"tools"`
			Choice   tool   `json:"tool_choice"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		raw, err := io.ReadAll(r.Body)
		if r.URL.Path != "/chat/completions" || err != nil || json.Unmarshal(raw, &body) != nil {
			t.Error("invalid local model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		request := string(raw)
		if body.Model == "cabin" {
			if lightRequested.Swap(true) || !body.Stream || len(body.Messages) != 2 ||
				body.Messages[0].Role != "system" || body.Messages[1].Role != "user" ||
				body.Messages[1].Content != "Local message" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected local companion context, duplicate request or credentials")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Cabin reply\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
			return
		}
		if body.Model == "voyage" || body.Model == "voyage-planner" {
			for _, private := range []string{"eventRules", "private-berth", "hiddenRoute", "Moon reef", "Mooring confirmed", "Harbor badge", "raw-docking-proposal", "Unsent navigation note", "Alongside pier"} {
				if strings.Contains(request, private) {
					t.Error("private card data in Voyage model request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
		}
		if body.Model == "voyage" {
			n := len(body.Messages)
			if !eventPlanned.Load() || !body.Stream || n < 2 || body.Messages[n-1].Role != "user" ||
				len(body.Tools) != 1 || body.Tools[0].Type != "function" || body.Tools[0].Function.Name != "update_state" ||
				strings.Contains(request, "Sail together") || strings.Contains(request, "Private chart") {
				t.Error("unexpected Voyage story, state summary or tool request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body.Messages[n-1].Content == "Enter port" {
				if body.Messages[n-2].Role != "system" || body.Messages[n-2].Content != "Harbor signal {{user}}" ||
					strings.Count(request, "Harbor signal") != 1 {
					t.Error("expected one literal event prompt on the following turn")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"In port\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
				return
			}
			if body.Messages[n-1].Content != "Set sail" || body.Messages[n-2].Role != "system" ||
				body.Messages[n-2].Content != `{"cargo":4}` || strings.Contains(request, "Harbor signal") {
				t.Error("unexpected state or premature event prompt")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(`data: {"choices":[{"delta":{"content":"Land ","tool_calls":[{"index":0,"id":"load","type":"function","function":{"name":"update_state","arguments":"{\"ops\":[{\"op\":\"add\",\"path\":\"/cargo\","}}]}}]}

data: {"choices":[{"delta":{"content":"ahead","tool_calls":[{"index":0,"function":{"arguments":"\"value\":2,\"why\":\"loaded\"}]}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`))
			return
		}
		if body.Model == "planner" || body.Model == "voyage-planner" {
			var input struct {
				Recent     []struct{ Text string }
				EventNames []string
			}
			if body.Stream || len(body.Tools) != 1 || body.Choice.Type != "function" || body.Choice.Function.Name != "direct" ||
				body.Tools[0] != body.Choice || len(body.Messages) != 2 || body.Messages[1].Role != "user" ||
				json.Unmarshal([]byte(body.Messages[1].Content), &input) != nil {
				t.Error("unexpected Tavern director tool request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			events := "[]"
			if body.Model == "voyage-planner" {
				if len(input.EventNames) != 1 || input.EventNames[0] != "dock" || strings.Contains(request, "Harbor signal") ||
					len(input.Recent) != 1 || input.Recent[0].Text != "At anchor" || eventPlanned.Swap(true) {
					t.Error("unexpected Voyage event names or branch history")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				events = `[{"name":"dock","data":"raw-docking-proposal"}]`
			} else if len(input.Recent) != 4 ||
				input.Recent[0].Text != "Time?" || input.Recent[1].Text != "Before sunrise" ||
				input.Recent[2].Text != "Forecast?" || input.Recent[3].Text != "Clear skies" || planned.Swap(true) {
				t.Error("unexpected Tavern director branch history")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			args, _ := json.Marshal(`{"notes":"Private chart","beat":"The tide is rising","prefetch":[],"events":` + events + `,"suggestions":[
				{"text":"Wait","risk":"Delay"},{"text":"Sail east","risk":"Rough water"},{"text":"Return","risk":"Lost time"}]}`)
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"tool_calls":[{"id":"plan","type":"function","function":{"name":"direct","arguments":` + string(args) + `}}]}}]}`))
			return
		}
		if body.Model != "local" || !body.Stream ||
			body.Temperature == nil || *body.Temperature != 0 || body.MaxTokens != 2500 || body.Context != nil ||
			len(body.Messages) == 0 || body.Messages[len(body.Messages)-1].Content != "Forecast?" {
			t.Error("unexpected local model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"Clear skies"}}]}

data: {"model":"weather","choices":[],"usage":{"prompt_tokens":19,"completion_tokens":4,"prompt_cache_hit_tokens":7}}

data: [DONE]

`))
	}))
	defer model.Close()
	picker := webviewGroupPicker(t, webviewHistory(t))
	mainLoop <- func() { done <- runWindow(base, secret, workspace, login, picker, model.URL) }
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	checkPacks()
	checkAgent()
	if !lightRequested.Load() {
		t.Error("local companion did not reach the reviewed model")
	}
	if !planned.Load() || !eventPlanned.Load() {
		t.Fatal("director tool request missing")
	}
	if account != nil && !account.Revoked.Load() {
		t.Fatal("device revocation missing")
	}
}

func webviewAgent(t *testing.T) func() {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DSH_GO_HOST_HOME", filepath.Join(home, ".dsh-go", "host"))
	script, err := filepath.Abs("build/desktop/agent_test.mjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", script)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "PATH=" + home, "DSH_GO_NO_HOST_ENV_PROBE=1", "DSH_GO_GATEWAY_HOST=127.0.0.1"}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Wait() })
	ready := make(chan bool, 1)
	go func() {
		line, _ := bufio.NewReader(output).ReadString('\n')
		ready <- line == "ready\n"
	}()
	select {
	case ok := <-ready:
		if !ok {
			t.Fatal("isolated Agent Host failed to start")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("isolated Agent Host timed out")
	}
	return func() {
		t.Helper()
		path := filepath.Join(home, ".dsh-go", "uploads", "webview.bin")
		want := make([]byte, (2<<20)+4)
		want[0], want[(2<<20)-1] = 255, 42
		copy(want[2<<20:], "tail")
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, want) {
			t.Fatal("Agent file differs from the selected bytes")
		}
		var delivery struct {
			ClientMessageID, Placement, Text string
			Images                           []struct {
				Width, Height int
				MediaType     string
			}
		}
		data, err = os.ReadFile(filepath.Join(home, "deliveries"))
		if err != nil || json.Unmarshal(data, &delivery) != nil || delivery.ClientMessageID == "" || delivery.Placement != "turn" ||
			delivery.Text != "Review sample\n\nAttached file: "+path {
			t.Fatal("expected exactly one Agent delivery with the published file")
		}
		if len(delivery.Images) != 1 || delivery.Images[0].Width != 1600 || delivery.Images[0].Height != 900 ||
			delivery.Images[0].MediaType != "image/jpeg" {
			t.Fatal("expected a single resized Agent image within the advertised limits")
		}
		if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
			t.Fatal("expected only the submitted file in the session folder")
		}
	}
}

// Install through the real catalog before opening the WebView. A fresh library
// reads the persisted result after the window exits, independently of the DOM.
func webviewPacks(t *testing.T) func() {
	t.Helper()
	var library tavern.Library
	for _, v := range []struct{ version, localID, name, member string }{
		{"spring", "lookout", "Pier lookout", "Pier guide"},
		{"summer", "pilot", "Harbor pilot", "Port guide"},
	} {
		var buf bytes.Buffer
		archive := zip.NewWriter(&buf)
		for name, content := range map[string]string{
			"pack.json": `{"formatVersion":1,"packId":"port.manual","name":"Port manual","packVersion":"` + v.version +
				`","dshgo":{"cast":[{"id":"` + v.localID + `","card":{"name":"` + v.member + `","first_mes":"Follow the lights"}}]},` +
				`"resources":[{"localId":"` + v.localID + `","kind":"castCard","path":"crew.json"},` +
				`{"localId":"chart","kind":"lorebook","path":"chart.json","entries":[{"localId":"beacon","pointer":"/entries/0"}]},` +
				`{"localId":"rewrite","kind":"regex","path":"rewrite.json"}]}`,
			"crew.json":    "\ufeff" + `{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"` + v.name + `"},"unknown":false}` + "\r\n",
			"chart.json":   `{"entries":[{"constant":true,"enabled":true,"content":"Unsent navigation note"}]}`,
			"rewrite.json": `{"findRegex":"In port","replaceString":"Alongside pier","placement":[2],"markdownOnly":true}`,
		} {
			entry, err := archive.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(entry, content); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := library.ImportPack(t.Context(), buf.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		t.Helper()
		var reopened tavern.Library
		versions, err := reopened.Packs(true)
		if err != nil || len(versions) != 2 || versions[0].Removed || !versions[1].Removed ||
			versions[1].Ref.PackVersion != "summer" || versions[1].Availability.Revision != 2 {
			t.Fatal("unexpected saved gameplay pack versions", err)
		}
		scope, err := reopened.Bindings(tavern.PackTarget{Kind: "global"})
		if err != nil || len(scope.Bindings) != 1 || scope.Token.Revision != 2 {
			t.Fatal("expected only the create and disable operations", err)
		}
		binding := scope.Bindings[0]
		if binding.PackRef != versions[0].Ref || binding.Enabled || binding.Removed || binding.Unavailable || binding.OnceEpoch != 1 {
			t.Fatal("expected the disabled spring binding")
		}
		raw, _, err := reopened.PackResource(versions[1].Ref, "pilot")
		if err != nil {
			t.Fatal(err)
		}
		shelf, err := reopened.Shelf()
		if err != nil {
			t.Fatal(err)
		}
		var target tavern.PackTarget
		var pierGuide string
		pilots, guides := 0, 0
		var reviewed bool
		for _, c := range shelf {
			switch c.Card.Name {
			case "Lighthouse":
				checkWebviewGroup(t, &reopened, c)
				drafts, err := reopened.CardDrafts(c.Card.ID)
				if err != nil || len(drafts) != 1 || drafts[0].Name != "Unselected name" || c.Card.Description != "Coastal watch" {
					t.Fatal("selected changes and saved draft diverged", err)
				}
				reviewed = true
			case "Voyage":
				if len(c.Chats) != 2 {
					t.Fatal("expected the active story and the manual Voyage chat")
				}
				manual, err := reopened.Open(c.Card.ID, c.Chats[1].ID)
				if err != nil || len(manual.Messages) != 5 || manual.Messages[1].Content != "Check the log" ||
					manual.Messages[2].Content != "Full speed" || manual.Messages[3].Content != "Raise sail" ||
					manual.Messages[4].Content != "Change course" || manual.ScriptSent != "" || manual.ScriptReply != "" ||
					manual.ScriptContinuation != "" || len(manual.ScriptContinuations) != 0 {
					t.Fatal("expected only the manual lines without reusable script receipts", err)
				}
				target = tavern.PackTarget{Kind: "chat", CardID: c.Card.ID, ChatID: c.Chats[0].ID}
			case "Pier guide":
				if pierGuide != "" || len(c.Chats) != 0 {
					t.Fatal("expected a single independent Pier guide")
				}
				pierGuide = c.Card.ID
			case "Pier lookout":
				t.Fatal("created an unselected cast member")
			case "Port guide":
				guides++
				if c.Card.Greeting != "Follow the lights" || len(c.Chats) != 0 {
					t.Fatal("manifest member not preserved")
				}
			case "Harbor pilot":
				pilots++
				card, _, err := reopened.ExportCard(c.Card.ID, true)
				if err != nil || !bytes.Equal(card, raw) || len(c.Chats) != 0 {
					t.Fatal("cast original or empty chat list missing", err)
				}
			}
		}
		if !reviewed {
			t.Fatal("missing selected draft owner")
		}
		if pilots != 1 || guides != 1 {
			t.Fatalf("created %d pilots and %d guides, want one of each", pilots, guides)
		}
		chat, err := reopened.Bindings(target)
		if err != nil || len(chat.Bindings) != 1 || chat.Token.Revision != 2 {
			t.Fatal("expected chat binding creation and alias edit", err)
		}
		linked := chat.Bindings[0]
		if linked.Enabled || linked.PackRef != binding.PackRef || len(linked.Aliases) != 1 ||
			linked.Aliases["harborChart"] != binding.BindingID || len(linked.CastImports) != 1 {
			t.Fatal("chat alias or cast link did not survive the edit")
		}
		ref := linked.CastImports["lookout"]
		cast, err := reopened.ReadPackCast(ref.DomainID, ref.OperationID)
		if err != nil || cast == nil || !cast.FromManifest || cast.Ref != binding.PackRef ||
			cast.LocalCastID != "lookout" || cast.CharacterID != pierGuide {
			t.Fatal("expected the confirmed spring manifest character", err)
		}
	}
}

func webviewPatch(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, agenthost.Files); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, bridge.Managed); err != nil {
		t.Fatal(err)
	}
	fixture, err := filepath.Abs("build/desktop/present_test.mjs")
	if err != nil {
		t.Fatal(err)
	}
	cordis, err := filepath.Abs("internal/dsh/testdata/cordis.mjs")
	if err != nil {
		t.Fatal(err)
	}
	usage, err := filepath.Abs("examples/plugins/dsh-go-example-usage/lib/index.js")
	if err != nil {
		t.Fatal(err)
	}
	plugins := []map[string]any{
		{"id": "usage", "name": usage, "config": map[string]any{"ledgerPath": nil}},
		{"id": "interop-cordis", "name": cordis},
		{"id": "timeline-experimental", "name": "@deepseek-ai/dsh-timeline"},
		{"id": "webview-present", "name": fixture},
	}
	for _, feature := range []string{"speech", "companion", "native"} {
		plugins = append(plugins, map[string]any{
			"id":   "dsh-go-" + feature,
			"name": filepath.Join(dir, "lib", "web-"+feature+"-plugin.js"),
		})
	}
	data, err := json.Marshal([]map[string]any{{"insert": plugins}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "web.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Substitute only the native file selection. The archive and the frontend's
// preview, confirmation and read-back all use production code.
func webviewPlugin(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	example := os.DirFS("examples/plugins/dsh-go-example-usage")
	if err := os.CopyFS(filepath.Join(root, "package"), example); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	compressed := gzip.NewWriter(&data)
	writer := tar.NewWriter(compressed)
	if err := errors.Join(writer.AddFS(os.DirFS(root)), writer.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "usage.tgz")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func webviewHistory(t *testing.T) desktop.TavernPicker {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entry, err := w.Create("chat_sessions/bay.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte(`{"title":"Bay history","current_message_id":2,"messages":[
 {"id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"Time?"}]},
 {"id":2,"parent_id":1,"fragments":[{"type":"RESPONSE","content":"Before sunrise"}]},
 {"id":3,"parent_id":1,"fragments":[{"type":"RESPONSE","content":"Other choice"}]}]}`)); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(t.TempDir(), "voyage.json")
	if err = os.WriteFile(card, []byte(`{"spec":"chara_card_v3","data":{"name":"Voyage","first_mes":"At anchor","extensions":{
"tavern_helper":{"scripts":[{"id":"aboard","name":"Crew","enabled":true,
"button":{"buttons":[{"name":"Board"},{"name":"Mark"}]},
"content":"let n = 0;eventOnButton('Mark', () => triggerSlash('/echo mark ' + ++n));eventOn('MESSAGE_SENT', () => triggerSlash('/echo log ' + ++n + ': ' + getChatMessages(-1)[0].message));eventOnButton('Board', async () => {await replaceVariables({aboard:true});await triggerSlash('/echo ' + getChatMessages(-1)[0].message);await triggerSlash('/setinput Set sail')})"},
{"id":"writer","name":"Log writer","enabled":true,
"content":"let n = 0;eventOn('MESSAGE_SENT', async () => {const mark = ++n + ': ' + getChatMessages(-1)[0].message;await insertOrAssignVariables({mark});await triggerSlash('/echo write ' + mark);await triggerSlash('/setinput Writer ' + n)})"},
{"id":"reader","name":"Signal reader","enabled":true,
"content":"let n = 0;eventOn('MESSAGE_SENT', async () => {const text = 'read ' + ++n + ' / ' + getVariables().mark;await triggerSlash('/echo ' + text);await triggerSlash('/setinput ' + text)})"}]},
"dshgo":{"v":1,"state":{"schema":{"type":"object","properties":{
"cargo":{"type":"integer","default":0,"x-dsh-step":5},
"hiddenRoute":{"type":"string","default":"Moon reef","x-dsh-hidden":true}}},
"rules":[{"id":"board","when":true,"do":[{"type":"state","ops":[{"op":"add","path":"/cargo","value":1,"why":"board"}]}]}]},
"director":{"eventRules":{"v":1,"rules":[{"id":"private-berth","name":"dock","once":true,
"when":{"==":[{"var":"hiddenRoute"},"Moon reef"]},"expect":[{"path":"/cargo","exists":true,"value":7}],
"do":[{"type":"notice","text":"Mooring confirmed"},{"type":"unlock","id":"port","kind":"achievement","title":"Harbor badge"},
{"type":"prompt","text":"Harbor signal {{user}}"}]}]}},
"story":{"acts":[{"id":"out","title":"Departure","goal":"Sail together","maxTurns":1},{"id":"in","title":"Arrival"}],"endings":[{"id":"port","title":"Safe port","when":true}]}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	plugin := webviewPlugin(t)
	return func(_ context.Context, kind string) (string, string, func(), error) {
		if kind == "plugin" {
			return plugin, filepath.Base(plugin), func() {}, nil
		}
		if kind == "card" {
			return card, filepath.Base(card), func() {}, nil
		}
		if kind != "backup" {
			return "", "", nil, errors.New("unexpected file type")
		}
		return path, filepath.Base(path), func() {}, nil
	}
}

func runWindow(base, secret, workspace string, login map[string]string, picker desktop.TavernPicker, model string) error {
	var passed atomic.Bool
	var step atomic.Int32
	var idle *time.Timer
	service := desktop.NewWithPlatform(func(name string, data any) { application.Get().Event.Emit(name, data) }, nil, desktop.Platform{
		Drafts:         vault.Record("chat-drafts-v1"),
		Computers:      vault.Record("computers-v1"),
		SSH:            vault.Record("ssh-profiles-v1"),
		Compactions:    vault.Record("chat-compactions-v1"),
		BackupKey:      vault.Record("remote.session_backup.v1.key"),
		CompanionLight: vault.Record("companion-light-v1"),
		TavernPicker:   picker,
	})
	service.UpdateTray = func(desktop.NativeLabels) {}
	app := application.New(application.Options{
		Name:     "DSH Go UI test",
		Services: []application.Service{application.NewService(service)},
		// Quitting inside a scheme request can destroy WebKit before its response is delivered.
		RawMessageHandler: func(_ application.Window, message string, _ *application.OriginInfo) {
			if message == "dsh-webview-test-passed" {
				passed.Store(true)
				application.Get().Quit()
			}
		},
		Assets: application.AssetOptions{
			Handler:        application.AssetFileServerFS(assets),
			DisableLogging: true,
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/test-desktop-login":
						path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "autostart", "io.github.swkings.dshgo.desktop")
						data, err := os.ReadFile(path)
						exe, _ := os.Executable()
						switch {
						case errors.Is(err, os.ErrNotExist):
							io.WriteString(w, "off")
						case err == nil && bytes.Contains(data, []byte("Exec=\""+exe+"\" --minimized\n")):
							io.WriteString(w, "on")
						default:
							w.WriteHeader(http.StatusConflict)
						}
					case "/test-workspace-layout":
						state, err := service.LoadWorkspaceSelection()
						org := state.Organization
						if err != nil || org == nil || state.WorkspaceID == "" || org.Groups[state.WorkspaceID] != "Harbor" ||
							len(org.Recent) != 1 || org.Recent[0] != filepath.Dir(workspace) {
							w.WriteHeader(http.StatusConflict)
							return
						}
						if len(org.Pinned) == 1 && org.Pinned[0] == state.WorkspaceID {
							io.WriteString(w, "pinned")
						} else if len(org.Pinned) == 0 {
							io.WriteString(w, "grouped")
						}
					case "/test-session-seen":
						saved, err := service.LoadSessionSeen()
						rows, listErr := service.Sessions(r.Context())
						for _, row := range rows {
							if err == nil && listErr == nil && saved.Baseline != nil && row.Title == "WebView session" &&
								row.UpdatedAt > 0 && saved.Seen[row.SessionID] == row.UpdatedAt {
								io.WriteString(w, "ok")
								return
							}
						}
						w.WriteHeader(http.StatusConflict)
					case "/test-model":
						w.Write([]byte(model))
					case "/test-profile":
						w.Write(exampleProfile)
					case "/test-cloud":
						w.Header().Set("Cache-Control", "no-store")
						_ = json.NewEncoder(w).Encode(login)
					case "/test-login":
						w.Header().Set("Cache-Control", "no-store")
						w.Write([]byte(base + "/?token=" + url.QueryEscape(secret)))
					case "/test-replay":
						data, err := share.Encode(share.Draft{Title: "Local replay", Start: "2026-03-16T10:00:00Z",
							Entries: []share.Entry{{Type: "user", Text: "Replay prompt"}, {Type: "reply", T: 250, Text: "Replay answer\n\n~~~dsh-ui\n" +
								`{"type":"stack","children":[{"type":"metric","label":"Shipments","value":7},{"type":"chart","kind":"bar","categories":["A","B"],"values":[-2,3]},` +
								`{"type":"chart","kind":"bubble","series":[[1,3,1],[2,5,4]],"trend":true},` +
								`{"type":"chart","kind":"radar","categories":["A","B","C"],"series":[1,2,3]},` +
								`{"type":"chart","kind":"gauge","value":75,"target":80},` +
								`{"type":"chart","kind":"heatmap","matrix":[[1,2],[-3,null]]},` +
								`{"type":"chart","kind":"combo","categories":["A","B"],"series":[[2,3],{"kind":"line","axis":"right","values":[60,80]}]},` +
								`{"type":"chart","kind":"stackedArea","categories":["A","B"],"series":[[2,-2],[1,1]]},` +
								`{"type":"chart","kind":"gantt","tasks":[{"name":"Departure","date":"2026-01-01"}]},` +
								`{"type":"chart","kind":"waterfall","steps":[["Start",10],["Change",-2],{"name":"Net","total":true}]},` +
								`{"type":"quiz","question":"Pick the sum","options":["Four","Seven"],"answer":1},` +
								`{"type":"checklist","items":["Compass","Anchor"]},` +
								`{"type":"chart","kind":"boxplot","boxes":[{"values":[30,2,3,4,5,6,7,8,9,1]}]},` +
								`{"type":"chart","kind":"kline","candles":[["2026-12-02",11,11.5,10,10.5,900]]},` +
								`{"type":"timer","seconds":1},` +
								`{"type":"plot","x":[-2,2],"yRange":[-4,4],"fn":["x^2",{"name":"Line","expr":"2*x","domain":[0,2]}]}]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"v":2,"type":"stack","data":{"price":5000,"qty":2},"calc":{"total":"price*qty"},"children":[` +
								`{"type":"metric","label":"Total","value":{"=":"total","prefix":"¥","digits":0}},` +
								`{"type":"stepper","label":"Qty","bind":"qty","min":1,"max":9},` +
								`{"type":"table","columns":["Item","Qty","Unit","Total"],"rows":[["A",{"$":"data.qty"},5000,{"=":"total","digits":0}]]}]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"type":"options","title":"Dock","options":["Harbor","Pier"]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"v":2,"type":"form","title":"Travel","children":[{"type":"stepper","label":"Days","bind":"days","value":3,"min":1,"max":9}]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"title":"Trip","items":[{"type":"stat","label":"Miles","value":"78"},{"type":"button","label":"Plan","action":"plan"}]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"v":2,"type":"tabs","items":[{"label":"Map","children":[{"type":"list","items":[{"title":"Harbor","icon":"star"}]}]},` +
								`{"label":"Route","children":[{"type":"grid","columns":2,"children":[` +
								`{"type":"collapsible","label":"Stages","children":[{"type":"timeline","items":[{"label":"Start","children":[{"type":"text","text":"Checked in"}]}]}]},` +
								`{"type":"carousel","items":[{"label":"Day","children":[{"type":"text","text":"Depart"}]},{"label":"Night","children":[{"type":"text","text":"Arrive"}]}]}` +
								`] }]}]}` + "\n~~~\n\n~~~dsh-ui\n" +
								`{"v":2,"type":"stack","children":[{"type":"badge","text":"Transit"},{"type":"keyValue","items":[["Station","Harbor"]]}]}` + "\n~~~"},
								{Type: "user", T: 500, Text: "[dsh-ui reply] Dock\nSelect: Harbor"}}})
						if err != nil {
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						w.Write(data)
					case "/test-workspace":
						w.Write([]byte(workspace))
					case "/test-hide-footer", "/test-restore-footer":
						file := filepath.Join(workspace, ".dsh", "dsh-go", "ui.json")
						var err error
						if r.URL.Path == "/test-hide-footer" {
							const settings = `{"version":1,"hide":["turnFooter"],"composer":{"quickActions":[
								{"label":"核对","action":{"type":"send","text":"请核对草稿"}},
								{"label":"命令","action":{"type":"send","text":"/help"}}
							]}}`
							err = os.WriteFile(file, []byte(settings), 0600)
						} else {
							err = os.Remove(file)
						}
						if err != nil {
							w.WriteHeader(http.StatusInternalServerError)
						} else {
							io.WriteString(w, "ok")
						}
					case "/test-file-change":
						if err := os.WriteFile(filepath.Join(workspace, "webview.txt"), []byte("updated by native Host"), 0600); err != nil {
							w.WriteHeader(http.StatusInternalServerError)
						}
					case "/test-step":
						step.Add(1)
						idle.Reset(55 * time.Second)
					default:
						next.ServeHTTP(w, r)
					}
				})
			},
		},
	})
	// Command dispatch requires a foreground document. CI uses a private display.
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "DSH Go UI test", Width: 1100, Height: 720, URL: "/",
		JS: exerciseWebviewGroup + "\n" + exerciseWebview,
	})
	// Limit stalls at a checkpoint. The go test timeout bounds the full run.
	idle = time.AfterFunc(55*time.Second, app.Quit)
	defer idle.Stop()
	if err := app.Run(); err != nil {
		return err
	}
	if !passed.Load() {
		return errors.New("WebView did not complete " + []string{
			"language", "desktop settings", "login item registration", "login item removal", "tray preference",
			"Agent history preview", "Agent resume and attach", "Agent image limit", "Agent file delivery", "Agent output and stop", "Agent paginated child history",
			"offline dshgo replay", "empty private sharing history", "offline porch card", "sandboxed island", "Tavern shelf", "Tavern card", "Tavern greeting", "settings without losing draft", "Tavern card draft review", "Tavern persona and draft", "Tavern readback", "Tavern manual group", "Tavern group readback", "Tavern default persona", "Tavern manual lines", "Tavern undo subtree", "Tavern hide and restore", "Tavern delete chat", "DeepSeek archive selection", "DeepSeek archive deduplication", "Tavern saved sampling and budgets", "Tavern usage receipt", "Tavern usage by chat", "Tavern director tool", "Tavern director settings and draft", "Tavern recent group", "Tavern story import", "Tavern manual script consent and receipt",
			"Tavern shared variables and automatic script group", "Tavern script review and draft", "Tavern state edit and readback",
			"Tavern card event proposal", "Tavern story progress and event settlement", "Tavern event prompt delivery",
			"Tavern pack draft preview", "Tavern pack versions", "Tavern binding preview", "Tavern binding readback", "Tavern binding disable",
			"Tavern independent cast", "Tavern pack removal", "Tavern removed pack filter", "Tavern chat pack links", "Tavern alias edit",
			"Tavern group custom events", "Tavern group listener consent", "Tavern group listener handoff",
			"workshop theme and pet", "login and language switch", "optional speech bundle", "confirm voice bundle", "verify voice bundle", "voice service",
			"guide draft", "profile preview", "profile readback", "profile code roundtrip", "default permission roundtrip", "discover and save provider", "remove provider key and route", "create disabled MCP", "find disabled MCP", "probe disabled MCP", "enable and remove MCP", "restore Agent preset",
			"subagent model selection", "restore runtime preference", "restore subagent depth", "companion memory", "companion search and clear", "workspace sync", "workspace creation", "workspace group and pin readback", "recent folder", "session rename", "pin and archive",
			"workspace archive actions",
			"timeline checkpoint", "list skill sessions", "load project skills", "read skill details", "open skill target", "apply project skill to draft", "open workspace references", "insert workspace reference", "run plan commands", "stage attachments", "post message and files", "preview uploaded image", "read plugin tool card", "preview presented workspace file", "hide turn footer", "restore turn footer", "session usage", "native panel scoped to the current chat", "cancel encrypted sharing before upload", "search session content", "archive conversation", "archived row", "restore dialog", "restore local draft", "switch edited replies", "file search and preview", "file change stream", "stop dynamic plugin", "retained plugin versions",
			"confirm plugin removal", "verify plugin removal", "native usage panel", "browse bundled market", "inspect local plugin archive", "compare installed plugins",
			"new conversation in a folder",
			"recent workspace without a manual selection",
			"cloud sign in", "cloud trust and session read", "backup capability check", "cloud logout",
		}[step.Load()])
	}
	return nil
}
