// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { rpc, subscribe } from "../api"
import type { ToolContext } from "../shell"
import { schedules, tasks } from "./tasks"

vi.mock("../api", () => ({
  rpc: vi.fn(),
  subscribe: vi.fn(),
  api: { sessions: async () => [{ sessionId: "s", title: "Session" }] },
}))

const root = document.createElement("section")
const ctx = {} as ToolContext
beforeEach(() => document.body.append(root))
afterEach(() => {
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

function click(label: string) {
  const button = [...root.querySelectorAll("button")].find(b => b.textContent === label)
  if (!button) throw new Error("button unavailable: " + label)
  button.click()
}

test("a goal update addresses exactly the displayed revision, leaving the job alive on unmount", async () => {
  const stop = vi.fn()
  vi.mocked(subscribe).mockReturnValue(stop)
  const goal = {
    id: "g",
    revision: 7,
    objective: "read",
    phase: "active",
    activation: "armed",
    roundsStarted: 0,
    maxGoalRounds: 2,
  }
  vi.mocked(rpc)
    .mockResolvedValueOnce(goal)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...goal, phase: "paused" })
  const dispose = tasks.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("暂停"))
  click("暂停")
  await vi.waitFor(() => expect(root.textContent).toContain("继续"))
  expect(rpc).toHaveBeenCalledWith("goals/pause", { agentId: "s", ref: { id: "g", revision: 7 } })
  if (dispose) dispose()
  expect(stop).toHaveBeenCalledTimes(1)
  expect(rpc).not.toHaveBeenCalledWith("job/kill", expect.anything())
})

test("schedule edit uses the catalog revision and renders only the reloaded state", async () => {
  const task = {
    id: "t",
    title: "Daily",
    prompt: "status",
    kind: "every",
    everySeconds: 600,
    scheduledAt: "2027-04-01T12:00:00Z",
    target: { kind: "new" },
    status: "active",
    updatedAt: "rev",
  }
  vi.mocked(rpc)
    .mockResolvedValueOnce([task])
    .mockResolvedValueOnce({ id: "t" })
    .mockResolvedValueOnce([{ ...task, status: "paused" }])
  schedules.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("Daily"))
  click("暂停")
  await vi.waitFor(() => expect(root.textContent).toContain("恢复"))
  expect(rpc).toHaveBeenNthCalledWith(2, "schedule/edit", {
    request: { id: "t", action: "update", expectedUpdatedAt: "rev", patch: { active: false } },
  })
  expect(rpc).toHaveBeenLastCalledWith("schedule/catalog")
})
