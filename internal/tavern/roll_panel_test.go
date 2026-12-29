package tavern

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

func readRollPanel(t *testing.T, l *Library, card, id string) RollPanel {
	t.Helper()
	p, err := l.Rolls(card, id)
	if err != nil || p.Revision == "" || p.Receipts == nil {
		t.Fatal("unavailable panel", err)
	}
	return p
}

func TestRollPanelConsent(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	read := func() RollPanel { return readRollPanel(t, l, card, id) }
	off := read()
	if off.Enabled || off.Protected || len(off.Receipts) != 0 {
		t.Fatal("implicit authorization")
	}
	run := startRoll(t, l, card, id)
	if err := l.SetRolls(card, id, true, off.Revision); err != errShelfBusy {
		t.Fatal(err)
	}
	run.end()
	if err := l.SetRolls(card, id, true, off.Revision); err != nil {
		t.Fatal(err)
	}
	active := read()
	if !active.Enabled || active.Revision == off.Revision {
		t.Fatal("missing authorization")
	}
	if _, err := l.SetHidden(card, id, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := l.SetRolls(card, id, false, active.Revision); err != errRollStale {
		t.Fatal("stale branch", err)
	}
	if err := l.SetRolls(card, id, false, read().Revision); err != nil {
		t.Fatal(err)
	}
	if read().Enabled || l.SetRolls(card, id, true, off.Revision) != errRollStale {
		t.Fatal("replayed authorization")
	}
	if m, err := l.Remember(card, id); err != nil || m.Enabled {
		t.Fatal("linked memory grant", err)
	}
}

func stagePanelRoll(t *testing.T, run *modelTurn, turn string) int {
	t.Helper()
	defer run.end()
	for i, raw := range []string{`{"dice":"d6-1","label":"Check","target":0}`, `{"dice":"d1","label":"rejected-private"}`, `{`} {
		key := rollKey{turn, "provider-id", i + 1, 4}
		if _, err := run.recordRoll(t.Context(), key, []byte(raw), func(int) int { return 0 }, save); err != nil {
			t.Fatal(err)
		}
	}
	child := run.t.append(run.parent, messageRow("Guide", "reply", false))
	run.bindRolls(child, turn)
	if err := run.commit(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	return child
}

func TestRollPanelProjectsCurrentBranch(t *testing.T) {
	run, path := rollSession(t)
	l, card, id := run.lib, run.host, run.id
	first := stagePanelRoll(t, run, "first-turn")
	second := stagePanelRoll(t, startRoll(t, l, card, id), "second-turn")
	check := func(nodes ...int) RollPanel {
		t.Helper()
		p := readRollPanel(t, l, card, id)
		if p.ReceiptsUnavailable || len(p.Receipts) != len(nodes)*3 {
			t.Fatal("wrong receipt count")
		}
		for i, node := range nodes {
			want := []RollEntry{
				{Source: node, Status: "committed", Dice: "d6-1", Label: "Check", Values: []int{1}, Modifier: -1, Target: new(0), Pass: new(true)},
				{Source: node, Status: "rejected", Code: "invalid_argument", Values: []int{}},
				{Source: node, Status: "rejected", Code: "invalid_arguments", Values: []int{}},
			}
			if !reflect.DeepEqual(p.Receipts[i*3:i*3+3], want) {
				t.Fatal("wrong receipt projection")
			}
		}
		for _, s := range []string{"first-turn", "provider-id", "rejected-private", "function.arguments", "executionId", "supported range"} {
			if bytes.Contains(encoded(p), []byte(s)) {
				t.Fatal("private receipt data reached panel")
			}
		}
		return p
	}
	active := check(first, second)
	if err := l.SetRolls(card, id, false, active.Revision); err != nil {
		t.Fatal(err)
	}
	off := check()
	if err := l.SetRolls(card, id, true, off.Revision); err != nil {
		t.Fatal(err)
	}
	check(first, second)
	if _, err := l.SetHidden(card, id, first, true); err != nil {
		t.Fatal(err)
	}
	check(second)
	if _, err := l.Change(card, id, second, "branch", "other"); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := l.Change(card, id, second, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(second)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	doc[first].ProtectedState = true
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	locked := check()
	if !locked.Protected || !locked.Enabled || l.SetRolls(card, id, false, locked.Revision) != nil {
		t.Fatal("cannot revoke on protected path")
	}
	if err := l.SetRolls(card, id, true, check().Revision); err != errRollUnavailable {
		t.Fatal("authorized protected path", err)
	}
}

func TestRollPanelCorruptLedgerAllowsRevocationOnly(t *testing.T) {
	for _, damage := range []string{"corrupt", "missing"} {
		t.Run(damage, func(t *testing.T) {
			run, path := rollSession(t)
			l, card, id := run.lib, run.host, run.id
			stagePanelRoll(t, run, "bound")
			var err error
			if damage == "missing" {
				err = os.Remove(path + ".rolls")
			} else {
				err = save(path+".rolls", []byte("damaged"))
			}
			if err != nil {
				t.Fatal(err)
			}
			p := readRollPanel(t, l, card, id)
			if !p.ReceiptsUnavailable || !p.Enabled || len(p.Receipts) != 0 {
				t.Fatal("damage hidden")
			}
			run = startRoll(t, l, card, id)
			for _, turn := range []string{"bound", "new"} {
				_, err := run.recordRoll(t.Context(), rollKey{turn, "provider-id", 1, 4}, []byte(`{"dice":"d6-1","label":"Check","target":0}`), func(int) int { t.Fatal("draw after damage"); return 0 }, save)
				if err != errShelfStorage {
					t.Fatal(err)
				}
			}
			run.end()
			if err := l.SetRolls(card, id, false, p.Revision); err != nil {
				t.Fatal(err)
			}
			off := readRollPanel(t, l, card, id)
			if off.Enabled || l.SetRolls(card, id, true, off.Revision) != errShelfStorage {
				t.Fatal("damaged ledger allowed a new grant")
			}
		})
	}
}
