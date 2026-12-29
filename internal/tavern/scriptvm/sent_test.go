package scriptvm

import (
	"errors"
	"reflect"
	"testing"
)

func TestMessageSent(t *testing.T) {
	in := Input{MessageSent: true, Messages: []Message{{Role: "user", Message: "ahoy"}}, Content: `
 eventOn("MESSAGE_RECEIVED", () => { throw Error() })
 $(async () => {
   await Promise.resolve()
   eventOnce(tavern_events.MESSAGE_SENT, async function(){
     if (arguments.length !== 0) throw Error()
     await eventEmit("MESSAGE_SENT")
     const row = getChatMessages(-1)[0]
     await triggerSlash("/echo " + row.role + " " + row.message)
     updateVariablesWith(async v => { await Promise.resolve(); v.sent = row.message; return v })
   })
 })`}
	got, err := Run(t.Context(), in)
	if err != nil || !reflect.DeepEqual(got.Echo, []string{"user ahoy"}) || got.Variables["sent"] != "ahoy" {
		t.Fatal("wrong native event or unawaited listener", err)
	}
	for _, invalid := range []Input{{MessageSent: true, Button: "Save"}, {MessageSent: true, MessageReceived: true}} {
		if _, err := Run(t.Context(), invalid); !errors.Is(err, errFailed) {
			t.Fatal("more than one invocation per review", err)
		}
	}
}

func TestMessageSentRollback(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{`eventOnButton("MESSAGE_SENT", () => {})`, errNoSentListener},
		{`eventOn("MESSAGE_SENT", () => {}).stop()`, errNoSentListener},
		{`eventOn("MESSAGE_SENT", async () => { await Promise.resolve(); throw Error() })`, errFailed},
	} {
		in := Input{MessageSent: true, Content: `await replaceVariables({sent:1}); toastr.info("discard"); await triggerSlash("/setinput draft");` + tc.code}
		got, err := Run(t.Context(), in)
		if !errors.Is(err, tc.want) || !reflect.DeepEqual(got, Result{}) {
			t.Fatal("partial result from a missing or failed listener", err)
		}
	}
}
