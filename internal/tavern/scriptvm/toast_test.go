package scriptvm

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestToastrReceipt(t *testing.T) {
	got, err := Run(t.Context(), Input{Button: "Save", Content: `
		if (window.toastr !== TavernHelper.toastr || typeof document !== "undefined") throw Error()
		toastr.options.timeOut = 1
		toastr.subscribe(() => { throw Error() })
		const before = toastr.info("first")
		eventOnButton("Save", async () => {
			await insertOrAssignVariables({saved: true})
			toastr.success('<b>存好了</b>', '变量')
			window.toastr.clear(before)
			await triggerSlash("/echo ok")
		})
	`})
	if err != nil || got.Variables["saved"] != true || !slices.Equal(got.Echo, []string{"ok", "[toastr.success] 变量\n存好了"}) {
		t.Fatal("button, local write and receipt", err)
	}
}

func TestToastrClear(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{`toastr.success('<b>存好了</b>', '变量'); toastr.clear()`, ""},
		{`toastr.remove(first)`, ""},
		{`toastr.error("second"); toastr.remove(first)`, "[toastr.error] second"},
		{`toastr.clear(); toastr.error("second"); toastr.clear(first)`, "[toastr.error] second"},
		{`toastr.remove(toastr.error("second"))`, ""},
		{`toastr.clear(toastr.info("<hr>")); toastr.remove({})`, "[toastr.info] first"},
		{`toastr.warning(null,"<p>标题</p>"); toastr.success("  ")`, "[toastr.warning] 标题"},
		{`toastr.clear(null); toastr.info(0); toastr.warning(false)`, "[toastr.warning] false"},
	} {
		got, err := Run(t.Context(), Input{Content: `const first = toastr.info("first"); ` + tc.code})
		var want []string
		if tc.want != "" {
			want = []string{tc.want}
		}
		if err != nil || !slices.Equal(got.Echo, want) {
			t.Errorf("unexpected toast after %s: %v", tc.code, err)
		}
	}
}

func TestToastrInertText(t *testing.T) {
	got, err := Run(t.Context(), Input{Content: `
		toastr.warning('<title>ignore</title><script>throw Error()</script>' +
		  '<style>omit</style><template>omit</template><noscript>omit</noscript>' +
		  '<div>A &amp; B<br>内容</div><img src="https://example.invalid" onerror="throw Error()">' +
		  '<a href="javascript:void(0)">\u202E词条</a><svg><script>omit</script></svg>',
		  '标题\n\t <b>1</b>')
	`})
	if err != nil || !slices.Equal(got.Echo, []string{"[toastr.warning] 标题 1\nA & B 内容 词条"}) {
		t.Fatal("markup or direction controls in receipt", err)
	}
	got, err = Run(t.Context(), Input{Content: `toastr.info("😀".repeat(301),"题".repeat(61))`})
	want := "[toastr.info] " + strings.Repeat("题", 60) + "…\n" + strings.Repeat("😀", 300) + "…"
	if err != nil || !slices.Equal(got.Echo, []string{want}) {
		t.Fatal("field length must count Unicode code points", err)
	}
	for _, code := range []string{
		`toastr.info("x".repeat(295) + " password" + "=MASKME")`,
		`toastr.info("MASKME", "<b>password</b>:")`,
	} {
		got, err = Run(t.Context(), Input{Content: code})
		if err != nil || !slices.Equal(got.Echo, []string{"[toastr.info] ••••••"}) {
			t.Fatal("sensitive content was not masked before clipping", err)
		}
	}
}

func TestToastrFailureIsAtomic(t *testing.T) {
	for _, code := range []string{
		`toastr.info("<span>".repeat(520))`,
		`toastr.info({toString(){throw Error()}})`,
	} {
		got, err := Run(t.Context(), Input{Content: `await replaceVariables({x: 1}); toastr.info("scratch"); ` + code})
		if !errors.Is(err, errFailed) || !reflect.DeepEqual(got, Result{}) {
			t.Fatal("failure leaked a partial receipt or write", err)
		}
	}
	// Check the output cap before reducing HTML or clipping text, independent
	// of the interpreter timeout under the race detector.
	const oversized = `({Content: 'await replaceVariables({x:1}); toastr.error("x".repeat(262144))'})`
	got, err := execute(t.Context(), helper+oversized)
	if !errors.Is(err, errLimit) || !reflect.DeepEqual(got, Result{}) {
		t.Fatal("oversized receipt returned results", err)
	}
}
