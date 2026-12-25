package tavern

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyGlobals(t *testing.T) {
	for _, mode := range []string{"directory", "zip"} {
		t.Run(mode, func(t *testing.T) {
			source := legacyV5(t)
			// Dart accepts a UTF-8 BOM at the start and preserves it in strings.
			settings := []byte("\ufeff" + `{"version":1,
				"settings":{"globalVariables":{"hidden":1},"provider":{"model":"private"}},
				"scriptLibrary":{"source":"private"},
				"globalVariables":{"tag":"shared","nil":null,"nested":[null,false,{"key":"\ufeff海"}],
				"literal":"{{incglobalvar::side}}","count":2,"local":"ignored","empty":"ignored"}}`)
			path := filepath.Join(source, "settings.json")
			fixtureFile(t, path, settings)
			fixtureSQL(t, source, `UPDATE nodes SET extra='{"dshgo":{"tavernState":{"variables":{"tag":"left"}}}}' WHERE id='a1';
				 UPDATE nodes SET extra='{"dshgo":{"tavernState":{"variables":{"tag":"right"}}}}' WHERE id='b1';`)
			input := source
			if mode == "zip" {
				input = zipFixture(t, source, false)
			}
			lib := Library{dir: t.TempDir()}
			file := filepath.Join(lib.dir, globalsFile)
			before := []byte(`{"local":"here","empty":null,"wide":9007199254740993}`)
			fixtureFile(t, file, before)
			p, err := lib.Preview(t.Context(), input)
			if err != nil || p.Globals != 5 || p.Skipped != 2 || bytes.Contains(encoded(p), []byte("shared")) {
				t.Fatal("incorrect preview", p, err)
			}
			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, before) {
				t.Fatal("preview changed existing globals", err)
			}
			if err = lib.Confirm(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, settings) {
				t.Fatal("source changed", err)
			}
			data, err := os.ReadFile(file)
			if err != nil || !bytes.Contains(data, []byte("9007199254740993")) || bytes.Contains(data, []byte("private")) {
				t.Fatal("wrong persisted data", err)
			}
			fresh := Library{dir: lib.dir}
			v, err := fresh.globalVars()
			if err != nil || len(v) != 8 || v["local"] != "here" || v["empty"] != nil || v["nil"] != nil ||
				v.get("nested") != "[null,false,{\"key\":\"\ufeff海\"}]" {
				t.Fatal("lost original types or changed local values", err)
			}
			card, id := legacyID("card", "card"), legacyID("chat", "story")
			chat, err := fresh.Open(card, id)
			if err != nil {
				t.Fatal(err)
			}
			for i, local := range []string{"right", "left"} {
				if i == 1 {
					chat, err = fresh.Change(card, id, chat.Branches[1].Choices[0].Node, "select", "")
					if err != nil {
						t.Fatal(err)
					}
				}
				chat, err = fresh.Change(card, id, chat.Branches[2].Node, "edit",
					"{{.tag}}|{{$tag}}|{{hasglobalvar::nil}}|{{getglobalvar::count}}|{{$literal}}")
				if err != nil || chat.Messages[2].Content != local+"|shared|true|2|{{incglobalvar::side}}" {
					t.Fatal("wrong global/local projection", err)
				}
			}
			p, err = fresh.Preview(t.Context(), input)
			if err != nil || p.Globals != 0 || p.Skipped != 10 {
				t.Fatal("duplicate import", p, err)
			}
			if err = fresh.Confirm(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, data) {
				t.Fatal("reimport or macro read changed globals", err)
			}
		})
	}
}

func TestLegacyGlobalsAbort(t *testing.T) {
	for _, cause := range []string{"cancel", "source changed", "different conflict", "late conflict", "bad source", "bad local"} {
		t.Run(cause, func(t *testing.T) {
			ctx := t.Context()
			lib := Library{dir: t.TempDir()}
			file := filepath.Join(lib.dir, globalsFile)
			local := []byte(`{"a":"local"}`)
			fixtureFile(t, file, local)
			source := legacyV5(t)
			path := filepath.Join(source, "settings.json")
			fixtureFile(t, path, []byte(`{"version":1,"globalVariables":{"a":1,"b":2}}`))
			p, err := lib.Preview(ctx, source)
			if err != nil || p.Globals != 1 {
				t.Fatal(p, err)
			}
			want := errStale
			switch cause {
			case "cancel":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				err, want = lib.Confirm(cancelled, p.ID), context.Canceled
			case "source changed":
				fixtureFile(t, path, []byte(`{"version":1,"globalVariables":{"a":1,"b":3}}`))
				err = lib.Confirm(ctx, p.ID)
			case "different conflict":
				local = []byte(`{"b":"local"}`)
				fixtureFile(t, file, local)
				err = lib.Confirm(ctx, p.ID)
			case "late conflict":
				plan, e := lib.prepare(ctx, source, t.TempDir())
				if e != nil {
					t.Fatal(e)
				}
				local = []byte(`{"a":1,"b":"another turn"}`)
				fixtureFile(t, file, local)
				err = plan.publish(ctx)
			case "bad source":
				fixtureFile(t, path, []byte(`{"version":1,"globalVariables":{"b":1e999}}`))
				err, want = lib.Confirm(ctx, p.ID), errBackup
			case "bad local":
				local = []byte(`null`)
				fixtureFile(t, file, local)
				err, want = lib.Confirm(ctx, p.ID), errGlobalStorage
			}
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, local) {
				t.Fatal("local state damaged", err)
			}
			if files, err := os.ReadDir(lib.dir); err != nil || len(files) != 1 {
				t.Fatal("partial migration left behind", err)
			}
		})
	}
}
