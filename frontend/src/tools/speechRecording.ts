import { SpeechRecording } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { requestID } from "../requestID"

export async function recordOnDevice(
  generation: string,
  seconds: number,
  signal: AbortSignal,
  started: (finish: () => void) => void,
  releaseFailed: (error: unknown) => void,
) {
  if (document.hidden) throw new Error("speech/interrupted")
  signal.throwIfAborted()
  const id = requestID()
  let pending: ReturnType<typeof SpeechRecording> | undefined
  const interrupt = () => {
    // Cancel the outstanding permission/stop call and release a capture whose
    // reply may already be queued in the WebView.
    if (pending) void pending.cancel()
    void SpeechRecording(generation, id, "cancel", 0).catch(releaseFailed)
  }
  const consumed = () => signal.removeEventListener("abort", interrupt)
  signal.addEventListener("abort", interrupt, { once: true })
  try {
    pending = SpeechRecording(generation, id, "start", seconds)
    await pending
  } catch (e) {
    consumed()
    throw e
  }
  pending = undefined
  signal.throwIfAborted()
  await new Promise<void>((resolve, reject) => {
    signal.addEventListener("abort", () => reject(signal.reason), { once: true })
    started(resolve)
  })
  signal.throwIfAborted()
  pending = SpeechRecording(generation, id, "stop", 0)
  const length = await pending
  pending = undefined
  signal.throwIfAborted()
  // Leave cancellation armed until the host consumes the clip. A host switch
  // can reject transcription before the native store receives a take request.
  return { id, length, consumed }
}
