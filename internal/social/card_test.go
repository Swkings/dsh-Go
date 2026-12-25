package social

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func testCard(t *testing.T, name string) (*Identity, SignedCard) {
	t.Helper()
	id, err := NewIdentity()
	if err != nil {
		t.Fatal("generate test identity")
	}
	c, err := SignCard(id, Card{FishID: id.FishID, FishName: name, OwnerAlias: "屋主", GreetingLine: "茶 < 书 & 咖啡 > 雨\u2028好"}, 1234)
	if err != nil {
		t.Fatal("sign test card", err)
	}
	return id, c
}

func TestSocialOriginalCard(t *testing.T) {
	// Same public fixture and deterministic synthetic seeds as social_card_codec_test.dart.
	data, err := os.ReadFile("../../app/test/fixtures/social/fish_card_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		CanonicalUnsigned string
		Card              json.RawMessage
	}
	if json.Unmarshal(data, &fixture) != nil {
		t.Fatal("invalid fixture")
	}
	expected, err := VerifyCard(string(fixture.Card))
	if err != nil {
		t.Fatal("original signature", err)
	}
	seed := make([]byte, 64)
	for i := range seed {
		seed[i] = byte(i)
	}
	keys, _ := json.Marshal(map[string]string{"ed25519": encode(seed[:32]), "x25519": encode(seed[32:])})
	self, err := ParseIdentity(keys)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := SignCard(self, expected.Card, expected.UpdatedAtMs)
	if err != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatal("Go did not reproduce the original signed card")
	}
	unsigned := parseObject([]byte(actual.Canonical))
	delete(unsigned, "signature")
	if canonical(unsigned) != fixture.CanonicalUnsigned {
		t.Fatal("canonical bytes changed")
	}
	restored, err := ParseIdentity(self.Secret())
	if err != nil || !bytes.Equal(restored.Secret(), keys) || restored.FishID != self.FishID {
		t.Fatal("identity round trip")
	}
	for _, bad := range [][]byte{nil, []byte("[]"), []byte("{}"), bytes.Replace(keys, []byte("ed25519"), []byte("bad"), 1)} {
		if _, err := ParseIdentity(bad); err != errIdentity {
			t.Fatal("accepted corrupt saved identity")
		}
	}
}

func TestSocialCanonical(t *testing.T) {
	obj := map[string]any{"\ue000": int64(2), "😀": int64(1), "a": []any{true, nil, "\"\n中"}}
	if canonical(obj) != "{\"a\":[true,null,\"\\\"\\n中\"],\"😀\":1,\"\ue000\":2}" {
		t.Fatal("UTF-16 ordering or JSON escaping")
	}
	if parseObject([]byte(`{"n":1.1}`)) != nil || parseObject([]byte(`{"n":9007199254740992}`)) != nil {
		t.Fatal("accepted imprecise numbers")
	}
	for _, raw := range []string{`{"text":"\ud800"}`, `{"text":"\udc00"}`, `{"text":"\ud800.\udc00"}`} {
		if parseObject([]byte(raw)) != nil {
			t.Fatal("silently replaced malformed Unicode")
		}
	}
	if got := parseObject([]byte(`{"text":"\uD83D\uDE00\\ud800"}`)); got["text"] != `😀\ud800` {
		t.Fatal("lost valid escapes")
	}
	if decode("AB", 1) != nil || decode("AA==", 1) != nil || decode("AA", 1) == nil {
		t.Fatal("noncanonical base64url")
	}
}

