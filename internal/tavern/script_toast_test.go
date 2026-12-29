package tavern

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

const replyToast = `
eventOn(tavern_events.MESSAGE_RECEIVED, async () => {
  const message = getChatMessages(-1)[0].message
  await updateVariablesWith(v => { v.landed = message })
  toastr.success("<b>已更新</b>", message)
})`

func TestScriptToastrReply(t *testing.T) {
	l, k := replyFixture(t, replyToast)
	got, err := l.RunReplyScript(t.Context(), k.card, k.chat, k.digest, k.reply)
	if err != nil || !got.Changed || !slices.Equal(got.Echoes, []string{"[toastr.success] landed\n已更新"}) ||
		savedLocal(t, l, k.card, k.chat).get("landed") != "landed" {
		t.Fatal("approved event must publish its write and toast together", err)
	}
	p, err := l.path(k.card, k.chat)
	if err != nil {
		t.Fatal(err)
	}
	private, err := os.ReadFile(p + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	exported, err := l.Export(k.card, k.chat)
	if err != nil || bytes.Contains(private, []byte("已更新")) || bytes.Contains(exported, []byte("已更新")) {
		t.Fatal("toast persisted", err)
	}
	if got, err = l.RunReplyScript(t.Context(), k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) || len(got.Echoes) > 0 {
		t.Fatal("repeated confirmation", err)
	}
}

func TestScriptToastrReject(t *testing.T) {
	const setup = `await insertOrAssignVariables({landed:"draft"}); toastr.info("scratch");`
	for _, tc := range []struct{ code, want string }{
		{setup, "tavern/script-no-listener"},
		{setup + `eventOn("MESSAGE_RECEIVED",async()=>{await Promise.resolve(); toastr.error("draft"); throw Error()})`, "tavern/script-failed"},
	} {
		l, k := replyFixture(t, tc.code)
		got, err := l.RunReplyScript(t.Context(), k.card, k.chat, k.digest, k.reply)
		if err == nil || err.Error() != tc.want || got.Changed || len(got.Echoes) > 0 || savedLocal(t, l, k.card, k.chat).get("landed") != "" {
			t.Fatal("unhandled or failed event published toast or local variable", err)
		}
	}
}

func TestScriptToastrStale(t *testing.T) {
	l, k := replyFixture(t, replyToast)
	in, err := l.scriptInput(t.Context(), k)
	if err != nil {
		t.Fatal(err)
	}
	out, err := scriptvm.Run(t.Context(), in)
	if err != nil || len(out.Echo) != 1 || out.Variables["landed"] != "landed" {
		t.Fatal("missing tentative result", err)
	}
	if _, err = l.Open(k.card, k.chat); err != nil {
		t.Fatal(err)
	}
	got, err := l.publishScript(t.Context(), k, in.Variables, out)
	if !errors.Is(err, errScriptStale) || got.Changed || len(got.Echoes) > 0 || savedLocal(t, l, k.card, k.chat).get("landed") != "" {
		t.Fatal("stale toast or write escaped", err)
	}
}
