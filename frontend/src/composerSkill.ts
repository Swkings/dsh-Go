// ui.json snippets and skills are inserted at the end of a selection, never
// over it. An existing whole token only moves the caret.
function position(text: string, token: string) {
  for (let at = text.indexOf(token); at >= 0; at = text.indexOf(token, at + 1)) {
    const end = at + token.length
    if ((!at || /\s/.test(text[at - 1])) && (end === text.length || /\s/.test(text[end]))) return at
  }
  return -1
}

export function skillPosition(text: string, name: string) {
  return position(text, "/" + name)
}

export function insertSkillToken(input: HTMLTextAreaElement, name: string) {
  insertComposerToken(input, "/" + name)
}

export function insertComposerToken(input: HTMLTextAreaElement, token: string) {
  if (!token) return
  const text = input.value
  const found = position(text, token)
  const at = found < 0 ? input.selectionEnd : found
  let end = at + token.length
  if (found < 0) {
    const word = (at && !/\s/.test(text[at - 1]) ? " " : "") + token
    input.value = text.slice(0, at) + word + (/\s/.test(text.charAt(at)) ? "" : " ") + text.slice(at)
    end = at + word.length
  }
  if (/\s/.test(input.value.charAt(end))) end++
  input.setSelectionRange(end, end)
  if (found < 0) input.dispatchEvent(new Event("input"))
}
