package dsh

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionListOverlappingReads(t *testing.T) {
	for _, want := range []string{"newer", "older"} {
		t.Run(want, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var first atomic.Bool
			started, release := make(chan struct{}), make(chan struct{})
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				rpc, _ := readCall(t, r)
				parent := "newer"
				if !first.Swap(true) {
					parent = "older"
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
						return
					}
				} else if want == "older" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				searchResult(w, rpc, object{"items": []object{
					{"sessionId": parent},
					{"sessionId": "child", "origin": "subagent", "parentSessionId": parent},
				}})
			})
			done := make(chan error, 1)
			go func() {
				_, err := c.Sessions(ctx)
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("first read did not reach host")
			}
			_, err := c.Sessions(ctx)
			close(release)
			if (err != nil) != (want == "older") {
				t.Fatal("unexpected second read result", err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
			if c.route("child").parent != want || len(c.search.rows) != 1 || c.search.rows[0].id != want {
				t.Fatal("routing and search must follow the latest successful read")
			}
		})
	}
}
