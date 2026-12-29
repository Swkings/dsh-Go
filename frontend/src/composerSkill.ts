// A skill is recognized by the Host only as a complete, whitespace-delimited word.
export function skillPosition(text: string, name: string) {
  const token = "/" + name
  for (let at = text.indexOf(token); at >= 0; at = text.indexOf(token, at + token.length)) {
    const end = at + token.length
    if ((!at || /\s/.test(text[at - 1])) && (end === text.length || /\s/.test(text[end]))) return at
  }
  return -1
}

export function insertSkillToken(input: HTMLTextAreaElement, name: string) {
  const text = input.value
  const found = skillPosition(text, name)
  const at = found < 0 ? input.selectionEnd : found
  let end = at + name.length + 1
  if (found < 0) {
    const token = (at && !/\s/.test(text[at - 1]) ? " /" : "/") + name
    input.value = text.slice(0, at) + token + (/\s/.test(text.charAt(at)) ? "" : " ") + text.slice(at)
    end = at + token.length
  }
  if (/\s/.test(input.value.charAt(end))) end++
  input.setSelectionRange(end, end)
  if (found < 0) input.dispatchEvent(new Event("input"))
}
