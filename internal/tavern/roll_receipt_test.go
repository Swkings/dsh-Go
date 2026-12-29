package tavern

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func startRoll(t *testing.T, l *Library, card, id string) *modelTurn {
	t.Helper()
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func rollSession(t *testing.T) (*modelTurn, string) {
	t.Helper()
	l, card, id := directorLibrary(t, `{"spec":"chara_card_v3","data":{"name":"Guide"}}`, "")
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	doc[0].RollEnabled = true
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	return startRoll(t, l, card, id), path
}

func TestRollReceiptOneIntentAcrossReopen(t *testing.T) {
	run, path := rollSession(t)
	k := rollKey{"local-turn", "private-call-id", 1, 17}
	raw := []byte(`{ "dice" : "2d6+1", "target": 3 }`)
	draws := 0
	next := func(int) int {
		b, err := readRolls(path)
		if err != nil || len(b.Records) != 1 || b.Records[0].Receipt.Status != "prepared" {
			t.Error("intent not persisted before draw")
		}
		draws++
		return 0
	}
	var wg sync.WaitGroup
	var out [2]rollReceipt
	for i := range out {
		wg.Go(func() {
			r, err := run.recordRoll(t.Context(), k, raw, next, save)
			if err != nil {
				t.Error(err)
			}
			out[i] = r
		})
	}
	wg.Wait()
	r := out[0]
	if draws != 2 || !reflect.DeepEqual(r, out[1]) || r.ExecutionID == "" || r.Status != "committed" || !*r.Committed || r.Result.Total != 3 || !*r.Result.Pass {
		t.Fatal("same call was not coalesced")
	}
	file, err := os.ReadFile(path + ".rolls")
	if err != nil || bytes.Contains(file, raw) || bytes.Contains(file, []byte(k.CallID)) {
		t.Fatal("unexpected stored arguments or call identity")
	}
	run.end()
	run.lib.Close()
	l := &Library{dir: run.lib.dir}
	t.Cleanup(l.Close)
	fresh := startRoll(t, l, run.host, run.id)
	defer fresh.end()
	if got, err := fresh.toolRoll(t.Context(), k, raw); err != nil || !reflect.DeepEqual(got, r) {
		t.Fatal("reopen rerolled an unbound intent", err)
	}
	for _, changed := range []rollKey{{k.TurnID, k.CallID, 1, 18}, {k.TurnID, "other", 1, 17}} {
		if _, err := fresh.toolRoll(t.Context(), changed, raw); err != errRollConflict {
			t.Fatal(err)
		}
	}
	if _, err := fresh.toolRoll(t.Context(), k, []byte(`{"dice":"d8"}`)); err != errRollConflict {
		t.Fatal(err)
	}
	k.Request++
	if got, err := fresh.toolRoll(t.Context(), k, raw); err != nil || got.ExecutionID == r.ExecutionID {
		t.Fatal("call ID conflated across requests", err)
	}
}

func TestRollReceiptFailureBoundaries(t *testing.T) {
	for _, mode := range []string{"intent-write", "cancel-before", "cancel-during", "draw", "result-write"} {
		t.Run(mode, func(t *testing.T) {
			run, path := rollSession(t)
			key := rollKey{"turn", "call", 1, 0}
			raw := []byte(`{"dice":"3d6"}`)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var draws, writes int
			next := func(int) int {
				draws++
				if mode == "cancel-during" {
					cancel()
				}
				if mode == "draw" && draws == 2 {
					return -1
				}
				return 2
			}
			write := func(path string, data []byte) error {
				writes++
				if mode == "intent-write" || mode == "result-write" && writes == 2 {
					return errors.New("private-path")
				}
				if mode == "cancel-before" {
					cancel()
				}
				return save(path, data)
			}
			r, err := run.recordRoll(ctx, key, raw, next, write)
			run.end()
			run.lib.Close()
			l := &Library{dir: run.lib.dir}
			t.Cleanup(l.Close)
			fresh := startRoll(t, l, run.host, run.id)
			defer fresh.end()
			if mode == "intent-write" {
				if err != errShelfStorage || draws != 0 || r.ExecutionID != "" {
					t.Fatal("draw without intent", err)
				}
				if _, err := os.Stat(path + ".rolls"); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("unexpected receipt", err)
				}
				if _, err := fresh.toolRoll(t.Context(), key, raw); err != nil {
					t.Fatal(err)
				}
				return
			}
			if mode == "result-write" && err != errShelfStorage || mode == "draw" && err != errRollUnresolved || strings.HasPrefix(mode, "cancel") && err != context.Canceled {
				t.Fatal(err)
			}
			replay, replayErr := fresh.recordRoll(t.Context(), key, raw, func(int) int { t.Fatal("retried a possibly drawn intent"); return 0 }, save)
			if replay.ExecutionID == "" || !reflect.DeepEqual(r, replay) {
				t.Fatal("receipt changed on recovery")
			}
			switch mode {
			case "cancel-before":
				if replayErr != context.Canceled || draws != 0 || r.Status != "cancelled_before_execution" || *r.Committed {
					t.Fatal("cancel before draw")
				}
			case "cancel-during":
				if replayErr != nil || draws != 3 || r.Result.Total != 9 || !*r.Committed {
					t.Fatal("adopted roll lost on cancellation")
				}
			default:
				if replayErr != errRollUnresolved || draws != map[string]int{"draw": 2, "result-write": 3}[mode] || r.Status != "unresolved" || r.Committed != nil || r.Result != nil {
					t.Fatal("exposed a partial or unconfirmed result")
				}
			}
		})
	}
}

