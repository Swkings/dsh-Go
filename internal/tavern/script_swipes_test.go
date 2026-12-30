package tavern

import (
	"slices"
	"testing"
)

// A guest only sees the active text, even when the selected source swipe
// has a nonzero index. A fresh context must not restore the original set.
func TestScriptVisibleSwipe(t *testing.T) {
	const history = `{}
{"mes":"hello","name":"Guest","is_user":true}
{"mes":"hidden","is_system":true}
{"name":"Bird","mes":"port","swipes":["port","alternate"],"swipe_id":0,"extra":{"note":"private"}}`
	l, card, id := directorLibrary(t, `{"name":"Bird"}`, history)
	key := addScript(t, l, card, id, `
		const options = {role:"assistant", hide_state:"unhidden", include_swipes:true}
		const replies = TavernHelper.getChatMessages("-2-{{lastMessageId}}", options)
		const m = replies[0], chat = SillyTavern.getContext().chat, last = chat[1]
		if (replies.length !== 1 || m.message_id !== 1 || chat.length !== 2 ||
		    m.swipe_id !== 0 || last.swipe_id !== 0 || m.message !== last.mes ||
		    JSON.stringify(m.swipes) !== JSON.stringify([m.message]) ||
		    JSON.stringify(last.swipes) !== JSON.stringify([m.message])) throw Error()
		for (const a of [m.swipes_data, m.swipes_info, last.variables]) {
			if (JSON.stringify(a) !== "[{}]") throw Error()
			a[0].changed = true
		}
		if (JSON.stringify(last.extra) !== "{}" || "swipes" in getChatMessages(-1)[0] ||
		    getChatMessages("0-1", {include_swipes:true, hide_state:"hidden"}).length) throw Error()
		m.swipes[0] = "mutated"
		last.swipes.push("extra")
		const fresh = getChatMessages(-1, options)[0], current = getContext().chat[1]
		if (fresh.swipes_data[0].changed || current.variables[0].changed) throw Error()
		await triggerSlash("/echo " + fresh.swipes[0] + " " + current.swipes.join(","))
	`)
	for i, want := range []string{"port", "alternate"} {
		if i == 1 {
			if _, err := l.Change(card, id, 4, "select", ""); err != nil {
				t.Fatal(err)
			}
			key.digest = listenerDigests(t, l, card, id)[0]
		}
		got, err := l.RunScript(t.Context(), card, id, key.digest, "")
		if err != nil || got.Changed || !slices.Equal(got.Echoes, []string{want + " " + want}) {
			t.Fatal("wrong visible swipe or mutable snapshot", i, err)
		}
	}
}
