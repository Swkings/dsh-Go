package tavern

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const deliveryHost = `{"name":"Guide","first_mes":"Welcome","extensions":{"dshgo":{"v":1,"state":{
	"schema":{"type":"object","properties":{"n":{"type":"integer","default":0},
		"hidden":{"type":"string","default":"private-value","x-dsh-hidden":true}}}}}}}`

func TestPackStateDeliverySource(t *testing.T) {
	l, card, chat := directorLibrary(t, deliveryHost, "")
	scope := PackTarget{Kind: "character", CardID: card}
	const literal = "pending {{incglobalvar::forbidden}}"
	one := turnStoryPack(t, l, "delivery", "1", `{"v":1,"state":{"rules":[
		{"id":"next","once":true,"when":true,"do":[{"type":"prompt","text":"`+literal+`"}]}]}}`)
	turnStoryPack(t, l, "delivery", "2", `{"v":1}`)
	binding := addBound(t, l, scope, one)
	off, on := false, true
	offers := make(chan int, 1)
	model := directorMain(t, func(w http.ResponseWriter, rows []Message) {
		body := string(encoded(rows))
		if strings.Contains(body, binding) || strings.Contains(body, "private-value") ||
			strings.Contains(body, "executionSource") || strings.Contains(body, "go-state-v1-") {
			t.Error("private source or hidden value reached the model")
		}
		offers <- strings.Count(body, literal)
		io.WriteString(w, `{"choices":[{"message":{"content":"answer"},"finish_reason":"stop"}]}`)
	})
	send := func(count int, pending ...int) {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, chat, "next", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		if got := <-offers; got != count {
			t.Fatal("offered literal prompts", got, "want", count)
		}
		saved, _ := storyBranch(t, l, card, chat)
		runtime, _ := storyJSON(saved["dshgoStateRuntime"]).(storyObject)
		queue, _ := runtime["pendingPrompts"].([]any)
		if len(queue) != len(pending) {
			t.Fatal("pending prompts", len(queue), "want", len(pending))
		}
		for i, epoch := range pending {
			source := packExecutionSource{one.Ref.InstalledPackID, binding, epoch}
			prompt, _ := queue[i].(storyObject)
			if !stateEqual(prompt["executionSource"], source.identity()) {
				t.Fatal("prompt was relabeled by the current binding")
			}
		}
	}
	send(0, 1)
	// The source survives the upgrade, even though only the host still
	// declares state. Switching back cannot grant another once action.
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "2"})
	send(1)
	send(0)
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "1"})
	send(0)
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	send(0, 2)
	editBound(t, l, scope, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: &off})
	send(0, 2)
	editBound(t, l, scope, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: &on})
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	// Both prompts have identical text. Only the new epoch can be sent
	// and consumed. The older record is still part of the branch.
	send(0, 2, 3)
	send(1, 2)
	send(0, 2)
	if vars, err := l.globalVars(); err != nil || len(vars) != 0 {
		t.Fatal("expanded a literal prompt", err)
	}
}

func TestPackStateDeliveryWorldCommit(t *testing.T) {
	l, card, chat := directorLibrary(t, deliveryHost, "")
	install := func(version string) PackVersion {
		t.Helper()
		manifest := fmt.Sprintf(`{"formatVersion":1,"packId":"voyage","packVersion":%q,
			"dshgo":{"v":1,"state":{"rules":[{"id":"visit","when":true,"once":true,"do":[
				{"type":"state","ops":[{"op":"add","path":"/n","value":1,"why":"arrive"}]}]}]}},
			"resources":[{"kind":"lorebook","localId":"world","path":"world.json",
				"entries":[{"localId":"port","pointer":"/entries/0"}]}]}`, version)
		book := `{"entries":{"0":{"uid":0,"constant":true,"content":"HARBOR","sticky":5}}}`
		r, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}, packCodecFile{"world.json", book}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Version
	}
	first, second := install("1"), install("2")
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, first)
	path, err := l.path(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	read := func() tree {
		t.Helper()
		doc, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	model := directorMain(t, func(w http.ResponseWriter, rows []Message) {
		body := string(encoded(rows))
		if !strings.Contains(body, "HARBOR") || strings.Contains(body, binding) || strings.Contains(body, packRuntimeKey) {
			t.Error("missing book or exposed private runtime")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"reply"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	})
	before := encoded(read())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err = l.Generate(ctx, card, chat, "go", model, Channel{}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) || !bytes.Equal(encoded(read()), before) {
		t.Fatal("cancelled reply changed the branch", err)
	}
	_, err = l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {
		editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: second.Ref.PackVersion})
	})
	if !errors.Is(err, errPackRevision) || !bytes.Equal(encoded(read()), before) {
		t.Fatal("superseded reply changed the branch", err)
	}

	check := func(matches int) int {
		t.Helper()
		doc := read()
		leaf := doc.leaf()
		// Check the physical child, not an inherited copy from its parent.
		saved := doc[leaf].macroState()
		root, _ := storyJSON(saved[packRuntimeKey]).(storyObject)
		bindings, _ := root["bindings"].(storyObject)
		row, _ := bindings[binding].(storyObject)
		entry, code := readPackWorld(bindings, packWorldSource{bindingID: binding, installedPackID: second.Ref.InstalledPackID,
			onceEpoch: 1, resourceLocalID: "world", entryLocalID: "port"})
		sticky, _ := entry["sticky"].(storyObject)
		vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
		values, _ := vars["dshgo"].(storyObject)
		if code != "" || !stateEqual(entry["matches"], matches) || sticky["triggeredVersion"] != "2" ||
			!stateEqual(row["rules"], []any{"visit"}) || saved[packConfigKey] == nil || !stateEqual(values["n"], 1) {
			t.Fatal("world and rule records diverged", matches, code)
		}
		return leaf
	}
	send := func() {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	original := check(1)
	send()
	check(2)
	if _, err := l.Regenerate(t.Context(), card, chat, original, model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	check(1)
	if _, err := l.Change(card, chat, original, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(2)
}
