// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import { showDirector } from "./tavernDirector"
import { showEvents } from "./tavernEvents"

const service = vi.hoisted(() => ({ TavernDirector: vi.fn(), TavernSetDirectorPackStateEvents: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const events = {
  card: true,
  pack: true,
  valid: true,
  executable: true,
  handlers: 3,
  consumed: 4,
  fired: 1,
  pending: 2,
  notices: ["Arrival", "Docked"],
  unlocks: ["Port", "Map"],
  effects: [{ type: "prompt", text: "private-prompt" }],
}
const stateIssue = "director_pack_state_disabled"
const promptIssue = "director_pack_prompts_disabled"
const texts = (panel: HTMLElement, selector: string) =>
  Array.from(panel.querySelectorAll(selector), el => el.textContent)

it("keeps card events and their pending prompts visible after revoking both pack grants", async ({
  onTestFinished,
}) => {
  const active = {
    enabled: true,
    every: 3,
    running: false,
    updatedAt: 1,
    stale: false,
    events,
    packStateEventsAvailable: true,
    packStateEventsEnabled: true,
    packStateEventsRegistry: "private-state",
    packPromptsAvailable: true,
    packPromptsEnabled: true,
    packPromptsRegistry: "private-prompts",
  }
  service.TavernDirector.mockResolvedValue(active)
  service.TavernSetDirectorPackStateEvents.mockResolvedValue({
    ...active,
    stale: true,
    packStateEventsEnabled: false,
    packPromptsAvailable: false,
    packPromptsEnabled: false,
    events: { ...events, handlers: 1, pending: 1, issues: [stateIssue] },
  })
  const dialog = document.createElement("dialog")
  document.body.append(dialog)
  onTestFinished(() => dialog.remove())
  dialog.showModal = () => {
    dialog.open = true
  }
  const saved = vi.fn(async () => {})
  showDirector(
    dialog,
    "host",
    "room",
    { endpoint: "", model: "", key: "" },
    document.createElement("textarea"),
    saved,
  )
  const panel = dialog.querySelector<HTMLElement>(".tavern-events")!
  await vi.waitFor(() => expect(panel.textContent).toContain("角色卡与玩法包事件 · 当前分支"))
  expect(panel.textContent).toContain("计数为双方合计")
  expect(texts(panel, "dd")).toEqual(["3", "4", "1", "2"])
  expect(texts(panel, "li")).toEqual(["Arrival", "Docked", "Port", "Map"])
  const scope = dialog.querySelector<HTMLElement>(".tavern-pack-grant-scope")!
  expect(scope.hidden).toBe(false)
  expect(scope.textContent).toContain("已排队的角色卡提示仍可能发送给主模型")
  expect(dialog.querySelector(".tavern-pack-prompts-toggle")).not.toBeNull()
  dialog.querySelector<HTMLInputElement>(".tavern-pack-state-events-toggle")!.click()
  await vi.waitFor(() => expect(saved).toHaveBeenCalledOnce())
  expect(service.TavernSetDirectorPackStateEvents).toHaveBeenCalledWith("host", "room", false, "")
  expect(dialog.querySelector(".tavern-pack-prompts-toggle")).toBeNull()
  expect(texts(panel, "small")).toEqual(["部分可执行"])
  expect(panel.textContent).toContain("玩法包事件尚未获得状态授权")
  expect(texts(panel, "dd")).toEqual(["1", "4", "1", "1"])
  expect(dialog.innerHTML).not.toContain("private-")
})

it("distinguishes a paused pack from protected history and a runnable card with historical pack counts", () => {
  const panel = document.createElement("section")
  showEvents(panel, { ...events, issues: [stateIssue] }, true, false)
  expect(texts(panel, "small")).toEqual(["部分可执行"])
  expect(panel.textContent).toContain("玩法包事件及其提示投递暂停")
  expect(panel.textContent).toContain("修改状态的角色卡规则还需开启自动更新")
  showEvents(panel, { ...events, issues: [promptIssue] }, false, true)
  expect(texts(panel, "small")).toEqual(["自动导演已关闭"])
  showEvents(panel, { ...events, issues: [promptIssue, "director_protected"] }, true, true)
  expect(texts(panel, "small")).toEqual(["无效或受保护"])
  expect(panel.querySelector("dd, li")).toBeNull()
  showEvents(panel, events, true, false)
  expect(texts(panel, "small")).toEqual(["可执行"])
  expect(texts(panel, "dd")).toEqual(["3", "4", "1", "2"])
})

it("scopes the missing prompt permission to pack rules in every language", async () => {
  const panel = document.createElement("section")
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      showEvents(panel, { ...events, issues: [promptIssue] }, true, true)
      expect(panel.textContent).toContain(tr("角色卡与玩法包事件 · 当前分支"))
      expect(texts(panel, "small")).toEqual([tr("部分可执行")])
      expect(panel.textContent).toContain(
        tr("含提示的玩法包规则需要单独授权。授权前整条规则暂停，角色卡提示不受影响。"),
      )
      if (code !== "zh") expect(panel.textContent).not.toMatch(/角色卡|玩法包|部分可执行/)
    }
  } finally {
    await applyLanguage("zh")
  }
})
