package social

import (
	"crypto/ed25519"
	"unicode/utf8"

	"golang.org/x/crypto/curve25519"
)

const cardSchema = "dsh.fish.card.v2"
const cardLimit = 8192

type Card struct {
	FishID        string   `json:"fishId"`
	FishName      string   `json:"fishName"`
	OwnerAlias    string   `json:"ownerAlias"`
	PublicPersona string   `json:"publicPersona"`
	Tags          []string `json:"tags"`
	GreetingLine  string   `json:"greetingLine"`
	GitHubLogin   string   `json:"githubLogin,omitempty"`
	Island        *Island  `json:"island,omitempty"`
}

type SignedCard struct {
	Canonical   string
	Card        Card
	PublicKey   string
	SigningKey  string
	UpdatedAtMs int64
}

func (c Card) validLengths() bool {
	if len(c.Tags) > 3 || utf8.RuneCountInString(c.FishName) > 24 || utf8.RuneCountInString(c.OwnerAlias) > 24 ||
		utf8.RuneCountInString(c.PublicPersona) > 60 || utf8.RuneCountInString(c.GreetingLine) > 30 {
		return false
	}
	for _, tag := range c.Tags {
		if utf8.RuneCountInString(tag) > 12 {
			return false
		}
	}
	return true
}

// Apply privacy rules before publishing locally written text. Read-only
// verification must still accept the original signed cards of older peers.
func (c Card) Validate() error {
	if !c.validLengths() {
		return errCard
	}
	return RequirePublicText(append([]string{c.FishName, c.OwnerAlias, c.PublicPersona, c.GreetingLine, c.GitHubLogin}, c.Tags...)...)
}

func SignCard(self *Identity, card Card, updatedAtMs int64) (SignedCard, error) {
	return signCard(self, card, updatedAtMs, nil, islandPublicKey)
}

func signCard(self *Identity, card Card, updatedAtMs int64, proof map[string]any, issuer string) (SignedCard, error) {
	if card.FishID != self.FishID {
		return SignedCard{}, errCard
	}
	if err := card.Validate(); err != nil {
		return SignedCard{}, err
	}
	tags := make([]any, len(card.Tags))
	for i, t := range card.Tags {
		tags[i] = t
	}
	// Island is a read-only projection. A local form cannot supply a claim.
	wire := map[string]any{
		"schema": cardSchema, "fishId": self.FishID, "publicKey": self.PublicKey, "signingKey": self.SigningKey,
		"fishName": card.FishName, "ownerAlias": card.OwnerAlias, "publicPersona": card.PublicPersona,
		"tags": tags, "greetingLine": card.GreetingLine, "whaleIsland": nil, "updatedAtMs": updatedAtMs,
	}
	if card.GitHubLogin != "" {
		wire["githubLogin"] = card.GitHubLogin
	}
	if proof != nil {
		wire["whaleIsland"] = proof
	}
	wire["signature"] = self.sign([]byte(canonical(wire)))
	return verifyCard(canonical(wire), issuer)
}

func VerifyCard(text string) (SignedCard, error) {
	return verifyCard(text, islandPublicKey)
}

func verifyCard(text, islandIssuer string) (SignedCard, error) {
	wire := parseObject([]byte(text))
	if wire["schema"] != cardSchema {
		return SignedCard{}, errCard
	}
	full := canonical(wire)
	if len(full) > cardLimit {
		return SignedCard{}, errSize
	}
	key, _ := wire["signingKey"].(string)
	exchange, _ := wire["publicKey"].(string)
	signature, _ := wire["signature"].(string)
	signing, pub, sig := decode(key, 32), decode(exchange, 32), decode(signature, 64)
	stamp, ok := wire["updatedAtMs"].(int64)
	if !ok || signing == nil || pub == nil || sig == nil || fishID(signing) != wire["fishId"] {
		return SignedCard{}, errCard
	}
	delete(wire, "signature")
	if !ed25519.Verify(signing, []byte(canonical(wire)), sig) {
		return SignedCard{}, errCard
	}
	// A signed low-order X25519 key cannot receive any authenticated mail.
	if _, err := curve25519.X25519(curve25519.Basepoint, pub); err != nil {
		return SignedCard{}, errCard
	}
	card := Card{FishID: fishID(signing)}
	for field, target := range map[string]*string{"fishName": &card.FishName, "ownerAlias": &card.OwnerAlias,
		"publicPersona": &card.PublicPersona, "greetingLine": &card.GreetingLine} {
		*target, ok = wire[field].(string)
		if !ok {
			return SignedCard{}, errCard
		}
	}
	if wire["githubLogin"] != nil {
		card.GitHubLogin, ok = wire["githubLogin"].(string)
		if !ok {
			return SignedCard{}, errCard
		}
	}
	tags, ok := wire["tags"].([]any)
	if !ok || len(tags) > 3 {
		return SignedCard{}, errCard
	}
	card.Tags = make([]string, len(tags))
	for i, v := range tags {
		card.Tags[i], ok = v.(string)
		if !ok {
			return SignedCard{}, errCard
		}
	}
	if !card.validLengths() {
		return SignedCard{}, errCard
	}
	// A missing or invalid optional attestation leaves the signed card usable.
	card.Island = verifyIsland(wire["whaleIsland"], card.FishID, islandIssuer)
	return SignedCard{Canonical: full, Card: card, PublicKey: exchange, SigningKey: key, UpdatedAtMs: stamp}, nil
}
