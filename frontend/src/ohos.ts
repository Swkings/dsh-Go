import { CancellablePromise, type CancellablePromiseWithResolvers } from "@wailsio/runtime/cancellable"
export { CancellablePromise }
// The public runtime entry bootstraps a desktop transport on import. Only use
// the upstream value creators and cancellable promises in a rawfile WebView.
import * as Create from "../node_modules/@wailsio/runtime/dist/create.js"

export { Create }

declare global {
  interface Window {
    dshBridge?: { send(raw: string): boolean }
    dshReceive(raw: string): void
  }
}

type Listener = (event: { name: string; data: unknown }) => void
const listeners = new Map<string, Set<Listener>>()
const requests = new Map<string, CancellablePromiseWithResolvers<unknown>>()
let retired = false

function send(frame: object) {
  if (retired) return false
  try {
    return window.dshBridge?.send(JSON.stringify(frame)) === true
  } catch {
    // A platform exception can contain the original parameters.
    return false
  }
}

export const Call = {
  ByID(method: number, ...args: unknown[]) {
    const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, "0")).join(
      "",
    )
    const call = CancellablePromise.withResolvers<unknown>()
    requests.set(id, call)
    call.oncancelled = () => {
      if (requests.delete(id)) send({ cancel: id })
    }
    if (!send({ id, method, args }) && requests.delete(id)) call.reject(new Error("ohos/bridge-unavailable"))
    return call.promise
  },
}

export const Events = {
  On(name: string, listener: Listener) {
    const group = listeners.get(name) ?? new Set<Listener>()
    group.add(listener)
    listeners.set(name, group)
    return () => {
      if (group.delete(listener) && !group.size) listeners.delete(name)
    }
  },
}

export const System = { IsMobile: () => true }

window.dshReceive = raw => {
  if (retired) return
  let frame
  try {
    frame = JSON.parse(raw)
  } catch {
    return
  }
  if (!frame || typeof frame !== "object") return
  if (!("id" in frame) && frame.error === "ohos/bridge-unavailable") {
    retired = true
    for (const call of requests.values()) call.reject(new Error(frame.error))
    requests.clear()
    listeners.clear()
    window.dispatchEvent(new Event("dsh:ohos-unavailable"))
    return
  }
  if (typeof frame.event === "string" && !("id" in frame)) {
    const group = listeners.get(frame.event)
    if (group) for (const notify of [...group]) notify({ name: frame.event, data: frame.data })
    return
  }
  const call = requests.get(frame.id)
  if (!call) return
  requests.delete(frame.id)
  if (typeof frame.error === "string") call.reject(new Error(frame.error))
  else if ("result" in frame) call.resolve(frame.result)
  else call.reject(new Error("ohos/invalid-response"))
}

window.addEventListener("pagehide", () => {
  for (const call of requests.values()) void call.promise.cancel()
})
