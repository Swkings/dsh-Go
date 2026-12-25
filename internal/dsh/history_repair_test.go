package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
)

// Keep the same unequal, overlapping pages as the Dart history-fill harness.
func TestRecoverFollowHistory(t *testing.T) {
	pages := map[int][]int{
		11: {7, 8, 9, 10, 11, 12},
		7:  {5, 6, 7},
		5:  {0, 1, 2, 3, 4, 5},
	}
	var requests = make(chan int, 4)
	client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		rpc, args := readCall(t, r)
		request := obj(args["request"])
		before := int(request["beforeSeq"].(float64))
		requests <- before
		if r.URL.Path != "/api/session/page" || request["throughSeq"] != 11.0 || request["maxMessages"] != 500.0 {
			t.Error("incorrect session history window")
		}
		var records []object
		for _, seq := range pages[before] {
			records = append(records, object{"event": object{"seq": seq}})
		}
		_ = json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc, "result": object{"ok": true, "value": object{"records": records, "hasMore": before != 5}}})
	})
	snapshot := object{"cursor": float64(11), "records": []any{object{"event": object{"seq": float64(11)}}}}
	if err := client.fillSnapshot(t.Context(), "chat", 0, snapshot); err != nil {
		t.Fatal(err)
	}
	var got []int
	for len(requests) > 0 {
		got = append(got, <-requests)
	}
	if !slices.Equal(got, []int{11, 7, 5}) {
		t.Fatalf("requests: %v", got)
	}
	records := list(snapshot["records"])
	if len(records) != 11 {
		t.Fatalf("records: %d", len(records))
	}
	for i, r := range records {
		if obj(obj(r)["event"])["seq"] != float64(i+1) {
			t.Fatal("duplicate or missing record")
		}
	}
	if err := client.fillSnapshot(t.Context(), "chat", 0, snapshot); err != nil || len(requests) > 0 {
		t.Fatal("contiguous snapshot refetched")
	}
}

func TestHistoryRepairRejectsHolesAndCancelledRequests(t *testing.T) {
	client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		rpc, _ := readCall(t, r)
		_ = json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc, "result": object{"ok": true, "value": object{"records": []any{object{"event": object{"seq": 3}}}, "hasMore": true}}})
	})
	snapshot := object{"cursor": float64(5), "records": []any{}}
	if err := client.fillSnapshot(t.Context(), "chat", 1, snapshot); !errors.Is(err, errGap) {
		t.Fatal("accepted a partial window", err)
	}
	if len(list(snapshot["records"])) != 0 {
		t.Fatal("published partial history")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := client.fillSnapshot(ctx, "chat", 1, snapshot); !errors.Is(err, context.Canceled) {
		t.Fatal("continued abandoned repair", err)
	}
}
