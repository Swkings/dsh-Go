(async input => {
  "use strict"
  const { ID, Name, Button, Content, Messages, Variables } = input
  const rows = Messages || []
  const clone = value => JSON.parse(JSON.stringify(value))
  const result = { Echo: [] }
  let variables = Variables || {}
  function chatOnly(options) {
    if (options?.type && options.type !== "chat") throw new TypeError()
  }
  function getVariables(options) {
    chatOnly(options)
    return clone(variables)
  }
  function replaceVariables(value, options) {
    chatOnly(options)
    const next = clone(value)
    if (!next || typeof next !== "object" || Array.isArray(next)) throw new TypeError()
    variables = result.Variables = next
    return Promise.resolve(clone(next))
  }
  function updateVariablesWith(update, options) {
    const copy = getVariables(options)
    const save = next => replaceVariables(next === undefined ? copy : next, options)
    const next = update(copy)
    return typeof next?.then === "function" ? next.then(save) : save(next)
  }

  const getLastMessageId = () => rows.length - 1
  const floor = n => Number(n) < 0 ? rows.length + Number(n) : Number(n)
  function getChatMessages(range, options = {}) {
    const text = String(range).trim().replaceAll("{{lastMessageId}}", String(getLastMessageId()))
    const m = /^(-?\d+)(?:\s*-\s*(-?\d+))?$/.exec(text)
    if (!m || options.include_swipes) throw new RangeError()
    const out = []
    const end = Math.min(getLastMessageId(), floor(m[2] ?? m[1]))
    for (let id = Math.max(0, floor(m[1])); id <= end; id++) {
      const row = rows[id]
      if (options.role && options.role !== "all" && row.role !== options.role) continue
      if (options.hide_state !== "hidden") {
        out.push({ ...row, message_id: id, is_hidden: false, data: {}, extra: {} })
      }
    }
    return out
  }
  function triggerSlash(command) {
    const match = /^\/(echo|setinput)(?:\s+([\s\S]*))?$/.exec(String(command).trim())
    if (!match) throw new TypeError()
    const text = match[2] || ""
    if (match[1] === "setinput") result.Input = text
    else if (text) result.Echo.push(text)
    return Promise.resolve(text)
  }

  const ready = []
  function $(fn) {
    if (typeof fn !== "function") throw new TypeError()
    ready.push(fn)
  }
  const handlers = new Map()
  const getButtonEvent = name => "dsh_button__" + ID + "__" + name
  function eventOn(name, fn) {
    if (typeof fn !== "function") throw new TypeError()
    if (!handlers.has(name)) handlers.set(name, new Set())
    const group = handlers.get(name)
    group.add(fn)
    return { stop: () => group.delete(fn) }
  }
  const eventOnButton = (name, fn) => eventOn(getButtonEvent(name), fn)
  const SillyTavern = {
    getContext: () => SillyTavern,
    get chat() {
      return rows.map(row => ({ name: row.name, mes: row.message, is_user: row.role === "user", is_system: false }))
    },
  }
  const TavernHelper = {
    getScriptId: () => ID, getScriptName: () => Name,
    getButtonEvent, eventOnButton, eventOn, eventOnce: eventOn,
    getChatMessages, getLastMessageId, getContext: SillyTavern.getContext,
    getVariables, replaceVariables, updateVariablesWith, triggerSlash,
  }
  Object.assign(globalThis, TavernHelper, { $, TavernHelper, SillyTavern, window: globalThis })
  const AsyncFunction = (async () => {}).constructor
  await new AsyncFunction(Content)()
  for (const fn of ready) await fn()
  if (Button) {
    const group = handlers.get(getButtonEvent(Button))
    if (!group?.size) throw new Error()
    for (const fn of [...group]) await fn()
  }
  return JSON.stringify(result)
})
