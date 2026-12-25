package social

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"
)

type islandTransport func(*http.Request) (*http.Response, error)

func (f islandTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const fixtureAccess = "testIslandAuthor"

func islandAuthor(fn func(int64, string, string) error) error {
	return fn(23, "neighbor", fixtureAccess)
}
func claimFields(id string) args {
	return args{"fishId": id, "accountId": "23", "login": "neighbor", "consent": true}
}
func islandReply(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}
}

func TestIslandWorker(t *testing.T) {
	origin := mailbox(t)
	endpoint, err := url.Parse(origin)
	if err != nil || endpoint.Hostname() != "127.0.0.1" {
		t.Fatal("missing local Worker")
	}
	// Read the ephemeral fixture's public key here only. Production uses its pin.
	reply, err := http.Get(origin + "/api/island/v1/attest-key")
	if err != nil {
		t.Fatal("fixture issuer unavailable")
	}
	defer reply.Body.Close()
	var key struct{ PublicKey string }
	if json.NewDecoder(reply.Body).Decode(&key) != nil || decode(key.PublicKey, 32) == nil {
		t.Fatal("invalid test issuer")
	}
	stars, claims := 0, 0
	local := islandTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer "+fixtureAccess && req.URL.String() != islandStatsURL {
			t.Fatal("missing GitHub authorization")
		}
		switch req.URL.String() {
		case islandStarURL:
			if req.Method != "GET" || req.Header.Get("X-GitHub-Api-Version") != "2022-11-28" {
				t.Fatal("invalid Star verification")
			}
			stars++
			return islandReply(204, nil), nil
		case islandClaimURL:
			if req.Method != "POST" || req.Header.Get("Content-Type") != "application/json" {
				t.Fatal("invalid claim request")
			}
			claims++
		case islandStatsURL:
			if req.Method != "GET" || req.Header.Get("Authorization") != "" {
				t.Fatal("stats must be anonymous")
			}
		default:
			t.Fatal("unexpected island endpoint")
		}
		loop := req.Clone(req.Context())
		loop.URL.Scheme, loop.URL.Host, loop.Host = endpoint.Scheme, endpoint.Host, endpoint.Host
		return http.DefaultTransport.RoundTrip(loop)
	})
	newOwner := func() *phone {
		p := newPhone(t, origin, new(string))
		p.islands = islandClient{transport: local, issuer: key.PublicKey}
		return p
	}
	run := func(p *phone, action string, fields args) args {
		t.Helper()
		view, err := p.RunWithAuthor(t.Context(), action, fields, islandAuthor)
		if err != nil || view["issue"] != nil {
			t.Fatalf("island action %s failed: %v %v", action, err, view["issue"])
		}
		data, _ := json.Marshal(view)
		if bytes.Contains(data, []byte(fixtureAccess)) || bytes.Contains(data, []byte("workerSignature")) || bytes.Contains(p.vault.data, []byte(fixtureAccess)) {
			t.Fatal("private material copied")
		}
		return view
	}
	owned := func(p *phone) *claimedIsland {
		t.Helper()
		claim, ok := p.run("state", nil)["claimedIsland"].(*claimedIsland)
		if !ok || claim.SerialNo != 1 || claim.Login != "neighbor" || claim.AccountID != "23" || !claim.Verified || claim.TotalClaimed != 1 || claim.ClaimedAt == "" || claim.DNA["theme"] == nil {
			t.Fatal("missing durable claim")
		}
		return claim
	}
	public := func(p *phone, expected bool) {
		t.Helper()
		card, err := p.Client.GetCard(t.Context(), p.id)
		if err != nil || card == nil {
			t.Fatal("no hosted card")
		}
		signed, err := verifyCard(card.Canonical, key.PublicKey)
		if err != nil || signed.Card.FishName != "海星" {
			t.Fatal("bad hosted card")
		}
		proof, _ := parseObject([]byte(signed.Canonical))["whaleIsland"].(args)
		if expected {
			if len(proof) != 7 || proof["fishId"] != p.id || proof["claimedAt"] != nil || proof["totalClaimed"] != nil || signed.Card.GitHubLogin != "neighbor" || signed.Card.Island == nil || signed.Card.Island.SerialNo != 1 {
				t.Fatal("invalid public projection")
			}
		} else if proof != nil || signed.Card.Island != nil || signed.Card.GitHubLogin != "" {
			t.Fatal("island still public")
		}
	}
	p := newOwner()
	if p.run("islandStats", nil)["totalClaimed"] != int64(0) {
		t.Fatal("nonempty registry")
	}
	fields := claimFields(p.id)
	run(p, "islandClaim", fields)
	original := owned(p)
	if card, err := p.Client.GetCard(t.Context(), p.id); err != nil || card != nil {
		t.Fatal("claim published a card without approval")
	}
	if p.run("islandStats", nil)["totalClaimed"] != int64(1) {
		t.Fatal("missing registry entry")
	}
	fields["on"] = true
	fields["card"] = args{"fishName": "海星", "githubLogin": "forged", "island": args{"serialNo": 99}}
	run(p, "publish", fields)
	public(p, true)
	if stars != 1 || claims != 2 {
		t.Fatal("publication did not refresh the proof")
	}
	p.run("islandUnpublish", args{"fishId": p.id})
	public(p, false)
	if !reflect.DeepEqual(original, owned(p)) {
		t.Fatal("local claim lost")
	}
	p.run("hidden", args{"on": true})
	run(p, "publish", fields)
	if card, err := p.Client.GetCard(t.Context(), p.id); err != nil || card != nil {
		t.Fatal("hidden card became public")
	}
	p.run("islandUnpublish", args{"fishId": p.id})
	p.run("hidden", args{"on": false})
	public(p, false)

	next := newOwner()
	run(next, "islandClaim", claimFields(next.id))
	if !reflect.DeepEqual(original, owned(next)) {
		t.Fatal("same account lost its serial or DNA")
	}
	fields["fishId"] = next.id
	run(next, "publish", fields)
	public(next, true)
	public(p, false)
	if stars != 2 || claims != 5 {
		t.Fatal("unexpected verification count")
	}
}
