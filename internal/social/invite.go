package social

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Invite struct {
	FishID, PublicKey, SigningKey, Token string
}

func NewInvite(self *Identity) Invite {
	return Invite{self.FishID, self.PublicKey, self.SigningKey, RandomID()}
}

func (i Invite) Link() string {
	return "https://go.chimneys.ai/f#v1." + i.FishID + "." + i.PublicKey + "." + i.SigningKey + "." + i.Token
}

var candidate = regexp.MustCompile(`(?i:https|dshgo)://(?i:go\.chimneys\.ai|go\.dshtui\.com)/f#v1\.([a-f0-9]{20})\.([A-Za-z0-9_-]{43})\.([A-Za-z0-9_-]{43})\.([A-Za-z0-9_-]{22})`)

// Match a complete link in shared text. Do not extract a credential prefix
// from a longer credential or a URL embedded in somebody else's query.
func ParseInvite(text string) (Invite, error) {
	text = strings.TrimSpace(text)
	for _, m := range candidate.FindAllStringSubmatchIndex(text, -1) {
		if m[0] > 0 && strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_+./@?=%&-", rune(text[m[0]-1])) {
			continue
		}
		if tail := text[m[1]:]; tail != "" {
			r, _ := utf8.DecodeRuneInString(tail)
			next, _ := utf8.DecodeRuneInString(tail[1:])
			if r < utf8.RuneSelf && !unicode.IsSpace(r) && !strings.ContainsRune(")]>,!?;'\"", r) &&
				!(r == '.' && (len(tail) == 1 || unicode.IsSpace(next))) {
				continue
			}
		}
		invite := Invite{text[m[2]:m[3]], text[m[4]:m[5]], text[m[6]:m[7]], text[m[8]:m[9]]}
		key := decode(invite.SigningKey, 32)
		if key != nil && fishID(key) == invite.FishID && decode(invite.PublicKey, 32) != nil && decode(invite.Token, 16) != nil {
			return invite, nil
		}
	}
	return Invite{}, errInvite
}
