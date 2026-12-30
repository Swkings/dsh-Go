export function canRecord() {
  return (
    typeof navigator.mediaDevices?.getUserMedia === "function" &&
    typeof MediaRecorder !== "undefined" &&
    typeof AudioContext !== "undefined"
  )
}

export function base64Audio(wav: Uint8Array) {
  const parts: string[] = []
  for (let i = 0; i < wav.length; i += 0x6000) {
    parts.push(String.fromCharCode(...wav.subarray(i, i + 0x6000)))
  }
  return btoa(parts.join(""))
}

// Browser recorder containers vary by WebView. Decode locally, downmix and
// retain only samples. Neither file metadata nor an input path leaves the UI.
export function toWave(
  audio: Pick<AudioBuffer, "sampleRate" | "length" | "numberOfChannels" | "getChannelData">,
  seconds: number,
) {
  if (audio.sampleRate !== 16000 || audio.length < 4800) throw new Error("speech/invalid-audio")
  if (audio.length > seconds * 16000) throw new Error("speech/too-large")
  const wav = new Uint8Array(44 + audio.length * 2)
  const header = new DataView(wav.buffer)
  const bytes = new TextEncoder()
  wav.set(bytes.encode("RIFF"), 0)
  header.setUint32(4, wav.length - 8, true)
  wav.set(bytes.encode("WAVEfmt "), 8)
  header.setUint32(16, 16, true)
  header.setUint16(20, 1, true)
  header.setUint16(22, 1, true)
  header.setUint32(24, 16000, true)
  header.setUint32(28, 32000, true)
  header.setUint16(32, 2, true)
  header.setUint16(34, 16, true)
  wav.set(bytes.encode("data"), 36)
  header.setUint32(40, wav.length - 44, true)
  const channels = Array.from({ length: audio.numberOfChannels }, (_, i) => audio.getChannelData(i))
  for (let i = 0; i < audio.length; i++) {
    let sample = 0
    for (const channel of channels) sample += channel[i]
    sample = Math.max(-1, Math.min(1, sample / channels.length))
    header.setInt16(44 + i * 2, Math.round(sample * (sample < 0 ? 32768 : 32767)), true)
  }
  return wav
}

export async function readWave(file: File, seconds: number) {
  if (file.size > seconds * 32000 + 44) throw new Error("speech/too-large")
  if (file.size < 44 + 9600) throw new Error("speech/invalid-audio")
  const bytes = new Uint8Array(await file.arrayBuffer())
  // Go performs the full structural check before forwarding anything.
  if (new DataView(bytes.buffer).getUint32(24, true) !== 16000 || bytes.length % 2 !== 0)
    throw new Error("speech/invalid-audio")
  return bytes
}

// User activation is required here. A cancelled permission prompt may resolve
// after the draft has changed; release that stream without starting a recorder.
export async function record(
  seconds: number,
  signal: AbortSignal,
  started: (stop: () => void) => void,
): Promise<Uint8Array> {
  signal.throwIfAborted()
  const stream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1 }, video: false })
  const tracks = stream.getTracks()
  const release = () => tracks.forEach(track => track.stop())
  let recording: Blob
  try {
    signal.throwIfAborted()
    if (document.hidden) throw new Error("speech/interrupted")
    const recorder = new MediaRecorder(stream)
    const chunks: Blob[] = []
    recording = await new Promise<Blob>((resolve, reject) => {
      const stop = () => {
        if (recorder.state === "recording") recorder.stop()
      }
      const interrupted = () => reject(new Error("speech/interrupted"))
      signal.addEventListener("abort", interrupted, { once: true })
      for (const track of tracks) track.addEventListener("ended", interrupted, { once: true })
      recorder.onerror = interrupted
      recorder.ondataavailable = event => {
        if (event.data.size) chunks.push(event.data)
      }
      recorder.onstop = () => resolve(new Blob(chunks, { type: recorder.mimeType }))
      recorder.start()
      started(stop)
    })
  } finally {
    release()
  }
  signal.throwIfAborted()
  if (!recording.size) throw new Error("speech/invalid-audio")
  const context = new AudioContext({ sampleRate: 16000 })
  try {
    const decoded = await context.decodeAudioData(await recording.arrayBuffer())
    signal.throwIfAborted()
    return toWave(decoded, seconds)
  } finally {
    await context.close()
  }
}
