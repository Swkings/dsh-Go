package social

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestIslandConsentAndAccount(t *testing.T) {
	p := newPhone(t, "http://127.0.0.1", new(string))
	p.islands.transport = islandTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network call"); return nil, nil })
	for _, tc := range []struct {
		name   string
		change func(args)
		want   error
	}{
		{"no-consent", func(in args) { delete(in, "consent") }, errIslandConsent},
		{"wrong-id", func(in args) { in["accountId"] = "42" }, errStale},
		{"wrong-login", func(in args) { in["login"] = "changed" }, errStale},
		{"wrong-fish", func(in args) { in["fishId"] = "changed" }, errStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := claimFields(p.id)
			tc.change(in)
			if _, err := p.RunWithAuthor(t.Context(), "islandClaim", in, islandAuthor); err != tc.want {
				t.Fatalf("got %v", err)
			}
		})
	}
	in := claimFields(p.id)
	noAccount := func(fn func(int64, string, string) error) error { return fn(0, "", "") }
	if _, err := p.RunWithAuthor(t.Context(), "islandClaim", in, noAccount); err != errIslandAuth {
		t.Fatal("signed out author accepted")
	}
	if _, err := p.Run(t.Context(), "islandClaim", in); err != errIslandAuth {
		t.Fatal("claim without Workshop account")
	}
	broken := func(func(int64, string, string) error) error { return errors.New("private-field") }
	if _, err := p.RunWithAuthor(t.Context(), "islandClaim", in, broken); err != errStorage {
		t.Fatal("storage error leaked")
	}
	in["on"] = true
	in["card"] = args{"fishName": "海星", "githubLogin": "neighbor", "island": args{"serialNo": 1}}
	if _, err := p.RunWithAuthor(t.Context(), "publish", in, islandAuthor); err != errStale {
		t.Fatal("published without an approved claim")
	}
	if p.run("state", nil)["claimedIsland"] != nil {
		t.Fatal("unexpected saved claim")
	}
}

func TestIslandServiceErrors(t *testing.T) {
	for _, tc := range []struct {
		name        string
		star, claim int
		want        error
	}{
		{"not-starred", 404, 0, errIslandNotStarred},
		{"not-authorized", 401, 0, errIslandAuth},
		{"unknown-star", 200, 0, errOffline},
		{"bad-auth", 204, 401, errIslandAuth},
		{"unstarred-before-claim", 204, 403, errIslandNotStarred},
		{"limited", 204, 429, errLimited},
		{"redirect", 204, 307, errOffline},
		{"registry-offline", 204, 503, errOffline},
		{"broken-response", 204, 200, errIslandInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPhone(t, "http://127.0.0.1", new(string))
			calls := 0
			p.islands.transport = islandTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Header.Get("Authorization") != "Bearer "+fixtureAccess {
					t.Fatal("authorization missing")
				}
				switch req.URL.String() {
				case islandStarURL:
					return islandReply(tc.star, nil), nil
				case islandClaimURL:
					if tc.claim == 0 || calls != 2 {
						t.Fatal("no Star or repeated claim")
					}
					body, _ := io.ReadAll(req.Body)
					expected, _ := json.Marshal(args{"fishId": p.id})
					if !bytes.Equal(body, expected) {
						t.Fatal("extra claim data")
					}
					resp := islandReply(tc.claim, []byte("private-field"))
					resp.Header.Set("Location", "https://example.invalid/private")
					return resp, nil
				default:
					t.Fatal("redirect followed")
					return nil, nil
				}
			})
			if out, err := p.RunWithAuthor(t.Context(), "islandClaim", claimFields(p.id), islandAuthor); err != tc.want || out != nil {
				t.Fatal("unmapped registry response")
			}
			if p.run("state", nil)["claimedIsland"] != nil {
				t.Fatal("failed claim persisted")
			}
		})
	}
}

func TestIslandUnverifiedAndStaleClaims(t *testing.T) {
	p := newPhone(t, "http://127.0.0.1", new(string))
	p.run("hidden", args{"on": true})
	issuer, _ := testCard(t, "测试签发方")
	p.islands.issuer = issuer.SigningKey
	stamp := func() args {
		out := testStamp(issuer, p.id)
		out["schemaVersion"] = int64(1)
		out["claimedAt"] = "2026-12-07T10:00:00.000Z"
		out["totalClaimed"] = int64(42)
		out["extra"] = "private-field"
		out["dna"].(args)["extra"] = "private-field"
		return out
	}
	reply := stamp()
	p.islands.transport = islandTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == islandStarURL {
			return islandReply(204, nil), nil
		}
		data, _ := json.Marshal(reply)
		return islandReply(200, data), nil
	})
	fields := claimFields(p.id)
	fields["on"] = true
	fields["card"] = args{"fishName": "海星"}
	run := func(action string, want error) {
		t.Helper()
		_, err := p.RunWithAuthor(t.Context(), action, fields, islandAuthor)
		if err != want {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	delete(reply, "workerSignature")
	run("islandClaim", nil)
	if p.run("state", nil)["claimedIsland"].(*claimedIsland).Verified {
		t.Fatal("unsigned claim treated as public proof")
	}
	run("publish", errIslandUnsigned)
	before := bytes.Clone(p.vault.data)
	for _, tamper := range []func(args){
		func(a args) { a["workerSignature"] = "invalid" },
		func(a args) { a["githubId"] = int64(99) },
		func(a args) { a["handle"] = "changed" },
		func(a args) { a["fishId"] = "changed" },
		func(a args) { a["serialNo"] = int64(24) },
		func(a args) { a["dnaHash"] = "changed" },
		func(a args) { a["dna"].(args)["layout"] = "collector_gallery" },
		func(a args) { a["claimedAt"] = "private-field" },
		func(a args) { a["schemaVersion"] = int64(2) },
	} {
		reply = stamp()
		tamper(reply)
		run("islandClaim", errIslandInvalid)
	}
	if !bytes.Equal(before, p.vault.data) {
		t.Fatal("invalid response replaced the previous island")
	}
	reply = stamp()
	p.vault.fail = true
	run("islandClaim", errStorage)
	p.vault.fail = false
	if !bytes.Equal(before, p.vault.data) {
		t.Fatal("storage failure changed the saved claim")
	}
	run("islandClaim", nil)
	before = bytes.Clone(p.vault.data)
	delete(reply, "workerSignature")
	run("publish", errIslandUnsigned)
	reply = stamp()
	reply["serialNo"] = int64(43)
	reply["workerSignature"] = issuer.sign([]byte("dsh.island.v2\n43\n23\n" + previewHash + "\n" + p.id))
	run("publish", errStale)
	if !bytes.Equal(before, p.vault.data) {
		t.Fatal("failed public confirmation persisted")
	}
	reply = stamp()
	run("publish", nil)
	if bytes.Contains(p.vault.data, []byte("private-field")) {
		t.Fatal("private response fields persisted")
	}
	fields["on"] = false
	run("publish", nil)
	card := p.run("state", nil)["card"].(Card)
	if card.Island != nil || card.GitHubLogin != "" {
		t.Fatal("identity persisted on ordinary publication")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.RunWithAuthor(ctx, "islandClaim", fields, islandAuthor); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request accepted")
	}
}
