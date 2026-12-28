package tavern

import "testing"

func TestPackStoryProtectedEdits(t *testing.T) {
	l, host, chat := directorLibrary(t, counterCard, "")
	initial := stateRead(t, l, host, chat)
	if !initial.Writable {
		t.Fatal("initial state not writable")
	}
	v := turnStoryPack(t, l, "protected", "1", `{"director":{"secretSlots":{}}}`)
	scope := PackTarget{Kind: "global"}
	id := addBound(t, l, scope, v)
	state := stateRead(t, l, host, chat)
	if state.Writable || state.Values != nil || state.Schema != nil || state.CanAutomate {
		t.Error("exposed protected state through manual editor")
	}
	if _, err := l.SetStateValue(host, chat, initial.Revision, "/count", "4"); err != errStateProtected {
		t.Error("accepted edit after protection became active", err)
	}
	if _, err := l.SetStateEnabled(host, chat, initial.Revision, false); err != errStateProtected {
		t.Error("accepted settings change after protection became active", err)
	}
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: id})
	after := stateRead(t, l, host, chat)
	if !after.Writable || after.ValueJSON != initial.ValueJSON {
		t.Error("removing protection did not restore unchanged state")
	}
}
