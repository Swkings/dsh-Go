package scriptvm

import (
	"errors"
	"reflect"
	"testing"
)

func TestMessageReceived(t *testing.T) {
	in := Input{MessageReceived: true, Messages: []Message{{Role: "assistant", Message: "arrived"}}, Content: `
 $(async function(){
   await Promise.resolve()
   eventOnce(tavern_events.MESSAGE_RECEIVED, async function(){
     if(arguments.length !== 0) throw Error()
     const row = getChatMessages(-1)[0]
     await eventEmit("MESSAGE_RECEIVED")
     await triggerSlash("/echo " + row.role + " " + row.message)
     updateVariablesWith(async v => { await Promise.resolve(); v.last = row.message; return v })
   })
 })`}
	got, err := Run(t.Context(), in)
	if err != nil || !reflect.DeepEqual(got.Echo, []string{"assistant arrived"}) || got.Variables["last"] != "arrived" {
		t.Fatal("ready, async listener or selected message", err)
	}
	in.Button = "MESSAGE_RECEIVED"
	if _, err = Run(t.Context(), in); !errors.Is(err, errFailed) {
		t.Fatal("button and native event must be separate", err)
	}
}

func TestMessageReceivedRollback(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{`eventOnButton("MESSAGE_RECEIVED", () => {})`, errNoListener},
		{`eventOn("MESSAGE_RECEIVED", () => {}).stop()`, errNoListener},
		{`eventOn("MESSAGE_RECEIVED", async () => {await Promise.resolve(); throw Error()})`, errFailed},
	} {
		input := Input{MessageReceived: true, Content: `await replaceVariables({unsaved:1}); await triggerSlash("/echo scratch");` + tc.code}
		got, err := Run(t.Context(), input)
		if !errors.Is(err, tc.want) || !reflect.DeepEqual(got, Result{}) {
			t.Fatal("missing or failed listener returned partial results", err)
		}
	}
}
