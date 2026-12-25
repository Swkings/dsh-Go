// The bundled stage may finish before the parent transfers the port.
// Keep only readiness, never model probes, asset paths or exception text.
(() => {
  let channel
  let status
  window.DshCompanion = {
    postMessage(raw) {
      const { type, id, zone, kind } = JSON.parse(raw)
      if (type === "ready" || type === "error") {
        status = { type }
        channel?.postMessage(status)
      } else if (type === "touch") channel?.postMessage({ type, zone, kind })
      else if (type === "object") channel?.postMessage({ type, id })
    },
  }
  // A missing framework can fail before stage.js enters its boot handler.
  window.addEventListener("error", event => {
    if (!status && (event.target === window || event.target?.tagName === "SCRIPT")) {
      status = { type: "error" }
      channel?.postMessage(status)
    }
  }, true)
  const commands = new Set(["pause", "resume", "quiet", "mood", "say", "emotion", "vitals", "activity"])
  window.addEventListener("message", event => {
    if (channel || event.source !== parent || event.data !== "dsh:live2d" || event.ports.length !== 1) return
    channel = event.ports[0]
    channel.onmessage = ({ data }) => {
      if (commands.has(data?.type)) window.stage?.command(data)
    }
    if (status) channel.postMessage(status)
  })
  window.addEventListener("pagehide", () => channel?.close(), { once: true })
})()
