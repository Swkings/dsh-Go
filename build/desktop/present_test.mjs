// Use the original tool events on a real turn, with the new session’s own
// call sequence. The isolated Host has no model or weather service.
import { readFileSync } from "node:fs"

const weather = new URL("../../app/test/plugins/view/fixtures/live_tool_card.jsonl", import.meta.url)
const events = readFileSync(weather, "utf8").trim().split("\n").map(JSON.parse)
const call = events.find((e) => e.seq === 16)
const result = events.find((e) => e.seq === 19)

export const name = "webview-present"
export function apply(ctx) {
  ctx.on("session/event", (session, event) => {
    if (event.type !== "turn/start" || !session.header.cwd) return
    queueMicrotask(() => {
      const { turn } = event.data
      if (turn === 1) {
        const { seq } = session.append(call.type, { ...call.data, turn })
        session.append(result.type, { ...result.data, turn }, {
          surfaceOp: result.surfaceOp,
          sourceEventSeqs: [seq],
        })
      }
      session.append("deliverables/presented", {
        turn,
        callId: "webview-file",
        files: [{ path: "webview.txt" }],
      })
    })
  })
}
