package scriptvm

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestPanelClosures(t *testing.T) {
	in := Input{ID: "s", Content: `
 let count = 0
 await triggerSlash("/setinput startup")
 toastr.info("one")
 $(async () => {
   await Promise.resolve()
   eventOnce(getButtonEvent("准备"), function() {
     if (arguments.length !== 0) throw Error()
     count += 3
     eventOnButton("下一步", async () => {
       await Promise.resolve()
       await triggerSlash("/echo " + (++count))
       updateVariablesWith(async v => { await Promise.resolve(); v.count = count; return v })
     })
   })
   eventOnButton("hidden", () => { throw Error() })
   eventOn("MESSAGE_SENT", () => { throw Error() })
 })`}
	p, first, err := StartPanel(t.Context(), in, []string{"准备", "下一步"})
	if err != nil || first.Input == nil || *first.Input != "startup" || len(first.Echo) != 1 || !slices.Equal(first.Listening, []string{"准备"}) {
		t.Fatal("initial script or ready listener", err)
	}
	defer p.Close()
	next, err := p.Press(t.Context(), "准备")
	if err != nil || next.Input != nil || len(next.Echo) != 0 || !slices.Equal(next.Listening, []string{"下一步"}) {
		t.Fatal("did not retire once or leaked previous output", err)
	}
	for i, want := range []string{"4", "5", "6"} {
		got, err := p.Press(t.Context(), "下一步")
		if err != nil || !slices.Equal(got.Echo, []string{want}) || got.Input != nil || got.Variables["count"] != float64(i+4) {
			t.Fatal("closure reset or stale output", err)
		}
	}
	p.Close()
	if _, err := p.Press(t.Context(), "下一步"); !errors.Is(err, errFailed) {
		t.Fatal("closed panel accepted a button", err)
	}
}

func TestPanelFailureCloses(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		want       error
	}{
		{"rejected", `throw Error("private")`, errFailed},
		{"button", `await eventEmit(getButtonEvent("other"))`, errFailed},
		{"timeout", `for (;;) {}`, errTimeout},
		{"cancel", `await Promise.resolve()`, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{Content: `eventOnButton("A", async () => {
				await triggerSlash("/echo discard")
				await replaceVariables({discard: true})
				` + tc.code + `
			})`}
			p, _, err := StartPanel(t.Context(), in, []string{"A"})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "cancel" {
				cancel()
			}
			got, err := p.Press(ctx, "A")
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(got, Result{}) {
				t.Fatal("failure exposed output", err)
			}
			if _, err := p.Press(t.Context(), "A"); !errors.Is(err, errFailed) {
				t.Fatal("reused a partial interpreter", err)
			}
		})
	}
}

func TestPanelUndeclaredButton(t *testing.T) {
	p, _, err := StartPanel(t.Context(), Input{Content: `eventOnButton("other", () => triggerSlash("/echo unauthorized"))`}, []string{"Save"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if got, err := p.Press(t.Context(), "other"); !errors.Is(err, errFailed) || !reflect.DeepEqual(got, Result{}) {
		t.Fatal("undeclared control executed", err)
	}
}
