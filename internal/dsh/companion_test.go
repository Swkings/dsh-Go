package dsh

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCompanionContract(t *testing.T) {
	for _, entry := range []struct {
		op, method, path string
		body, wire       object
	}{
		{"state", "GET", "", nil, nil},
		{"memories", "GET", "/memories", object{"storeId": "one"}, nil},
		{"context", "POST", "/context", object{"storeId": "one", "query": "home", "limit": 6.0}, object{"query": "home", "limit": 6.0}},
		{"interact", "POST", "/events", object{"type": "visit"}, nil},
		{"remember", "POST", "/memories", object{"memory": object{"id": "new"}}, nil},
		{"forget", "POST", "/memories/delete", object{"id": "old"}, nil},
		{"clear", "POST", "/memories/clear", object{}, nil},
	} {
		t.Run(entry.op, func(t *testing.T) {
			if entry.method == "POST" && entry.wire == nil {
				entry.body["storeId"], entry.body["expectedRevision"] = "one", 7.0
				entry.wire = entry.body
			}
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != entry.method || r.URL.Path != companionPath+entry.path {
					t.Error("wrong companion operation")
				}
				var body object
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF || !reflect.DeepEqual(body, entry.wire) {
					t.Error("unexpected request body")
				}
				io.WriteString(w, `{"storeId":"one","revision":8}`)
			})
			doc, err := c.Companion(t.Context(), entry.op, entry.body)
			if err != nil || doc["revision"] != 8.0 {
				t.Fatal("missing host acknowledgement", err)
			}
		})
	}
}

func TestCompanionConflictIsNotReplayed(t *testing.T) {
	var requests atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(409)
		io.WriteString(w, `{"error":{"code":"companion/conflict","message":"private contents"}}`)
	})
	for _, op := range []string{"memories/clear", "session-tools", "export"} {
		if _, err := c.Companion(t.Context(), op, object{"storeId": "one"}); err == nil {
			t.Fatal("unregistered operation")
		}
	}
	if _, err := c.Companion(t.Context(), "remember", object{"storeId": "one", "expectedRevision": 1}); err == nil || err.Error() != "companion/conflict" || requests.Load() != 1 {
		t.Fatal("conflict was hidden, disclosed content or retried")
	}
}

func TestCompanionExport(t *testing.T) {
	for _, tc := range []struct {
		store, schema string
		revision      int64
		want          string
	}{
		{"one", "dsh-go/companion-export", 7, ""},
		{"two", "dsh-go/companion-export", 7, "companion/store-changed"},
		{"one", "dsh-go/companion-export", 8, "companion/conflict"},
		{"one", "unknown", 7, "dsh/invalid-response"},
	} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != companionPath+"/export" {
				t.Error("unexpected export path")
			}
			fmt.Fprintf(w, `{"schema":%q,"storeId":%q,"revision":%d,"memories":[{"text":"海边"}]}`, tc.schema, tc.store, tc.revision)
		})
		b, err := c.CompanionExport(t.Context(), "one", 7)
		if tc.want == "" {
			if err != nil || !json.Valid(b) || !strings.Contains(string(b), "海边") {
				t.Fatal("invalid export", err)
			}
		} else if len(b) != 0 || err == nil || err.Error() != tc.want {
			t.Error("invalid snapshot passed to file picker")
		}
	}
}
