// The broker lives outside the script globals. It compares function identities
// but never calls a user's handler itself. Even promise continuations and
// exceptions must stay in the realm that created them.
((variables) => {
  const subscriptions = new Map()
  const deliveries = new Map()
  let serial = 0, failed = false
  function channel(action, value) {
    if (action === "result" && (failed || deliveries.size)) return ""
    return variables(action, value)
  }
  channel.connect = names => {
    const owner = {}
    const local = new Set(JSON.parse(names))
    function remove(key, matches) {
      const group = subscriptions.get(key)
      if (group) subscriptions.set(key, group.filter(h => h.owner !== owner || !matches(h)))
    }
    return {
      custom(key) {
        if (typeof key !== "string") return false
        const name = key.toUpperCase()
        return !local.has(name) && name !== "CHAT_ID_CHANGED" && !/^(DSH_BUTTON__|JS_|MAG_)/.test(name)
      },
      listen(key, fn, once, position, invoke) {
        const group = subscriptions.get(key) || []
        const i = group.findIndex(h => h.owner === owner && h.fn === fn)
        const entry = i < 0 ? { owner, fn, once, invoke, id: ++serial } : group[i]
        if (i < 0 || position) {
          if (i >= 0) group.splice(i, 1)
          if (position === "first") group.unshift(entry)
          else group.push(entry)
          subscriptions.set(key, group)
        }
        return entry.id
      },
      stop(key, id) { remove(key, h => h.id === id) },
      clear(key, fn) {
        const matches = h => fn === undefined || h.fn === fn
        if (key !== undefined) remove(key, matches)
        else for (const name of subscriptions.keys()) remove(name, matches)
      },
      emit(key, json, complete) {
        const group = subscriptions.get(key) || []
        if (!group.length) return complete(true)
        // Consume all once subscriptions before the first reentrant emit.
        subscriptions.set(key, group.filter(h => !h.once))
        const id = ++serial
        deliveries.set(id, { left: group.length, complete, ok: true })
        for (const { invoke } of group) invoke(id, json)
      },
      finish(id, ok) {
        const batch = deliveries.get(id)
        if (!ok) {
          failed = true
          batch.ok = false
        }
        if (--batch.left === 0) {
          deliveries.delete(id)
          const { complete, ok } = batch
          complete(ok)
        }
      },
    }
  }
  return Object.assign(channel, variables)
})
