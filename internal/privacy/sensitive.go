// Package privacy identifies credential formats also masked by the Flutter client.
package privacy

import "regexp"

var credentials = regexp.MustCompile(
	`(?i:(?:密码|口令|密钥|令牌|私钥|验证码|passphrase|api key|access key|private key)\s*[:：=])|` +
		`-----BEGIN |://[^\s/:@?#]*:[^\s/@?#]+@` +
		`|(?i:dshgo://pair\?|(?:https|dshgo)://go\.(?:chimneys\.ai|dshtui\.com)/(?:f#v1\.|c/[a-z0-9]{10}/?#k=))` +
		`|(?i:\b(?:bearer|basic)\s+\S+|(?:password|passwd|token|secret|credential|cookie|authorization|api[_-]?key|access[_-]?key|private[_-]?key|DSH_OHOS_SIGN)["']?[\s\p{Z}]*[:=])` +
		`|sk-[\w-]{20,}|AIza[\w-]{35}|(?:gh[opusr]|npm)_[a-zA-Z0-9]{36,}|github_pat_\w{22,}|glpat-[\w-]{20,}|hf_[a-zA-Z0-9]{30,}` +
		`|(?:AKIA|ASIA)[A-Z0-9]{16}|LTAI[a-zA-Z0-9]{12,20}|AKID[a-zA-Z0-9]{28,36}|xox[abprs]-[a-zA-Z0-9-]{10,}` +
		`|[sr]k_(?:live|test)_[a-zA-Z0-9]{16,}|whsec_[a-zA-Z0-9]{24,}|eyJ[\w-]{8,}\.eyJ[\w-]{8,}\.[\w-]{8,}`)

var ambiguous = regexp.MustCompile(`[\p{Cc}\p{Cf}\p{Zl}\p{Zp}�]|[•*]{3,}`)

// Sensitive recognizes credentials in untrusted text, including multiline drafts.
func Sensitive(text string) bool {
	return credentials.MatchString(text)
}

// UnsafeLabel keeps masked or visually ambiguous actions out of condensed views.
func UnsafeLabel(text string) bool {
	return ambiguous.MatchString(text) || Sensitive(text)
}