func TestRollReceiptPrivateReplyBinding(t *testing.T) {
	run, path := rollSession(t)
	l, card, id := run.lib, run.host, run.id
	key := rollKey{"local-turn", "raw-call", 1, 3}
	raw := []byte(`{"dice":"d20","label":"private check"}`)
	first, err := run.toolRoll(t.Context(), key, raw)
	if err != nil {
		t.Fatal(err)
	}
	source := run.t.append(run.parent, messageRow("Guide", "visible", false))
	run.bindRolls(source, key.TurnID)
	check := func(child, n int) {
		t.Helper()
		doc, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := doc.nodeRolls(path, child)
		if err != nil || len(rows) != n || n > 0 && rows[0].ExecutionID != first.ExecutionID {
			t.Fatal("unexpected branch receipts", len(rows), err)
		}
	}
	check(source, 0)
	if err := run.commit(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	run.end()
	check(source, 1)

	run = startRoll(t, l, card, id)
	key.TurnID = "continuation"
	rejected, err := run.toolRoll(t.Context(), key, []byte(`{"dice":"d2","label":"password="}`))
	if err != nil || rejected.Status != "rejected" || *rejected.Committed || rejected.Result != nil {
		t.Fatal("unsafe label", err)
	}
	run.t.forgetSource(source)
	run.t[source].Row["mes"] = encoded("continued")
	run.bindRolls(source, key.TurnID)
	if err := run.commit(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	run.end()
	check(source, 2)
	run.t[0].RollEnabled = false
	if rows, err := run.t.nodeRolls(path, source); err != nil || len(rows) != 0 {
		t.Fatal("read after authorization withdrawn")
	}
	run.t[0].RollEnabled = true
	run.t[source].ProtectedState = true
	if rows, err := run.t.nodeRolls(path, source); err != nil || len(rows) != 0 {
		t.Fatal("read protected data")
	}
	run.t[source].ProtectedState = false
	input, _, err := l.directorSource(path, run.t, source)
	if err != nil {
		t.Fatal(err)
	}
	portable, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	original, err := l.Original(card, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{portable, original, encoded(input), encoded(run.t.chat(id))} {
		for _, key := range []string{"RollEnabled", "RollTurns", first.ExecutionID, "private check", "local-turn", "raw-call"} {
			if bytes.Contains(data, []byte(key)) {
				t.Fatal("private receipt reached projection")
			}
		}
	}
	if _, err = l.Change(card, id, source, "branch", "alternative"); err != nil {
		t.Fatal(err)
	}
	check(source, 0)
	if _, err = l.Change(card, id, source, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(source, 2)
	if _, err = l.Change(card, id, source, "edit", "edited"); err != nil {
		t.Fatal(err)
	}
	check(source, 0)
	stored, err := os.ReadFile(path + ".rolls")
	if err != nil || bytes.Contains(stored, []byte("password=")) || wanted("characters/"+card+"/"+id+".rolls") {
		t.Fatal("unsafe private record")
	}
	if err = l.DeleteChat(card, id); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path + ".rolls"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rolls survived chat deletion", err)
	}
}

func TestRollReceiptIsolation(t *testing.T) {
	run, path := rollSession(t)
	key := rollKey{"turn", "call", 1, 0}
	raw := []byte(`{"dice":"d8"}`)
	run.t[0].RollEnabled = false
	if _, err := run.toolRoll(t.Context(), key, raw); err != errRollUnavailable {
		t.Fatal(err)
	}
	run.t[0].RollEnabled = true
	run.t[0].ProtectedState = true
	if _, err := run.toolRoll(t.Context(), key, raw); err != errRollUnavailable {
		t.Fatal(err)
	}
	run.t[0].ProtectedState = false
	if _, err := run.toolRoll(t.Context(), key, raw); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path + ".rolls")
	if err != nil {
		t.Fatal(err)
	}
	run.end()
	if _, err := run.toolRoll(t.Context(), key, raw); err != errRollUnavailable {
		t.Fatal(err)
	}
	l, card := run.lib, run.host
	other, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	otherPath, _ := l.path(card, other.ID)
	if err := save(otherPath+".rolls", file); err != nil {
		t.Fatal(err)
	}
	run = startRoll(t, l, card, other.ID)
	run.t[0].RollEnabled = true
	if _, err := run.toolRoll(t.Context(), key, raw); err != errShelfStorage {
		t.Fatal("swapped ledger", err)
	}
	if err := save(otherPath+".rolls", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := run.toolRoll(t.Context(), key, raw); err != errShelfStorage {
		t.Fatal("corrupt ledger", err)
	}
	run.end()
	if err = l.DeleteCharacter(card); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path + ".rolls"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rolls survived card deletion", err)
	}
}