func TestSocialCardLimits(t *testing.T) {
	self, signed := testCard(t, "小雨")
	card := signed.Card
	card.FishName = strings.Repeat("🐋", 24)
	card.OwnerAlias = card.FishName
	card.PublicPersona = strings.Repeat("🐋", 60)
	card.GreetingLine = strings.Repeat("鲸", 30)
	tag := strings.Repeat("茶", 12)
	card.Tags = []string{tag, tag, tag}
	if _, err := SignCard(self, card, 1); err != nil {
		t.Fatal("exact card limits", err)
	}
	for _, change := range []func(*Card){
		func(c *Card) { c.FishName += "a" }, func(c *Card) { c.OwnerAlias += "a" }, func(c *Card) { c.GreetingLine += "a" },
		func(c *Card) { c.PublicPersona += "a" }, func(c *Card) { c.Tags = []string{tag + "a"} }, func(c *Card) { c.Tags = append(c.Tags, "") },
		func(c *Card) { c.FishID = "" }, func(c *Card) { c.GitHubLogin = strings.Repeat("x", 8192) },
	} {
		bad := card
		change(&bad)
		if _, err := SignCard(self, bad, 1); err == nil {
			t.Fatal("signed incorrect owner or oversized card")
		}
	}
	if _, err := VerifyCard(strings.Replace(signed.Canonical, "小雨", "大雨", 1)); err != errCard {
		t.Fatal("accepted forged card")
	}
	wire := parseObject([]byte(signed.Canonical))
	delete(wire, "signature")
	wire["publicKey"] = encode(make([]byte, 32))
	wire["signature"] = self.sign([]byte(canonical(wire)))
	if _, err := VerifyCard(canonical(wire)); err != errCard {
		t.Fatal("accepted unusable exchange key")
	}
}

func TestSocialInvite(t *testing.T) {
	self, _ := testCard(t, "雨")
	invite := NewInvite(self)
	link := invite.Link()
	for _, value := range []string{link, "结契码:" + link, "来加我" + link + "。", "Meet at " + link + ".", "[" + link + "]",
		strings.Replace(link, "https://go.chimneys.ai", "dshgo://go.dshtui.com", 1)} {
		if got, err := ParseInvite(value); err != nil || got != invite {
			t.Fatal("cannot recognize complete shared link")
		}
	}
	for _, bad := range []string{link + "A", link + ".extra", "https://example.org/?next=" + link,
		strings.Replace(link, "/f#", "/f/extra#", 1), strings.Replace(link, "/f#", "/f?x#", 1),
		strings.Replace(link, self.FishID, strings.Repeat("0", 20), 1),
		strings.Replace(link, "go.chimneys.ai", "go.chimneys.ai.example.org", 1),
		strings.Replace(link, "go.chimneys.ai", "go.chimneys.ai:443", 1),
		strings.Replace(link, "https", "http", 1), link + "="} {
		if _, err := ParseInvite(bad); err != errInvite {
			t.Fatal("accepted an invalid link or credential prefix")
		}
	}
}

func TestSocialPublicText(t *testing.T) {
	for _, text := range []string{"热茶/冷茶", "盐/糖各一撮", "café/thé", "e\u0301/a", "お茶/水", "茶/水，雨天", "热茶/冷茶；晴天/雨天",
		"tea/coffee", "2026/12/09", "https://example.org/a", "文件在/secret.txt", "看/账本", "看/home。", "看/tmp。", "token=•••", "API_KEY=sk-•••", "max_token=250",
		"Authorization: Bearer •••", "next_token=https://example.org/?page=1", `{"password":"•••"}`} {
		if err := RequirePublicText(text); err != nil {
			t.Fatalf("blocked ordinary public text %q", text)
		}
	}
	for i, text := range []string{"文件在/home/Fern/report.md", "文件在/tmp/tea.txt", "文件在/账本/备忘.txt", `文件在C:\Notes\tea.txt`, `文件在\\host\share\tea.txt`,
		"文件在~/Notes/tea.txt", "文件在./Notes/tea.txt", "文件在../Notes/tea.txt", "文件在file:///leaf/tea.txt", "看 /secret.txt", "路径：/备忘", "热茶 /冷茶", "红/蓝/绿",
		"热茶/冷茶;晴天/雨天", "热茶/冷茶,晴天/雨天", "contact@example.org", "123-456-7890", "Bearer placeholder", "api_key=placeholder", "cookie: sample",
		"password = x", "sk-" + strings.Repeat("x", 20) + "1", "https://user:placeholder@example.org", "token=1234", "ghp_" + strings.Repeat("x", 36), strings.Repeat("a", 2001),
		`password=" hidden"`, `{"credential":" •••"}`, "Cookie: •••; id=hidden", "next_token=https://example.org/?token=hidden"} {
		if err := RequirePublicText("普通", text); err != errPrivate {
			t.Fatal("published private text at index", i)
		}
	}
}
