package scriptvm

import (
	"reflect"
	"slices"
	"testing"
)

func TestButtonAsyncPeers(t *testing.T) {
	out, err := Run(t.Context(), Input{ID: "s", Button: "Next", Content: `
        let release
        const gate = new Promise(resolve => { release = resolve })
        eventOnButton("Next", async () => {
            await gate
            await triggerSlash("/echo done")
        })
        eventOn(getButtonEvent("Next"), () => {
            triggerSlash("/echo release")
            release()
        })
    `})
	if err != nil || !slices.Equal(out.Echo, []string{"release", "done"}) {
		t.Fatal("a listener could not wait for another listener on the same button", out, err)
	}
}

func TestPanelButtonAsyncOnce(t *testing.T) {
	in := Input{ID: "s", Content: `
        eventOnce(getButtonEvent("Next"), async () => {
            await triggerSlash("/echo start")
            await triggerSlash("/echo finish")
        })
        eventOnButton("Next", () => triggerSlash("/echo repeat"))
    `}
	p, _, err := StartPanel(t.Context(), in, []string{"Next"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, want := range [][]string{{"start", "repeat", "finish"}, {"repeat"}} {
		out, err := p.Press(t.Context(), "Next")
		if err != nil || !slices.Equal(out.Echo, want) {
			t.Fatal("button listener order or lifetime", out, err)
		}
	}
}

func TestPanelButtonAsyncRollback(t *testing.T) {
	in := Input{ID: "s", Content: `
        eventOnButton("Next", async () => {
            await replaceVariables({discard: true})
            await triggerSlash("/setinput discard")
        })
        eventOnce(getButtonEvent("Next"), async () => {
            await Promise.resolve()
            throw Error("private")
        })
    `}
	p, _, err := StartPanel(t.Context(), in, []string{"Next"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if out, err := p.Press(t.Context(), "Next"); err != errFailed || !reflect.DeepEqual(out, Result{}) {
		t.Fatal("a sibling write escaped a failed button", out, err)
	}
	if _, err := p.Press(t.Context(), "Next"); err != errFailed {
		t.Fatal("reused a failed interpreter", err)
	}
}
