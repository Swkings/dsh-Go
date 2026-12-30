import { api } from "../api"

// A confirmed stop belongs to the connection. Reopening or translating the
// engine page joins the same native request, including its final status check.
export class MobileStop {
  private result?: ReturnType<typeof api.mobileEngine>
  pending = ""

  constructor(
    private readonly current: () => boolean,
    private readonly disconnect: () => Promise<void>,
  ) {}

  request(command: string) {
    if (this.result) return this.result
    if (command !== "stop" && !command.startsWith("restart:")) return api.mobileEngine(command)
    this.pending = command
    this.result = this.finish(command).finally(() => {
      this.result = undefined
      this.pending = ""
    })
    return this.result
  }

  private async finish(command: string) {
    let state = await api.mobileEngine(command)
    if (command === "stop") {
      while (this.current() && state.phase === "stopping") {
        await new Promise(resolve => window.setTimeout(resolve, 700))
        if (!this.current()) return state
        state = await api.mobileEngine("status")
      }
      // HarmonyOS retires its embedded host until the application restarts.
      if (state.phase !== "restart" && (state.phase !== "idle" || state.error)) return state
    } else if (state.phase !== "stopping" || state.error) return state
    if (this.current()) await this.disconnect()
    return state
  }
}
