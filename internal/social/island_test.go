package social

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The original social_card_codec_test.dart uses a temporary test issuer and
// WhaleIslandDna.defaultPreview. Expected hash from computeWhaleIslandDnaHash
// in the share Worker's whale-island-dna.ts.
const previewHash = "1c5604f07f2773ea587123696020603b2e4856e42cd1df37003675cff1b96c83"

func testStamp(issuer *Identity, fishID string) map[string]any {
	return map[string]any{
		"serialNo": int64(42), "githubId": int64(23), "handle": "neighbor", "fishId": fishID,
		"dna": map[string]any{"schemaVersion": int64(1), "theme": "midnight_galaxy", "layout": "classic_studio",
			"windowStyle": "arched_french", "whalePalette": "deepy_royal", "whaleAccessory": "starry_cap",
			"accentPalette": "emerald_brass", "plantStyle": "monstera", "heroProp": "vinyl_turntable", "defaultMood": "night"},
		"dnaHash":         previewHash,
		"workerSignature": issuer.sign([]byte("dsh.island.v2\n42\n23\n" + previewHash + "\n" + fishID)),
	}
}

func stampedCard(owner *Identity, base SignedCard, stamp any) string {
	wire := parseObject([]byte(base.Canonical))
	delete(wire, "signature")
	wire["whaleIsland"] = stamp
	wire["signature"] = owner.sign([]byte(canonical(wire)))
	return canonical(wire)
}

func TestSocialIslandV2(t *testing.T) {
	src, err := os.ReadFile("../../app/lib/companion/social/social_card_codec.dart")
	if err != nil || !bytes.Contains(src, []byte("const socialIslandPublicKey = '"+islandPublicKey+"';")) || decode(islandPublicKey, 32) == nil {
		t.Fatal("Go and Dart must pin the same issuer")
	}
	owner, base := testCard(t, "邻居")
	issuer, _ := testCard(t, "签发测试")
	stamp := testStamp(issuer, owner.FishID)
	dna := stamp["dna"].(map[string]any)
	expected := maps.Clone(dna)
	stamp["unpublished"] = "claim metadata"
	dna["extra"] = "untrusted"
	delete(dna, "schemaVersion")
	raw := stampedCard(owner, base, stamp)
	card, err := verifyCard(raw, issuer.SigningKey)
	if err != nil || card.Canonical != raw || card.Card.Island == nil || card.Card.Island.SerialNo != 42 || !reflect.DeepEqual(card.Card.Island.DNA, expected) {
		t.Fatal("lost the authenticated island or the original signed bytes", err)
	}
	view, _ := json.Marshal(card.Card)
	for _, key := range []string{"githubId", "handle", "neighbor", "workerSignature", "dnaHash", "claim metadata", "untrusted"} {
		if bytes.Contains(view, []byte(key)) {
			t.Fatal("leaked claim metadata to public view")
		}
	}
	if ordinary, err := VerifyCard(raw); err != nil || ordinary.Card.Island != nil || ordinary.Card.FishName != "邻居" {
		t.Fatal("untrusted issuer was accepted or destroyed the ordinary card")
	}
	if _, err := verifyCard(strings.Replace(raw, "邻居", "伪造", 1), issuer.SigningKey); err != errCard {
		t.Fatal("accepted unsigned change to card with island")
	}
	// Public form fields must not be able to recreate even a genuine badge.
	local, err := SignCard(owner, card.Card, 2345)
	if err != nil || local.Card.Island != nil || parseObject([]byte(local.Canonical))["whaleIsland"] != nil {
		t.Fatal("local signing accepted an island from input")
	}
}

func TestSocialIslandInvalidStamp(t *testing.T) {
	owner, base := testCard(t, "邻居")
	issuer, _ := testCard(t, "签发测试")
	other, second := testCard(t, "另一条鱼")
	stamp := testStamp(issuer, owner.FishID)
	for i, change := range []func(map[string]any){
		func(s map[string]any) { delete(s, "fishId") },
		func(s map[string]any) { s["serialNo"] = int64(43) },
		func(s map[string]any) { s["githubId"] = int64(25) },
		func(s map[string]any) { s["handle"] = true },
		func(s map[string]any) { s["workerSignature"] = "invalid" },
		func(s map[string]any) {
			s["workerSignature"] = issuer.sign([]byte("dsh.island.v1\n42\n23\n" + previewHash))
		},
		func(s map[string]any) { s["dnaHash"] = "wrong" },
		func(s map[string]any) { s["dna"].(map[string]any)["theme"] = "cream_studio" },
		func(s map[string]any) { s["dna"].(map[string]any)["schemaVersion"] = int64(2) },
		func(s map[string]any) { delete(s["dna"].(map[string]any), "defaultMood") },
	} {
		bad := testStamp(issuer, owner.FishID)
		change(bad)
		card, err := verifyCard(stampedCard(owner, base, bad), issuer.SigningKey)
		if err != nil || card.Card.Island != nil || card.Card.FishName != "邻居" {
			t.Fatal("invalid optional stamp at index", i)
		}
	}
	relabel := maps.Clone(stamp)
	relabel["fishId"] = other.FishID
	for _, bad := range []any{"invalid", stamp, relabel} {
		card, err := verifyCard(stampedCard(other, second, bad), issuer.SigningKey)
		if err != nil || card.Card.Island != nil || card.Card.FishID != other.FishID {
			t.Fatal("accepted malformed or borrowed stamp")
		}
	}
	fresh, err := verifyCard(stampedCard(other, second, testStamp(issuer, other.FishID)), issuer.SigningKey)
	if err != nil || fresh.Card.Island == nil || fresh.Card.Island.SerialNo != 42 {
		t.Fatal("rebound stamp rejected")
	}
}

func TestSocialIslandMailIgnoresUntrustedIssuer(t *testing.T) {
	a, from := testCard(t, "来访者")
	b, to := testCard(t, "主人")
	from.Canonical = stampedCard(a, from, testStamp(a, a.FishID))
	frame, err := SealMail(a, from, to, "card", 1, map[string]any{})
	if err != nil {
		t.Fatal("bad stamp blocked outgoing card", err)
	}
	got, err := OpenMail(b, frame)
	if err != nil || got.From.Card.Island != nil || got.From.Card.FishName != "来访者" || got.From.Canonical != from.Canonical {
		t.Fatal("peer incorrectly asserted their own island or lost the signed card")
	}
}
