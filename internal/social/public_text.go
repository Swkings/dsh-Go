package social

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	contactMail    = regexp.MustCompile(`[\w.+%-]+@[\w.-]+\.[A-Za-z]{2,}`)
	contactPhone   = regexp.MustCompile(`(?:^|[^A-Za-z0-9])(\+?[1-9][0-9 ().-]{5,}[0-9])(?:$|[^A-Za-z0-9])`)
	privatePath    = regexp.MustCompile(`file://[^\s"'<>]+|(?:^|[^A-Za-z0-9_.:~/\\])(?:[A-Za-z]:[\\/]|\\\\|~/|\.\.?/|/[^\s\x00-\x1f<>"'，。！？；、]*/)[^\s<>"'，。]+|(?:^|[^\p{L}\p{M}\p{N}_.:~/\\])/[^\s<>"'，。]+|/(?:Users|home|storage|data|sdcard|private|var|tmp|root|mnt)/[^\s"'<>，。]+`)
	privateKey     = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----|[a-z][a-z0-9+.-]*://[^\s/:@?#]+:[^\s/@?#]+@|(?i:\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]+)`)
	apiKey         = regexp.MustCompile(`AIza[\w-]{35}|(?:gh[opusr]|npm)_[a-zA-Z0-9]{36,}|github_pat_\w{22,}|glpat-[\w-]{20,}|hf_[a-zA-Z0-9]{30,}|(?:AKIA|ASIA)[A-Z0-9]{16}\b|LTAI[a-zA-Z0-9]{12,20}\b|AKID[a-zA-Z0-9]{28,36}\b|xox[abprs]-[a-zA-Z0-9-]{10,}|[sr]k_(?:live|test)_[a-zA-Z0-9]{16,}|whsec_[a-zA-Z0-9]{24,}|eyJ[\w-]{8,}\.eyJ[\w-]{8,}\.[\w-]{8,}`)
	skKey          = regexp.MustCompile(`sk-[\w-]{20,}`)
	assignment     = regexp.MustCompile(`(?i)([\w.-]*(?:passw(?:or)?d|passphrase|secret|credential|cookie|authorization|api[_-]?key|access[_-]?key|private[_-]?key|token)[\w.-]*)"?[\t\f\v\p{Z}\x{feff}]*[:=][\t\f\v\p{Z}\x{feff}]*`)
	secretValue    = regexp.MustCompile(`^(?:"(?:\\.|[^"\\\r\n])*|'(?:\\.|[^'\\\r\n])*|[^\s\p{Z}\x{feff}"',;&]+)`)
	maskedHeader   = regexp.MustCompile(`^(?i:Bearer|Basic)(?:\s+•••)?$`)
	notCredential  = regexp.MustCompile(`(?i)(?:^|[_.-])(?:(?:max|min|prompt|completion|input|output|next|prev|previous|continuation|page|cursor|total)[_-]?)+token$`)
	secretName     = regexp.MustCompile(`passw(?:or)?d|passphrase|secret|credential|cookie|authorization`)
	credentialName = regexp.MustCompile(`(?:^|[_.-])(?:api[_-]?key|access[_-]?key|private[_-]?key)$|token$`)
	masked         = regexp.MustCompile(`^(?:github_pat_|[sr]k_(?:live|test)_|whsec_|glpat-|xox[abprs]-|gh[opusr]_|npm_|hf_|sk-|AIza|AKIA|ASIA|LTAI|AKID)?•••$`)
)

func privateAssignment(text string) bool {
	// A readable cursor can itself be a URL containing another assignment.
	// Search all field names independently of the length of each value.
	for _, m := range assignment.FindAllStringSubmatchIndex(text, -1) {
		name, tail := strings.ToLower(text[m[2]:m[3]]), text[m[1]:]
		value := secretValue.FindString(tail)
		if (name == "cookie" || name == "set-cookie") && strings.Contains(text[m[3]:m[1]], ":") && !strings.HasPrefix(text[m[3]:m[1]], `"`) {
			value, _, _ = strings.Cut(tail, "\n")
			value = strings.TrimSuffix(value, "\r")
		} else if strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'") {
			value = value[1:]
		}
		if value == "" || value == "•••" || notCredential.MatchString(name) || strings.HasSuffix(name, "authorization") && maskedHeader.MatchString(value) {
			continue
		}
		if secretName.MatchString(name) || (!masked.MatchString(value) &&
			(credentialName.MatchString(name) || len(utf16.Encode([]rune(value))) >= 8 && strings.Trim(value, "0123456789") != "")) {
			return true
		}
	}
	return false
}

func privateContact(text string) bool {
	if contactMail.MatchString(text) {
		return true
	}
	for _, match := range contactPhone.FindAllStringSubmatch(text, -1) {
		digits := 0
		for _, r := range match[1] {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 7 {
			return true
		}
	}
	return false
}

// Public fields are rejected when the Dart diagnostics/contact/path filters
// would change their contents. Never echo the rejected value in the error.
func RequirePublicText(fields ...string) error {
	for _, text := range fields {
		if !utf8.ValidString(text) || strings.ContainsRune(text, '\x1b') || privateKey.MatchString(text) || apiKey.MatchString(text) ||
			privateAssignment(text) || privateContact(text) || privatePath.MatchString(text) || candidate.MatchString(text) {
			return errPrivate
		}
		for _, key := range skKey.FindAllString(text, -1) {
			if strings.IndexFunc(key[3:min(len(key), 259)], unicode.IsDigit) >= 0 {
				return errPrivate
			}
		}
		for line := range strings.SplitSeq(text, "\n") {
			if len(line) > 2000 && len(utf16.Encode([]rune(line))) > 2000 {
				return errPrivate
			}
		}
	}
	return nil
}
