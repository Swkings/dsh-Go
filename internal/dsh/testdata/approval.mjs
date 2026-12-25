// Keep the real agent, audit log and approval service, but end the turn
// before a provider or a tool can run.
export const name = "interop-approval"
export const inject = ["approval"]
export function apply(ctx) {
  ctx.on("agent/pre-step", async ({ agent, signal }) => {
    await ctx.approval.request({ agent, signal, toolName: "interop", callId: "check-1" })
    return { kind: "reject" }
  })
}
