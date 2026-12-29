// One no-op Host half and an unstarted second version, only in the
// temporary test composition. No model call, Client code or approval.
export const name = "interop-cordis"
export const inject = ["dynamicCordisRunner"]
export function apply(ctx) {
  ctx.on("agent/created", async ({ agent }) => {
    const runner = ctx.dynamicCordisRunner
    const sample = {
      sessionId: agent.id,
      name: "Clock",
      purpose: "Local fixture",
      code: { host: "return function clock() {}" },
    }
    const first = runner.define({ ...sample, plugin: { kind: "new", idPrefix: "clock" } })
    runner.define({ ...sample, name: "Next", plugin: { kind: "existing", pluginId: first.pluginId } })
    await runner.run(agent, first.pluginId, first.packageId, "run")
  })
}
