package share

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestHostedDeleteRestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		down time.Duration
		undo bool
	}{
		{"remaining time", time.Second, false},
		{"overdue", time.Minute, false},
		{"undo after restart", time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &hostedMemory{}
				var deletes atomic.Int32
				host := hostedHandler(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodPost {
						receipt(w)
						return
					}
					if r.Method != http.MethodDelete || r.URL.RequestURI() != "/api/v1/c/K123456789" ||
						r.Header.Get("Authorization") != "Bearer "+strings.Repeat("a", 43) {
						t.Error("unexpected request")
					}
					deletes.Add(1)
					w.WriteHeader(204)
				})
				h := &Hosted{store: store, transport: host}
				item, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.Delete(item.ID, false); err != review {
					t.Fatal("delete without confirmation")
				}
				pending, err := h.Delete(item.ID, true)
				if err != nil || !pending.Saved || pending.DeleteAt != time.Now().Add(4*time.Second).UnixMilli() {
					t.Fatal("missing four-second deadline")
				}
				if _, err := h.Delete(item.ID, true); err != hostedBusy {
					t.Fatal("duplicate confirmation accepted")
				}
				if _, err := h.URL(item.ID); err != hostedBusy {
					t.Fatal("pending link can still be copied")
				}
				time.Sleep(time.Second)
				h.Close()
				time.Sleep(tc.down)
				synctest.Wait()
				if deletes.Load() != 0 {
					t.Fatal("closed service sent a request")
				}
				h = &Hosted{store: store, transport: host}
				rows, err := h.Links()
				if err != nil || len(rows) != 1 || rows[0] != pending {
					t.Fatal("pending row was lost or deadline changed")
				}
				if tc.undo {
					if err := h.UndoDelete(item.ID, pending.DeleteAt-1); err != hostedBusy {
						t.Fatal("undo for a different confirmation accepted")
					}
					if err := h.UndoDelete(item.ID, pending.DeleteAt); err != nil {
						t.Fatal(err)
					}
					h.Close()
					h = &Hosted{store: store, transport: host}
					rows, err := h.Links()
					if err != nil || len(rows) != 1 || rows[0] != item {
						t.Fatal("undo did not survive restart")
					}
				}
				if remaining := time.Until(time.UnixMilli(pending.DeleteAt)); remaining > 0 {
					time.Sleep(remaining - time.Millisecond)
					synctest.Wait()
					if deletes.Load() != 0 {
						t.Fatal("sent DELETE before the original deadline")
					}
					time.Sleep(time.Millisecond)
				}
				synctest.Wait()
				rows, err = h.Links()
				if err != nil || tc.undo && (deletes.Load() != 0 || len(rows) != 1) || !tc.undo && (deletes.Load() != 1 || len(rows) != 0) {
					t.Fatal("delete was skipped, duplicated or applied after undo")
				}
			})
		})
	}
}

func TestHostedDeleteShutdownInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &hostedMemory{}
		sent := make(chan struct{})
		deletes := 0
		host := hostedHandler(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				receipt(w)
				return
			}
			deletes++
			if deletes == 1 {
				close(sent)
				<-r.Context().Done()
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(404)
		})
		h := &Hosted{store: store, transport: host}
		item, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := h.Delete(item.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		<-sent
		if err := h.UndoDelete(item.ID, pending.DeleteAt); err != hostedBusy {
			t.Fatal("allowed undo during DELETE")
		}
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0] != pending {
			t.Fatal("history blocked or forgot the active request")
		}
		h.Close()
		synctest.Wait()
		h = &Hosted{store: store, transport: host}
		if _, err := h.Links(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if rows, err := h.Links(); err != nil || len(rows) != 0 || deletes != 2 {
			t.Fatal("lost pending confirmation or failed to handle an already gone link")
		}
	})
}

func TestHostedDeleteKeepsConcurrentUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &hostedMemory{}
		sent, release := make(chan struct{}), make(chan struct{})
		host := hostedHandler(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodDelete:
				close(sent)
				<-release
				w.WriteHeader(204)
			case r.URL.Query().Get("ttl") == "forever":
				w.WriteHeader(201)
				_ = json.NewEncoder(w).Encode(map[string]string{"id": "N000000002", "deleteToken": strings.Repeat("b", 43)})
			default:
				receipt(w)
			}
		})
		h := &Hosted{store: store, transport: host}
		old, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Delete(old.ID, true); err != nil {
			t.Fatal(err)
		}
		<-sent
		next, err := h.Publish(t.Context(), hostedDraft(), "forever", true)
		close(release)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		h.Close()
		h = &Hosted{store: store, transport: host}
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0] != next {
			t.Fatal("deletion overwrote a concurrent upload")
		}
	})
}

func TestHostedUndoLocalFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &hostedMemory{}
		host := hostedHandler(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Error("undo failed to stop deletion")
			}
			receipt(w)
		})
		h := &Hosted{store: store, transport: host}
		item, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := h.Delete(item.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		store.blocked = true
		if err := h.UndoDelete(item.ID, pending.DeleteAt); err == nil || err.Error() != "hosted/undo-local" {
			t.Fatal("missing warning about the unsaved undo")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0].Saved || rows[0].DeleteAt != 0 {
			t.Fatal("lost session-only undo")
		}
		store.blocked = false
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0] != item {
			t.Fatal("local retry did not persist undo")
		}
		h.Close()
		h = &Hosted{store: store, transport: host}
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0] != item {
			t.Fatal("restored an undone deletion")
		}
	})
}

func TestHostedDeleteUnsavedUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &hostedMemory{}
		deletes := 0
		h := &Hosted{store: store, transport: hostedHandler(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				store.blocked = true
				receipt(w)
				return
			}
			deletes++
			store.blocked = false
			w.WriteHeader(204)
		})}
		item, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
		if err != nil || item.Saved {
			t.Fatal("expected a live unsaved link")
		}
		pending, err := h.Delete(item.ID, true)
		if err != nil || pending.Saved || pending.DeleteAt == 0 {
			t.Fatal("unsaved link cannot be revoked in this session")
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if rows, err := h.Links(); err != nil || len(rows) != 0 || deletes != 1 {
			t.Fatal("session-only deletion failed")
		}
	})
}

func TestHostedDeleteRequiresValidVault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := hostedRecord{
			HostedItem: HostedItem{ID: "K123456789", DeleteAt: time.Now().UnixMilli()},
			Key:        strings.Repeat("A", 43), DeleteToken: strings.Repeat("a", 43),
		}
		raw, _ := json.Marshal([]hostedRecord{r, {}})
		h := &Hosted{store: &hostedMemory{data: raw}, transport: hostedHandler(func(http.ResponseWriter, *http.Request) {
			t.Error("scheduled deletion before validating the whole vault")
		})}
		if _, err := h.Links(); err != vault.ErrInvalid {
			t.Fatal("corrupt history accepted")
		}
		synctest.Wait()
	})
}
