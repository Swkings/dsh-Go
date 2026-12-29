package scriptvm

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestListenerFreshSnapshotOnceAndClosures(t *testing.T) {
	in := Input{
		Content: `let n = 0;
 $(async () => {
   await triggerSlash("/echo started")
   eventOnce("MESSAGE_RECEIVED", () => triggerSlash("/echo once"))
   eventOn("message_received", function() {
     if (arguments.length) throw Error()
     return triggerSlash("/echo " + ++n + " " + getLastMessageId() + " " + getChatMessages(-1)[0].message + " " + getVariables().test)
   })
   eventOnce("message_sent", async () => {
     if (getContext().chat.at(-1).mes !== "__proto__") throw Error()
     await insertOrAssignVariables({test: ++n})
     eventClearEvent("message_received")
   })
 })`,
		MessageReceived: true, Messages: []Message{{Message: "first"}}, Variables: map[string]any{"test": "before"},
	}
	l, first, err := StartListener(t.Context(), in)
	if err != nil || !slices.Equal(first.Echo, []string{"started", "once", "1 0 first before"}) || len(first.Listening) != 2 {
		t.Fatal("initial delivery", err)
	}
	defer l.Close()
	in.Messages = append(in.Messages, Message{Message: "second"})
	in.Variables["test"] = "updated"
	second, err := l.Dispatch(t.Context(), in)
	if err != nil || !slices.Equal(second.Echo, []string{"2 1 second updated"}) || second.Variables != nil {
		t.Fatal("stale context or duplicate initialization", err)
	}
	in.MessageReceived, in.MessageSent = false, true
	in.Messages = append(in.Messages, Message{Message: "__proto__"})
	last, err := l.Dispatch(t.Context(), in)
	if err != nil || len(last.Listening) != 0 || len(last.Echo) != 0 || last.Variables["test"] != float64(3) {
		t.Fatal("event order or listener removal", err)
	}
	if _, err = l.Dispatch(t.Context(), in); !errors.Is(err, errNoSentListener) {
		t.Fatal("once listener reinstated", err)
	}
}

func TestListenerFailureDiscardsState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Input)
		want   error
	}{
		{"throw", func(*Input) {}, errFailed},
		{"button", func(in *Input) { in.Button = "not allowed" }, errFailed},
		{"missing", func(in *Input) { in.MessageSent = false }, errFailed},
		{"both", func(in *Input) { in.MessageReceived = true }, errFailed},
		{"size", func(in *Input) { in.Messages = []Message{{Message: strings.Repeat("x", maxInput)}} }, errLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{MessageSent: true, Content: `let n = 0; eventOn("MESSAGE_SENT", async () => {
				if (++n > 1) { await replaceVariables({n}); throw Error("do not return this") }
			})`}
			l, _, err := StartListener(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			bad := in
			tc.mutate(&bad)
			if actual, err := l.Dispatch(t.Context(), bad); err != tc.want || actual.Variables != nil {
				t.Fatal("failure", err)
			}
			if _, err := l.Dispatch(t.Context(), in); err != errFailed {
				t.Fatal("failed listener restarted", err)
			}
		})
	}
}
