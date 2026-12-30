((input, shared) => {
  "use strict"
  const { ID, Name, Button, Buttons, MessageReceived, MessageSent, Listen, PanelButtons, Content, Messages, Variables } = input
  const parse = JSON.parse
  const stringify = JSON.stringify
  let rows = Messages || []
  function clone(value) {
    if (value === undefined || value === null || typeof value === "string" || typeof value === "boolean") return value
    if (typeof value === "number") return Number.isFinite(value) ? value || 0 : null
    return JSON.parse(JSON.stringify(value))
  }
  let result
  const pending = new Set()
  function track(task) {
    pending.add(task)
    // Keep failures for the transaction check even if the caller catches a rejection.
    task.then(() => pending.delete(task), () => {})
    return task
  }
  async function settle() {
    // Nested dispatch and asynchronous variable edits can enqueue more work.
    while (pending.size) await Promise.all(pending)
  }
  let variables = Variables || {}
  // Only the one-shot group can see another guest's pending JSON.
  function currentVariables() {
    return shared ? parse(shared("read")) ?? variables : variables
  }
  function chatOnly(options) {
    if (options?.type && options.type !== "chat") throw new TypeError()
  }
  function getVariables(options) {
    chatOnly(options)
    return clone(currentVariables())
  }
  function replaceVariables(value, options) {
    chatOnly(options)
    const next = clone(value)
    if (!next || typeof next !== "object" || Array.isArray(next)) throw new TypeError()
    if (shared) {
      const value = stringify(next)
      if (value === stringify(currentVariables())) return Promise.resolve(clone(next))
      shared("write", value)
    }
    variables = result.Variables = next
    return Promise.resolve(clone(next))
  }
  function updateVariablesWith(update, options) {
    const before = shared && stringify(currentVariables())
    const copy = getVariables(options)
    const save = next => replaceVariables(next === undefined ? copy : next, options)
    const next = update(copy)
    if (typeof next?.then !== "function") return save(next)
    return track(Promise.resolve(next).then(value => {
      // A suspended updater must not replace a sibling's intervening write.
      if (shared && stringify(currentVariables()) !== before) throw new Error()
      return save(value)
    }))
  }
  const plain = value => value !== null && typeof value === "object" && !Array.isArray(value)
  function merge(into, values, overwrite) {
    for (const key of Object.keys(values)) {
      const present = Object.hasOwn(into, key)
      const value = values[key]
      if (present && plain(into[key]) && plain(value)) merge(into[key], value, overwrite)
      else if (overwrite || !present) {
        // Variable names, including __proto__, are always literal JSON keys.
        Object.defineProperty(into, key, { value: clone(value), enumerable: true, writable: true, configurable: true })
      }
    }
    return into
  }
  async function mergeVariables(values, options, overwrite) {
    return replaceVariables(merge(getVariables(options), values || {}, overwrite), options)
  }
  const insertVariables = (values, options) => track(mergeVariables(values, options, false))
  const insertOrAssignVariables = (values, options) => track(mergeVariables(values, options, true))
  async function removeVariable(path, options) {
    const copy = getVariables(options)
    const keys = Array.from(String(path).matchAll(/[^.[\]]+|\[(\d+)\]/g), m => m[1] === undefined ? m[0] : Number(m[1]))
    if (!keys.length) throw new TypeError()
    let at = copy
    for (const [i, key] of keys.entries()) {
      if (at === null || typeof at !== "object" || !Object.hasOwn(at, key)) {
        return { variables: copy, delete_occurred: false }
      }
      if (i < keys.length - 1) at = at[key]
      else if (Array.isArray(at) && typeof key === "number") at.splice(key, 1)
      else delete at[key]
    }
    return { variables: await replaceVariables(copy, options), delete_occurred: true }
  }
  const deleteVariable = (path, options) => track(removeVariable(path, options))

  const getLastMessageId = () => rows.length - 1
  const floor = n => Number(n) < 0 ? rows.length + Number(n) : Number(n)
  function getChatMessages(range, options = {}) {
    const text = String(range).trim().replaceAll("{{lastMessageId}}", String(getLastMessageId()))
    const m = /^(-?\d+)(?:\s*-\s*(-?\d+))?$/.exec(text)
    if (!m) throw new RangeError()
    const out = []
    const end = Math.min(getLastMessageId(), floor(m[2] ?? m[1]))
    for (let id = Math.max(0, floor(m[1])); id <= end; id++) {
      const row = rows[id]
      if (options.role && options.role !== "all" && row.role !== options.role) continue
      if (options.hide_state === "hidden") continue
      const message = { ...row, message_id: id, is_hidden: false, data: {}, extra: {} }
      // Like a read-only island, this snapshot knows only the selected text.
      if (options.include_swipes) {
        message.swipe_id = 0
        message.swipes = [row.message]
        message.swipes_data = [{}]
        message.swipes_info = [{}]
      }
      out.push(message)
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

  // Only the receipt can show notices. Keep their handles private to this
  // run until the host knows which messages have nonempty, inert text.
  const notices = new Map()
  let toastID = 0
  const toast = Level => (message, title) => {
    const Message = String(message ?? "")
    const Title = String(title ?? "")
    notices.set(++toastID, { Level, Message, Title })
    return { dshToast: toastID }
  }
  function clearToast(shown) {
    if (shown == null) notices.clear()
    else {
      const notice = notices.get(shown.dshToast)
      if (notice) notice.Cleared = true
    }
  }
  const toastr = {
    options: {}, info: toast("info"), success: toast("success"), warning: toast("warning"), error: toast("error"),
    clear: clearToast, remove: clearToast, subscribe() {},
  }

  const ready = []
  function $(fn) {
    if (typeof fn !== "function") throw new TypeError()
    ready.push(fn)
  }
  // Native names and buttons are always owned by this script.
  const handlers = new Map()
  function getScriptButtons(id) {
    if (id != null && String(id) !== ID) throw new Error()
    return clone(Buttons || [])
  }
  const getButtonEvent = name => "dsh_button__" + ID + "__" + name
  function eventKey(name) {
    const text = String(name)
    if (text.startsWith("dsh_button__")) return text
    const key = text.toUpperCase()
    return key === "CHAT_ID_CHANGED" ? "CHAT_CHANGED" : key
  }
  function remove(key, matches) {
    const group = handlers.get(key)
    if (group) handlers.set(key, group.filter(h => !matches(h)))
  }
  function listen(name, fn, once, position) {
    if (typeof fn !== "function") throw new TypeError()
    const key = eventKey(name)
    if (events?.custom(key)) {
      const id = events.listen(key, fn, once, position, async (ticket, json) => {
        try {
          const args = parse(json)
          if (!Array.isArray(args)) throw new TypeError()
          await fn.apply(null, args)
        } catch {
          events.finish(ticket, false)
          return
        }
        events.finish(ticket, true)
      })
      return { stop: () => events.stop(key, id) }
    }
    const group = handlers.get(key) || []
    const i = group.findIndex(h => h.fn === fn)
    const entry = i < 0 ? { fn, once } : group[i]
    if (i < 0 || position) {
      if (i >= 0) group.splice(i, 1)
      if (shared) entry.rank = shared.rank(position === "first")
      if (position === "first") group.unshift(entry)
      else group.push(entry)
      handlers.set(key, group)
    }
    // A handle that expired cannot stop a later registration of the same fn.
    return { stop: () => remove(key, h => h === entry) }
  }
  const eventOn = (name, fn) => listen(name, fn, false)
  const eventOnce = (name, fn) => listen(name, fn, true)
  const eventMakeFirst = (name, fn) => listen(name, fn, false, "first")
  const eventMakeLast = (name, fn) => listen(name, fn, false, "last")
  const eventOnButton = (name, fn) => eventOn(getButtonEvent(name), fn)
  function eventRemoveListener(name, fn) {
    const key = eventKey(name)
    if (typeof fn === "function") events?.clear(key, fn)
    remove(key, h => h.fn === fn)
  }
  function eventClearEvent(name) {
    const key = eventKey(name)
    events?.clear(key)
    handlers.delete(key)
  }
  function eventClearListener(fn) {
    if (typeof fn === "function") events?.clear(undefined, fn)
    for (const key of handlers.keys()) remove(key, h => h.fn === fn)
  }
  function eventClearAll() { events?.clear(); handlers.clear() }
  const invoke = async (fn, args) => fn.apply(null, args)
  function fire(key, group, args) {
    // Retire one-shot listeners before re-entry. Start all peers in order
    // before awaiting any one of them: a later handler can release an earlier one.
    handlers.set(key, group.filter(h => !h.once))
    return Promise.all(group.map(h => invoke(h.fn, args))).then(() => {})
  }
  function eventEmit(name, ...args) {
    const key = eventKey(name)
    if (key.startsWith("dsh_button__")) throw new TypeError()
    if (events?.custom(key)) {
      return track(new Promise((resolve, reject) => {
        events.emit(key, stringify(args), ok => ok ? resolve() : reject(new Error()))
      }))
    }
    return track(fire(key, handlers.get(key) || [], args))
  }
  function eventEmitAndWait(name, ...args) { eventEmit(name, ...args) }
  const tavern_events = {}
  for (const key of [
    "MESSAGE_SENT", "MESSAGE_RECEIVED", "MESSAGE_EDITED", "MESSAGE_UPDATED", "MESSAGE_SWIPED", "MESSAGE_DELETED",
    "GENERATION_STARTED", "GENERATION_AFTER_COMMANDS", "GENERATION_STOPPED", "GENERATION_ENDED", "CHAT_CHANGED",
    "SETTINGS_UPDATED", "OAI_PRESET_CHANGED_AFTER",
  ]) tavern_events[key] = key
  const events = shared?.connect?.(stringify(Object.keys(tavern_events)))
  let snapshot = input
  const getCurrentCharacterName = () => snapshot.CharacterName || null
  const getCurrentPersonaName = () => snapshot.PersonaName || null
  const getCurrentChatId = () => snapshot.ChatID
  const SillyTavern = {
    getContext: () => SillyTavern, getCurrentChatId,
    get chatId() { return getCurrentChatId() },
    get name1() {
      const persona = getCurrentPersonaName()
      if (persona) return persona
      for (let i = rows.length - 1; i >= 0; i--) {
        if (rows[i].role === "user" && rows[i].name) return rows[i].name
      }
      return "User"
    },
    get name2() { return getCurrentCharacterName() || undefined },
    eventTypes: tavern_events, event_types: tavern_events,
    variables: {
      local: { get: name => {
        const state = currentVariables()
        return Object.hasOwn(state, name) ? clone(state[name]) : undefined
      } },
    },
    get chatMetadata() { return { variables: getVariables() } },
    eventSource: {
      on: eventOn, once: eventOnce, removeListener: eventRemoveListener, off: eventRemoveListener,
      emit: eventEmit, makeFirst: eventMakeFirst, makeLast: eventMakeLast,
    },
    get chat() {
      return rows.map(row => ({
        name: row.name, mes: row.message, is_user: row.role === "user", is_system: false,
        extra: {}, swipe_id: 0, swipes: [row.message], variables: [{}],
      }))
    },
  }
  const TavernHelper = {
    getScriptId: () => ID, getScriptName: () => Name,
    // Tavern Helper's script identity string. No frame or page object.
    getIframeName: () => "TH-script--" + Name + "--" + ID, getScriptButtons,
    getButtonEvent, eventOnButton, eventOn, eventOnce, eventMakeFirst, eventMakeLast,
    eventRemoveListener, eventClearEvent, eventClearListener, eventClearAll, eventEmit, eventEmitAndWait, tavern_events,
    getChatMessages, getLastMessageId, getContext: SillyTavern.getContext,
    getCurrentCharacterName, getCurrentPersonaName,
    getVariables, replaceVariables, updateVariablesWith, insertVariables, insertOrAssignVariables, deleteVariable,
    triggerSlash, toastr,
  }
  Object.assign(globalThis, TavernHelper, { $, TavernHelper, SillyTavern, window: globalThis })
  for (const key of ["name1", "name2"]) {
    Object.defineProperty(globalThis, key, { configurable: true, get: () => SillyTavern[key] })
  }
  const AsyncFunction = (async () => {}).constructor
  function report() {
    if (notices.size) result.Toasts = [...notices.values()]
    if (Listen) result.Listening = ["MESSAGE_RECEIVED", "MESSAGE_SENT"].filter(name => handlers.get(name)?.length)
    if (PanelButtons) result.Listening = PanelButtons.filter(name => handlers.get(getButtonEvent(name))?.length)
    return stringify(result)
  }
  // Only the host holds this closure. No global dispatch hook is installed.
  const dispatch = async argument => {
    if (shared && argument !== undefined) {
      if (argument === "result") {
        await settle()
        return report()
      }
      const event = MessageSent ? "MESSAGE_SENT" : "MESSAGE_RECEIVED"
      const group = handlers.get(event)
      if (!group?.length) return '{"NoListener":true}'
      handlers.set(event, group.filter(h => !h.once))
      for (const { fn, rank } of group) {
        shared.enqueue(rank, () => { track(invoke(fn, [])) })
      }
      return "{}"
    }
    result = { Echo: [] }
    notices.clear()
    let button = argument
    let received = MessageReceived, sent = MessageSent
    if (argument === undefined) {
      await new AsyncFunction(Content)()
      for (const fn of ready) await fn()
      await settle()
      if (shared) return "{}"
      button = Button
    } else if (Listen) {
      // Only the host can advance the snapshot after a new reviewed receipt.
      snapshot = parse(argument)
      rows = snapshot.Messages || []
      variables = snapshot.Variables || {}
      received = snapshot.MessageReceived
      sent = snapshot.MessageSent
      button = ""
    }
    const event = sent ? "MESSAGE_SENT" : received ? "MESSAGE_RECEIVED" : ""
    if (event) {
      // Native callbacks have no arguments. The floor is in the visible snapshot.
      if (!handlers.get(event)?.length) return '{"NoListener":true}'
      await eventEmit(event)
      await settle()
    }
    if (button) {
      if (PanelButtons && !PanelButtons.includes(button)) throw new Error()
      const key = getButtonEvent(button)
      const group = handlers.get(key)
      if (!group?.length) throw new Error()
      await fire(key, group, [])
      await settle()
    }
    return report()
  }
  return Listen || PanelButtons || shared ? dispatch : dispatch()
})
