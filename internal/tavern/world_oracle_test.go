package tavern

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

// The Dart harness deliberately counts UTF-16 units and supplies every random
// draw. Check the requests for macro expansion too, since ordering consumes RNG.
func TestWorldOracle(t *testing.T) {
	for _, name := range []string{"worldinfo-oracle", "worldinfo-timed-oracle", "worldinfo-timed-edge-oracle"} {
		raw, err := os.ReadFile(fixtureDir + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if raw[0] == '{' {
			var edge struct{ Vectors json.RawMessage }
			if err = json.Unmarshal(raw, &edge); err != nil {
				t.Fatal(err)
			}
			raw = edge.Vectors
		}
		var samples []json.RawMessage
		if err = json.Unmarshal(raw, &samples); err != nil {
			t.Fatal(err)
		}
		for _, sample := range samples {
			var fixture struct {
				Name  string
				Books []struct {
					ID, Source string
					JSON       json.RawMessage
				}
				BookID, Source, BookJSONText string
				Random                       []float64
				Macros                       map[string]string
				Expected                     map[string]any
			}
			if err = json.Unmarshal(sample, &fixture); err != nil {
				t.Fatal(err)
			}
			t.Run(fixture.Name, func(t *testing.T) {
				bookList := []worldBook{}
				add := func(id, source string, raw []byte) {
					book, err := parseBook(raw)
					if err != nil {
						t.Fatal(err)
					}
					book.id, book.source = id, source
					bookList = append(bookList, book)
				}
				for _, book := range fixture.Books {
					add(book.ID, book.Source, book.JSON)
				}
				if fixture.BookJSONText != "" {
					add(fixture.BookID, fixture.Source, []byte(fixture.BookJSONText))
				}
				in := worldInput{Settings: defaultWorldSettings(), MaxContext: 10000, CharacterName: "current", Trigger: "normal"}
				if err = json.Unmarshal(sample, &in); err != nil {
					t.Fatal(err)
				}
				draws := 0
				calls := []string{}
				in.expand = func(value string) string {
					calls = append(calls, value)
					for key, replacement := range fixture.Macros {
						value = strings.ReplaceAll(value, key, replacement)
					}
					return value
				}
				in.random = func() float64 {
					if draws >= len(fixture.Random) {
						t.Fatal("unexpected random draw")
					}
					draws++
					return fixture.Random[draws-1]
				}
				in.tokens = func(text string) int { return len(utf16.Encode([]rune(text))) }
				before := string(encoded(in.Metadata))
				result, err := in.evaluate(context.Background(), bookList)
				if err != nil {
					t.Fatal(err)
				}
				if before != string(encoded(in.Metadata)) {
					t.Error("mutated input metadata")
				}
				activated, timerKeys := []string{}, []string{}
				for _, e := range result.hits {
					activated = append(activated, e.bookID+"."+e.uid)
					timerKeys = append(timerKeys, e.timerKey)
				}
				out := result.sections()
				p := out.positions
				got := map[string]any{
					"activated": activated, "before": strings.Join(p[0], "\n"), "after": strings.Join(p[1], "\n"),
					"authorNoteBefore": p[2], "authorNoteAfter": p[3], "examplesBefore": p[5], "examplesAfter": p[6],
					"depths": out.depths, "outlets": out.outlets, "budget": result.budget, "overflowed": result.overflow,
					"scanRounds": result.rounds, "randomUsed": draws, "expandCalls": calls, "timedWorldInfo": result.state.Timed,
					"activatedCount": len(activated), "activatedTimerKeys": timerKeys,
				}
				if hashes, ok := fixture.Expected["hashes"].([]any); ok {
					byIdentity := map[string]any{}
					for _, hash := range hashes {
						row := hash.(map[string]any)
						byIdentity[worldString(row["world"])+"."+worldString(row["uid"])] = row["hash"]
					}
					index := 0
					for _, book := range bookList {
						for _, e := range book.Entries {
							hash := e.hash(book.id)
							want := byIdentity[book.id+"."+e.uid]
							if fixture.BookJSONText != "" && index < len(hashes) {
								want = hashes[index].(map[string]any)["hash"]
							}
							if float64(hash) != want {
								t.Errorf("hash #%d = %d, want %v", index, hash, hashes)
							}
							index++
						}
					}
					if index != len(hashes) {
						t.Error("entry count mismatch")
					}
					delete(fixture.Expected, "hashes")
				}
				var values map[string]any
				if err = json.Unmarshal(encoded(got), &values); err != nil {
					t.Fatal(err)
				}
				for key, want := range fixture.Expected {
					if !reflect.DeepEqual(values[key], want) {
						t.Errorf("%s = %v, want %v", key, values[key], want)
					}
				}
			})
		}
	}
}
