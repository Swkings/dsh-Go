const mask = "••••••"

// Same credential families as secret_mask.dart. Export never needs the prefix
// of a usable credential, even when a provider has a distinctive key format.
const credential =
  /\b(?:sk-[\w-]{20,}|AIza[\w-]{35}|gh[opusr]_[a-zA-Z0-9]{36,}|github_pat_\w{22,}|glpat-[\w-]{20,}|npm_[a-zA-Z0-9]{36,}|hf_[a-zA-Z0-9]{30,}|(?:AKIA|ASIA)[A-Z0-9]{16}|LTAI[a-zA-Z0-9]{12,20}|AKID[a-zA-Z0-9]{28,36}|xox[abprs]-[a-zA-Z0-9-]{10,}|[sr]k_(?:live|test)_[a-zA-Z0-9]{16,}|whsec_[a-zA-Z0-9]{24,}|eyJ[\w-]{8,}\.eyJ[\w-]{8,}\.[\w-]{8,})/g
const assignment =
  /((?:api[_-]?key|secret|token|password|passwd|access[_-]?key|private[_-]?key|DSH_OHOS_SIGN)["']?\s*[:=]\s*)("(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|[^\s,;)}&]+)/gi
const placeholder = /^(?:\$\{?\w+\}?|<[^>]*>|[*•]+|%\w+%)$/
// A streaming message can end in the middle of the invite fragment.
const socialInvite =
  /((?:https|dshgo):\/\/go\.(?:chimneys\.ai|dshtui\.com)\/f#)v1\.[a-z0-9_-]+(?:\.[a-z0-9_-]+){0,3}/gi

export function maskSecrets(text: string) {
  return text
    .replace(
      /-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----|$)/g,
      mask,
    )
    .replace(/(\b(?:proxy-)?authorization["']?\s*[:=]\s*["']?(?:Bearer|Basic)\s+)[\w.~+/=-]+/gi, "$1" + mask)
    .replace(/(\b(?:set-)?cookie["']?\s*[:=]\s*)[^\n\r]+/gi, "$1" + mask)
    .replace(/dshgo:\/\/pair\?\S+/gi, mask)
    .replace(socialInvite, "$1" + mask)
    .replace(
      /((?:https|dshgo):\/\/(?:go\.chimneys\.ai|go\.dshtui\.com)\/c\/[a-z0-9]{10}\/?#k=)[a-z0-9_-]{43}/gi,
      "$1" + mask,
    )
    .replace(/(\b[a-z][a-z0-9+.-]*:\/\/[^\s/:@?#]*:)[^\s/@?#]+@/gi, "$1" + mask + "@")
    .replace(credential, mask)
    .replace(assignment, (whole, prefix: string, raw: string) => {
      const quote = /^["']/.test(raw) ? raw[0] : ""
      const value = quote ? raw.slice(1, -1) : raw
      if (placeholder.test(value)) return whole
      return prefix + quote + mask + quote
    })
}

// Voice and persona context wrapped by the original client is for the model only.
export function withoutAppNotes(text: string) {
  return text.replace(/<dsh-note>[\s\S]*?<\/dsh-note>\n?/g, "")
}
