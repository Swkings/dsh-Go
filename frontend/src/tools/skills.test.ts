// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { skills } from "./extensions"
import { WorkspaceFeed } from "../workspaceFeed"
import { mountSkills } from "./skills"

const service = vi.hoisted(() => ({ ReadAgentPresets: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
const { api, subscribe } = vi.hoisted(() => ({
  api: { sessions: vi.fn(), promptConnection: vi.fn() },
  subscribe: vi.fn(),
}))
vi.mock("../api", () => ({ api, subscribe }))

const project = { workspaceId: "w", path: "/project", title: "项目一", sessionIds: ["one", "sub"] }
const skill = {
  name: "look",
  description: "<b>说明</b>",
  whenToUse: "  检查  ",
  path: "/project/.dsh/skills/look/SKILL.md",
  modelInvocable: false,
}
const useSkill = vi.fn()
const stop = vi.fn()
let root: HTMLElement
let dispose: () => void
let workspaces: WorkspaceFeed
const tick = () => new Promise(resolve => setTimeout(resolve, 0))
const current = () => subscribe.mock.lastCall!
const buttons = (node: ParentNode) => Array.from(node.querySelectorAll<HTMLButtonElement>("button"))
const button = (label: string, node: ParentNode = document) => buttons(node).find(b => b.textContent === label)!
const details = () => {
  button("详情").click()
  return document.querySelector<HTMLDialogElement>("dialog")!
}
async function mount(id = "one") {
  dispose = mountSkills(root, {
    sessionID: id,
    workspaces,
    useSkill,
    selectedWorkspace: () => ({ id: "else", label: "其他项目" }),
  })
  await tick()
}

beforeEach(() => {
  vi.resetAllMocks()
  api.sessions.mockResolvedValue([
    { sessionId: "one", title: "来源" },
    { sessionId: "sub", origin: "subagent", title: "子代理" },
  ])
  api.promptConnection.mockResolvedValue("generation")
  subscribe.mockReturnValue(stop)
  workspaces = new WorkspaceFeed(vi.fn())
  workspaces.spaces.set("w", project)
  root = document.createElement("main")
  document.body.append(root)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  dispose()
  document.body.replaceChildren()
})

it("默认监听当前会话，详情是纯文字，手动技能仅用户选择后放入指定草稿", async () => {
  await mount()
  expect(current().slice(0, 2)).toEqual(["skills", { connection: "generation", sessionId: "one" }])
  current()[2]([skill])
  expect(root.textContent).toContain("仅手动")
  const d = details()
  expect(d.textContent).toContain("适用：检查")
  expect(d.textContent).toContain(skill.path)
  expect(d.textContent).toContain(skill.description)
  expect(d.querySelector("b,a")).toBeNull()
  expect(d.textContent).toContain(project.title)
  expect(useSkill).not.toHaveBeenCalled()
  button("在对话里用", d).click()
  await tick()
  expect(useSkill).toHaveBeenCalledExactlyOnceWith("look", "one", undefined)
  expect(d.open).toBe(false)
})

it.each([
  ["/project/.dsh/skills/look/SKILL.md", "w"],
  ["/project-2/.dsh/skills/look/SKILL.md", undefined],
  ["/home/user/.dsh/skills/look/SKILL.md", undefined],
  [undefined, undefined],
])("子代理只能用于新对话，只有所属项目技能切换工作区 %s", async (path, workspace) => {
  await mount("sub")
  current()[2]([{ ...skill, path, modelInvocable: true }])
  expect(root.textContent).not.toContain("仅手动")
  const d = details()
  expect(button("在对话里用", d)).toBeUndefined()
  button("新对话里用", d).click()
  await tick()
  expect(useSkill).toHaveBeenCalledExactlyOnceWith("look", "", workspace)
})

it("更换来源、列表更新及离开页面时旧详情和订阅失效", async () => {
  await mount()
  const [, , next, fail] = current()
  next([skill])
  const first = details()
  const select = root.querySelector("select")!
  select.value = "sub"
  select.dispatchEvent(new Event("change"))
  expect(first.open).toBe(false)
  expect(stop).toHaveBeenCalledOnce()
  expect(current()[1].sessionId).toBe("sub")
  current()[2]([{ ...skill, name: "next" }])
  next([])
  fail("private")
  expect(root.textContent).toContain("/next")
  const second = details()
  current()[2]([])
  expect(second.open).toBe(false)
  expect(root.textContent).toContain("此会话没有可用技能")
  button("刷新").click()
  await tick()
  expect(current()[1].sessionId).toBe("sub")
  current()[2]([skill])
  const late = details()
  button("新对话里用", late).click()
  dispose()
  await tick()
  expect(late.open).toBe(false)
  expect(stop).toHaveBeenCalledTimes(3)
  expect(useSkill).not.toHaveBeenCalled()
})

it.each(["host", "workspace", "stream"])(
  "确认前发生变动或读取失败，旧详情不得填入或显示错误原文 %s",
  async change => {
    await mount()
    current()[2]([skill])
    const d = details()
    button("新对话里用", d).click()
    if (change === "workspace") workspaces.spaces.clear()
    if (change === "stream") current()[3]("private")
    if (change === "host") {
      d.close()
      api.promptConnection.mockResolvedValue("other")
      button("新对话里用", details()).click()
    }
    await tick()
    expect(useSkill).not.toHaveBeenCalled()
    expect(document.body.textContent).not.toContain("private")
    expect(document.body.textContent).toContain(change === "workspace" ? "目标工作区已移除" : "没能读取技能")
  },
)

it("主机切换期间迟到的会话列表不能启动新订阅，重试可正常读取", async () => {
  api.promptConnection.mockResolvedValueOnce("old")
  await mount()
  expect(subscribe).not.toHaveBeenCalled()
  expect(root.textContent).toContain("没能读取技能")
  button("刷新").click()
  await tick()
  expect(subscribe).toHaveBeenCalledOnce()
})

it("技能流失败和手动刷新均不妨碍同页 Agent 预设", async () => {
  service.ReadAgentPresets.mockResolvedValue({ presets: [{ id: "standard", name: "标准" }], writable: false })
  dispose = skills.mount(root, { sessionID: "one", workspaces } as ToolContext) as () => void
  await tick()
  expect(service.ReadAgentPresets).toHaveBeenCalledExactlyOnceWith("generation")
  current()[3]("private")
  expect(root.textContent).toContain("没能读取技能")
  expect(root.querySelector(".agent-presets")!.textContent).toContain("标准")
  button("刷新").click()
  await tick()
  current()[2]([skill])
  root.querySelector<HTMLButtonElement>(".agent-presets-refresh")!.click()
  await tick()
  expect(service.ReadAgentPresets).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain("/look")
  expect(subscribe).toHaveBeenCalledTimes(2)
})
