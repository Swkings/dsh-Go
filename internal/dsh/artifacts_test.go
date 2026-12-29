package dsh

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestArtifactsDartTranscripts(t *testing.T) {
	// Keep the app and wire fixtures as-is. The Flutter artifact tests
	// expect an explicit report, a fallback pair and no running-turn card.
	for _, tc := range []struct {
		path string
		want []TurnArtifacts
	}{
		{"../../app/test/chat/fixtures/follow_artifacts.jsonl", []TurnArtifacts{
			{1, 13, []Artifact{{"/root/workspace/out/report.pdf", "delivered", "2026 Q3 销售汇总"}, {"/root/workspace/out/chart.png", "delivered", ""}}},
			{2, 32, []Artifact{{"/root/workspace/site/index.html", "written", ""}, {"/root/workspace/out/summary.xlsx", "linked", ""}}},
		}},
		{"../../packages/dsh_client/test/fixtures/follow_presented.jsonl", []TurnArtifacts{
			{1, 17, []Artifact{{"/root/workspace/out/report.pdf", "delivered", "季度销售报告(终版)"}, {"/root/workspace/out/chart.png", "delivered", ""}, {"/root/workspace/out/data.xlsx", "delivered", "原始数据"}}},
		}},
	} {
		raw, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		var header object
		var records []any
		for i, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
			var frame object
			if err := json.Unmarshal(line, &frame); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				header = obj(frame["header"])
			} else {
				records = append(records, frame)
			}
		}
		for _, split := range []int{0, 12, len(records)} {
			var groups []TurnArtifacts
			state := transcript{emit: func(e Event) {
				if e.Type != "snapshot" && (e.Type != "status" || e.Running) && len(e.Artifacts) > 0 {
					t.Fatalf("files surfaced before turn end on %s", e.Type)
				}
				groups = append(groups, e.Artifacts...)
			}}
			if err := state.snapshot(object{"cursor": float64(split - 1), "records": records[:split], "header": header}); err != nil {
				t.Fatal(err)
			}
			for _, event := range records[split:] {
				if err := state.apply(delivery{item: event}); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(groups, tc.want) {
				t.Fatalf("%s at %d: %+v", tc.path, split, groups)
			}
		}
		for _, subagent := range []bool{false, true} {
			state := transcript{subagent: subagent}
			page, _, err := state.readPage(object{"records": records, "header": header}, int64(len(records)))
			if err != nil || (!subagent && !reflect.DeepEqual(page.Artifacts, tc.want)) || subagent && len(page.Artifacts) > 0 {
				t.Fatalf("history mismatch %v: %+v", err, page.Artifacts)
			}
		}
	}
}

func TestArtifactsOnlyCurrentFinishedTurn(t *testing.T) {
	const stream = `[
	{"type":"deliverables/presented","data":{"turn":1,"callId":"x","files":[{"path":"missing-start.pdf"}]}},
	{"type":"turn/end","data":{"turn":1}},
	{"type":"turn/start","data":{"turn":2}},
	{"type":"tool/call","data":{"turn":2,"name":"write","arguments":"{broken","callId":"w"}},
	{"type":"tool/result","data":{"turn":2,"message":{"toolCallId":"w","content":[]},"meta":{"operation":"create","path":"/host/card.pdf"}}},
	{"type":"tool/call","data":{"turn":2,"name":"str_replace_editor","arguments":{"command":"create","path":"add.ODT"},"callId":"e"}},
	{"type":"tool/result","data":{"turn":2,"message":{"toolCallId":"e"}}},
	{"type":"tool/call","data":{"turn":2,"name":"write","arguments":{"file_path":"no.png","content":"x"},"callId":"bad"}},
	{"type":"tool/result","data":{"turn":2,"message":{"toolCallId":"bad","isError":true},"meta":{"operation":"create"}}},
	{"type":"deliverables/presented","data":{"turn":1,"callId":"x","files":[{"path":"wrong-turn.pdf"}]}},
	{"type":"turn/end","data":{"turn":2}},
	{"type":"turn/start","data":{"turn":3}},
	{"type":"deliverables/presented","data":{"turn":3,"callId":"c","files":[
		{"path":"token=synthetic.zip"},{"path":"doc.md","description":"token=synthetic"},
		{"path":"doc.md ","description":"visible"},{"path":"bad","description":false},
		{"path":"file://remote/share"},{"path":"https://example.org"},{"path":"a\u202eb.pdf"}]}},
	{"type":"turn/end","data":{"turn":3}},
	{"type":"turn/start","data":{"turn":4}},
	{"type":"assistant/message","data":{"turn":4,"message":{"content":[{"type":"text","text":"[x](add.ODT)"}]}}},
	{"type":"turn/end","data":{"turn":4}}
	]`
	var events []object
	if err := json.Unmarshal([]byte(stream), &events); err != nil {
		t.Fatal(err)
	}
	state := transcript{}
	state.artifacts.cwd = "/ws"
	var got []TurnArtifacts
	for i, e := range events {
		_, groups := state.project(e, int64(i))
		got = append(got, groups...)
	}
	want := []TurnArtifacts{
		{2, 10, []Artifact{{"/host/card.pdf", "written", ""}, {"/ws/add.ODT", "written", ""}}},
		{3, 13, []Artifact{{"/ws/doc.md", "delivered", ""}, {"/ws/doc.md ", "delivered", "visible"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("fallback, privacy or boundary failure")
	}
}

func TestArtifactsLocalLinks(t *testing.T) {
	text := "[one](<out/Q3 report.pdf>) ![plot](chart%20v2.png \"title\") [x](%20a.pdf%20) [doc](file:///tmp/file.pdf#L5) [orders](C:/a/b.xls) " +
		"[web](https://example.org/a.pdf) [anchor](#top) [remote](//host/a.pdf) [bad](%zz) [encoded](file%3A%2F%2F%2Ftmp/a.pdf) " +
		"<dsh-note>[hidden](user.pdf)</dsh-note> `[example](x.pdf)`\n~~~md\n[a](a.png)\n~~~"
	want := []string{"/ws/out/Q3 report.pdf", "/ws/chart v2.png", "/ws/ a.pdf ", "/tmp/file.pdf", "C:/a/b.xls"}
	if got := linkedArtifacts(text, "/ws"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	for _, name := range []string{"README.md", "main.dart", ".pdf", "notes.txt", "file.json", "missing"} {
		if isArtifactPath(name) {
			t.Fatalf("bad heuristic %q", name)
		}
	}
	if artifactPath("file:///out/a%20b.png", "/ws", false) != "/out/a b.png" || artifactPath("./a/../b.pdf", "/ws", false) != "/ws/b.pdf" || artifactPath("a%20b.png", "/ws", false) != "/ws/a%20b.png" {
		t.Fatal("URI decoding changed a filename")
	}
}
