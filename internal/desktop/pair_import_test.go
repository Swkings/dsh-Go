package desktop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLegacyComputerPreferences(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	value := base64.RawURLEncoding.EncodeToString(key)
	items := `[{"name":"Desk","key":"` + value + `","addresses":["ignored"],"relay":"ignored","relayToken":"ignored"},{"name":"duplicate","key":"` + value + `"},{"key":"bad"}]`
	prefs, _ := json.Marshal(map[string]string{"flutter.paired_computers": items})
	for _, data := range []string{items, string(prefs), `{"paired_computers":` + items + `}`, `<map><string name="flutter.paired_computers">` + items + `</string></map>`} {
		result, err := legacyComputers([]byte(data))
		if err != nil || len(result) != 1 || result[0].Name != "Desk" || len(result[0].Fingerprint) != 64 {
			t.Fatal("unexpected computer hint", err)
		}
		wire, _ := json.Marshal(result)
		if strings.Contains(string(wire), "ignored") || strings.Contains(string(wire), value) {
			t.Fatal("unnecessary preferences reached the UI")
		}
	}
	for _, data := range []string{"", "null", "{}", `{"paired_computers":"unreadable"}`, `[{"key":"bad"}]`, `<map/>`} {
		if _, err := legacyComputers([]byte(data)); !errors.Is(err, invalidComputers) {
			t.Fatal("invalid computer list accepted")
		}
	}
}

func TestLegacyComputerEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	s, link := pairFixture(t, ctx)
	u, _ := url.Parse(link)
	rows, err := legacyComputers([]byte(`[{"name":"Desk","key":"` + u.Query().Get("k") + `","addresses":["invalid:1"]}]`))
	if err != nil || len(rows) != 1 {
		t.Fatal("missing preview")
	}
	book := new(memoryStore)
	s.computers = book
	fp := rows[0].Fingerprint
	different := fp[:63] + "x"
	if _, err := s.ConnectLegacyPair(ctx, link, "Laptop", "", true, different); err == nil || err.Error() != "gateway/computer-changed" || book.data != nil {
		t.Fatal("partial fingerprint match used pairing link or storage")
	}
	if _, err := s.ConnectLegacyPair(ctx, link, "Laptop", "", true, fp); err != nil {
		t.Fatal("matching one-time link was not available", err)
	}
	s.Disconnect()
	saved, err := s.SavedComputers()
	if err != nil || len(saved) != 1 || saved[0].ID != fp[:16] {
		t.Fatal("identity changed after pairing")
	}
	if _, err := s.ConnectSaved(ctx, saved[0].ID, false); err != nil {
		t.Fatal("could not reconnect using new address", err)
	}
}
