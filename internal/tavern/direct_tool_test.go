package tavern

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const directFixture = `{"notes":"{{user}}","beat":"小王决定离开。风起。","prefetch":[{"kind":"worldInfo","bookId":"本","uid":"07"},{"kind":"memory","id":"记"}],"suggestions":[{"text":"a","risk":"!"},{"text":"b","risk":""},{"text":"c","risk":""}],"events":[{"name":"group.speaker","data":"{\"characterId\":\"abc\"}"}]}`

func TestDirectOutputContract(t *testing.T) {
	out, err := parseDirectOutput([]byte(directFixture), "小王")
	if err != nil || out.Notes != "{{user}}" || out.Beat != "风起。" || out.Prefetch[0].UID != "07" || out.Prefetch[1].ID != "记" || out.Suggestions[0].Risk != "!" || out.Events[0].Data != `{"characterId":"abc"}` {
		t.Fatal("lost literal fields or persona filtering")
	}
	encoded, _ := json.Marshal(out)
	again, err := parseDirectOutput(encoded, "小王")
	if err != nil || !reflect.DeepEqual(again, out) {
		t.Fatal("output does not round-trip")
	}
	for _, pair := range [][2]string{
		{`"notes"`, `"Notes"`}, {`"notes"`, `"extra":"","notes"`}, {`"{{user}}"`, `null`},
		{`"beat"`, `"BEAT"`}, {`"prefetch"`, `"missing"`},
		{`"kind":"memory"`, `"kind":"worldInfo"`}, {`"uid":"07"`, `"uid":7`}, {`"bookId":"本"`, `"bookId":""`},
		{`"id":"记"`, `"id":"记","uid":"1"`}, {`"id":"记"`, `"id":""`},
		{`"text":"a"`, `"text":""`}, {`"risk":"!"`, `"risk":null`}, {`,{"text":"b","risk":""}`, ``},
		{`"name":"group.speaker"`, `"name":""`}, {`"data":`, `"DATA":`}, {`"data":`, `"data":{},"extra":`},
	} {
		bad := strings.Replace(directFixture, pair[0], pair[1], 1)
		if result, err := parseDirectOutput([]byte(bad), ""); result != nil || err != errInvalidDirectOutput {
			t.Fatalf("accepted mutation of %s", pair[0])
		}
	}
}

func TestDirectOutputBounds(t *testing.T) {
	base, _ := parseDirectOutput([]byte(directFixture), "")
	check := func(want bool) {
		t.Helper()
		data, _ := json.MarshalIndent(base, "", "  ")
		result, err := parseDirectOutput(data, "小王")
		if want != (err == nil) || !want && (err != errInvalidDirectOutput || result != nil) {
			t.Fatalf("expected valid=%v", want)
		}
	}
	for _, test := range []struct {
		field *string
		max   int
	}{
		{&base.Notes, 64 * 1024}, {&base.Beat, 16 * 1024}, {&base.Prefetch[0].BookID, 1024}, {&base.Prefetch[0].UID, 1024},
		{&base.Prefetch[1].ID, 1024}, {&base.Suggestions[0].Text, 4 * 1024}, {&base.Suggestions[0].Risk, 1024},
		{&base.Events[0].Name, 1024}, {&base.Events[0].Data, 16 * 1024},
	} {
		old := *test.field
		*test.field = strings.Repeat("😀", test.max/4)
		check(true)
		*test.field += "!"
		check(false)
		*test.field = old
	}
	for len(base.Prefetch) < 64 {
		base.Prefetch = append(base.Prefetch, base.Prefetch[0])
	}
	for len(base.Events) < 32 {
		base.Events = append(base.Events, base.Events[0])
	}
	check(true)
	base.Prefetch = append(base.Prefetch, base.Prefetch[0])
	check(false)
	base.Prefetch = nil
	check(false)
	base.Prefetch = []DirectorReference{}
	base.Events = append(base.Events, base.Events[0])
	check(false)
	base.Events = []DirectorEvent{}
	check(true)
	base.Notes = strings.Repeat("\x00", 64*1024)
	check(false)
	base.Notes = "\\u2028\u2028"
	for range 15 {
		base.Events = append(base.Events, DirectorEvent{Name: "x", Data: strings.Repeat("<", 16*1024)})
	}
	base.Events = append(base.Events, DirectorEvent{Name: "last"})
	body, _ := directJSON(base)
	if !strings.Contains(body, "\\\\u2028\u2028") {
		t.Fatal("line separators changed")
	}
	base.Events[15].Data = strings.Repeat("x", 256*1024-len(body))
	check(true)
	base.Events[15].Data += "x"
	check(false)
}

func TestDirectOutputPersona(t *testing.T) {
	for _, tt := range [][3]string{
		{"  Alice: move.\r\n\tAlice：决定。\nAlice waits!  风吹。\n", "Alice", "  \r\n\t\n  风吹。\n"},
		{"A.[x]+?决定向前。旁人提到 A.[x]+?。", "A.[x]+?", "旁人提到 A.[x]+?。"},
		{"甲走。甲乙走。甲？甲", "甲", "甲乙走。甲？甲"},
		{"\ufeff甲点头！？\u2028甲\u2029甲同意", "甲", "\ufeff\u2028\u2029"},
		{" A走！A问。", " A", "A问。"},
		{"去。  决定。", " ", "去。  决定。"},
	} {
		if got := sanitizeDirectorBeat(tt[0], tt[1]); got != tt[2] {
			t.Errorf("unexpected result %q", got)
		}
	}
}
