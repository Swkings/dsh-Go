import { api } from "../api"
import { requestID } from "../requestID"
import type { CallBridge } from "./voiceBackground"

// The UI owns consent and message delivery. A native channel may capture only
// for this call and has to acknowledge the interval again before each send.
export function nativeAudio(generation: string, signal: AbortSignal, interrupted: () => void) {
  const ios = api.callPlatform === "ios"
  let pending = Promise.resolve()
  const bridge: CallBridge = {
    id: ios ? requestID().replaceAll("-", "") : undefined,
    onmessage: null,
    postMessage(message) {
      if (!ios) {
        if (!window.dshBridge?.send("voice:" + message)) throw new Error("speech/interrupted")
        return
      }
      // Concurrent Wails calls can otherwise deliver a late listen after idle.
      pending = pending
        .then(async () => {
          if (!signal.aborted || message.startsWith("stop:")) await api.callAudio(generation, message)
        })
        .catch(() => {
          if (!signal.aborted) interrupted()
        })
    },
  }
  const off = api.onCallAudio(data => bridge.onmessage?.(new MessageEvent("message", { data })))
  signal.addEventListener("abort", off, { once: true })
  if (!ios) window.addEventListener("dsh:ohos-unavailable", interrupted, { signal })
  return bridge
}
