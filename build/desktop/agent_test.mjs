// TestWebView starts the real Agent Host in a private HOME. Only the
// backend is synthetic. No vendor discovery, CLI, account or model is used.
import { appendFileSync } from "node:fs"
import { join } from "node:path"
import { startAgentHost } from "../../runtime/agent-host/lib/server.js"

const cwd = process.cwd()
if (cwd !== process.env.HOME || cwd !== process.env.PATH) throw new Error("isolated test HOME required")
let previewed = false
const codexBackend = {
  id: "codex",
  descriptor: { label: "Fixture" },
  detect: async () => ({ installed: true }),
  catalog: {
    list: async () => [{ id: "saved", title: { text: "Saved local session" }, cwd }],
    async preview(id) {
      if (id !== "saved") return
      previewed = true
      return {
        events: [
          { type: "assistant.message", blocks: [
            { type: "reasoning", text: "excluded detail" },
            { type: "text", text: "Preview local history" },
          ] },
          { type: "tool.result", text: "excluded detail" },
        ],
      }
    },
  },
  async open(target) {
    if (!previewed || target.kind !== "resume" || target.sessionId !== "saved" || target.cwd !== cwd)
      throw new Error("expected a preview before resume")
    let emit
    return {
      ref: { backendId: "codex", sessionId: "saved" },
      cwd,
      status: "idle",
      capabilities: {
        images: {
          limits: {
            mediaTypes: ["image/png", "image/jpeg"],
            maxImageBytes: 2097152,
            maxMessageImageBytes: 2097152,
            maxImagesPerMessage: 1,
            maxImageDimension: 1600,
            maxImagePixels: 4000000,
          },
        },
      },
      history: async () => [],
      subscribe(listener) {
        emit = listener
        return () => { emit = undefined }
      },
      async submit(input, placement) {
        appendFileSync(join(cwd, "deliveries"), JSON.stringify({ ...input, placement }) + "\n")
        emit([{ type: "user.message", id: input.clientMessageId, text: input.text }])
        return { accepted: true }
      },
      async dispose() {},
    }
  },
}
const claudeBackend = { id: "claude", descriptor: { label: "Unavailable" }, detect: async () => ({ installed: false }) }
await startAgentHost({
  hub: { load: async () => ({ codexBackend, claudeBackend, ACP_PRESETS: [] }), peers: null, mcpServers: null },
})
console.log("ready")
