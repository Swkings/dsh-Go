// The isolated Host has no model. Supply a delivery event during its real
// turn and let the session log, WebView and workspace reader handle it.
export const name = "webview-present"
export function apply(ctx) {
  ctx.on("session/event", (session, event) => {
    if (event.type !== "turn/start" || !session.header.cwd) return
    queueMicrotask(() => session.append("deliverables/presented", {
      turn: event.data.turn,
      callId: "webview-file",
      files: [{ path: "webview.txt" }],
    }))
  })
}
