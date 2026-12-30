// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernSend: vi.fn(),
  TavernChatScripts: vi.fn(),
  TavernStartScriptPanel: vi.fn(),
  TavernPressScriptPanel: vi.fn(),
  TavernCloseScriptPanel: vi.fn(async (_id: string) => {}),
  TavernRunScript: vi.fn(),
  TavernRunReplyScript: vi.fn(),
  TavernRunSentScript: vi.fn(),
  TavernSendOnly: vi.fn(),
  TavernNarrate: vi.fn(),
  TavernGlobalScripts: vi.fn(),
  TavernImportGlobalScripts: vi.fn(),
  TavernExportGlobalScripts: vi.fn(),
  TavernDeleteGlobalScript: vi.fn(),
  TavernSetGlobalScriptOrder: vi.fn(),
  TavernSetGlobalScriptEnabled: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const room = { id: "room", user: "A", messages: [], updatedAt: 1 }
const script = {
  source: "global",
  name: "<b>Sample</b>",
  content: '<img src="x">\n**literal**\n<script>1</script>',
  info: "<a>Read me</a>",
  digest: "hash-1",
  buttonsEnabled: true,
  buttons: [
    { name: "Read <i>", visible: true },
    { name: "Hidden", visible: false },
    { name: "", visible: true },
  ],
}
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const draft = () => q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
const tick = () => vi.advanceTimersByTimeAsync(0)
async function click(selector: string) {
  q(selector).click()
  await tick()
}
async function press(text: string) {
  const b = [...dialog().querySelectorAll("button")].find(b => b.textContent === text)
  expect(b, text).toBeDefined()
  b!.click()
  await tick()
}

let dispose: ReturnType<typeof tavern.mount>
async function mount(empty = false) {
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  const card = { id: "card", name: "Bird" }
  service.TavernShelf.mockResolvedValue(empty ? [] : [{ card, chats: [room] }])
  service.TavernChat.mockResolvedValue(room)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  vi.useFakeTimers()
  service.TavernChatScripts.mockResolvedValue({ scripts: [script], issues: [] })
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("reviews one source and one named event at a time, never interprets output or sends a draft", async () => {
  await mount()
  draft().value = "unfinished"
  service.TavernChatScripts.mockResolvedValue({
    scripts: [
      { ...script, source: "character", digest: "third", buttonsEnabled: false },
      { ...script, source: "preset", digest: "second", buttons: null },
      script,
    ],
    issues: [{ source: "preset", code: "missingScriptId", path: "$[1]" }],
  })
  expect(service.TavernChatScripts).not.toHaveBeenCalled()
  await click(".tavern-scripts-open")
  expect(service.TavernChatScripts).toHaveBeenCalledExactlyOnceWith("card", "room")
  expect([...dialog().querySelectorAll("h3")].map(e => e.textContent)).toEqual([
    "全局脚本",
    "当前预设",
    "当前角色",
  ])
  expect(dialog().textContent).toContain("缺少脚本标识")
  expect(dialog().textContent).not.toContain("Hidden")
  expect(dialog().querySelectorAll(".tavern-script-button")).toHaveLength(1)
  await click("[data-source=preset] .tavern-script-run")
  expect(q(".tavern-script-digest").textContent).toContain("second")
  await press("取消")
  await click(".tavern-script-button")
  expect(dialog().textContent).toContain("当前分支的可见消息")
  expect(dialog().textContent).toContain("读写局部变量")
  expect(dialog().textContent).toContain("Read <i>")
  expect(q(".tavern-script-source").textContent).toBe(script.content)
  expect(dialog().querySelector("script,img,a,i,b")).toBeNull()
  expect(service.TavernRunScript).not.toHaveBeenCalled()
  service.TavernRunScript.mockResolvedValue({
    echoes: ["<a>hello</a>", "**literal**"],
    input: "<img>\n next ",
    changed: true,
  })
  const confirm = q(".tavern-script-confirm")
  confirm.click()
  confirm.click()
  await tick()
  expect(service.TavernRunScript).toHaveBeenCalledExactlyOnceWith("card", "room", script.digest, "Read <i>")
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  expect(dialog().querySelectorAll(".tavern-script-echo")).toHaveLength(2)
  expect(dialog().textContent).toContain("**literal**")
  expect(dialog().querySelector("a,img")).toBeNull()
  expect(q(".tavern-script-input").textContent).toBe("<img>\n next ")
  expect(draft().value).toBe("unfinished")
  await press("替换现有草稿")
  expect(draft().value).toBe("<img>\n next ")
  expect(document.activeElement).toBe(draft())
  expect(service.TavernSend).not.toHaveBeenCalled()
})

it("consumes a failed review, refreshes a changed branch, and distinguishes an empty input from no input", async () => {
  await mount()
  draft().value = "private"
  service.TavernRunScript.mockRejectedValueOnce(new Error("tavern/script-stale"))
  await click(".tavern-scripts-open")
  await click(".tavern-script-run")
  await click(".tavern-script-confirm")
  expect(service.TavernRunScript).toHaveBeenCalledExactlyOnceWith("card", "room", script.digest, "")
  expect(dialog().textContent).toContain("脚本已变更")
  expect(q(".tavern-script-confirm")).toBeNull()
  service.TavernChatScripts.mockResolvedValue({ scripts: [{ ...script, digest: "revised" }] })
  await press("刷新")
  expect(service.TavernRunScript).toHaveBeenCalledOnce()
  service.TavernRunScript.mockResolvedValueOnce({ changed: true, echoes: null })
  await click(".tavern-script-run")
  await click(".tavern-script-confirm")
  expect(service.TavernRunScript).toHaveBeenLastCalledWith("card", "room", "revised", "")
  expect(q(".tavern-script-apply")).toBeNull()
  await press("返回列表")
  expect(service.TavernChatScripts).toHaveBeenCalledTimes(3)
  service.TavernRunScript.mockResolvedValueOnce({ changed: false, input: "", echoes: [] })
  await click(".tavern-script-run")
  await click(".tavern-script-confirm")
  expect(draft().value).toBe("private")
  await press("清空草稿")
  expect(draft().value).toBe("")
  expect(service.TavernSend).not.toHaveBeenCalled()
})

it("keeps late results out of another dialog and masks secrets in the source, outputs and draft", async () => {
  await mount()
  const text = 'password="sample-only"'
  const masked = 'password="••••••"'
  service.TavernChatScripts.mockResolvedValue({ scripts: [{ ...script, content: text, info: text }] })
  let finish!: (result: unknown) => void
  service.TavernRunScript.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await click(".tavern-scripts-open")
  expect(dialog().textContent).toContain(masked)
  await click(".tavern-script-run")
  expect(q(".tavern-script-source").textContent).toBe(masked)
  expect(dialog().textContent).toContain("确认后将运行原始脚本")
  await click(".tavern-script-confirm")
  dialog().close()
  await click(".tavern-scripts-open")
  finish({ input: "late", echoes: ["late"] })
  await tick()
  expect(q(".tavern-script-result")).toBeNull()
  expect(draft().value).toBe("")
  service.TavernRunScript.mockResolvedValueOnce({ echoes: [text], input: text, changed: false })
  await click(".tavern-script-run")
  await click(".tavern-script-confirm")
  expect(q(".tavern-script-echo").textContent).toBe(masked)
  await press("填入草稿")
  expect(draft().value).toBe(masked)
})

async function sendWithReply() {
  await mount()
  service.TavernSend.mockResolvedValueOnce({
    ...room,
    messages: [{ role: "assistant", content: '<i>original</i> password="sample-only"' }],
    branches: [{ node: 3, choices: [], display: "display only" }],
    scriptReply: "single-review",
  })
  service.TavernChatScripts.mockResolvedValue({
    scripts: [
      { ...script, replyAvailable: true },
      { ...script, source: "character", digest: "added-later" },
    ],
  })
  q<HTMLInputElement>("input[type=url]").value = "https://example.invalid"
  q<HTMLInputElement>("[aria-label=模型名称]").value = "local"
  draft().value = "hello"
  const send = [...document.querySelectorAll("button")].find(b => b.textContent === "发送")!
  send.click()
  await tick()
  expect(service.TavernSend).toHaveBeenCalledOnce()
  expect(service.TavernChatScripts).not.toHaveBeenCalled()
  expect(service.TavernRunReplyScript).not.toHaveBeenCalled()
  await click(".tavern-scripts-open")
}

it("reviews the raw just-received reply and chosen source, consumes before dispatch and never runs a button", async () => {
  await sendWithReply()
  expect(dialog().querySelectorAll(".tavern-script-receive")).toHaveLength(1)
  await click(".tavern-script-receive")
  expect(dialog().textContent).toContain("MESSAGE_RECEIVED")
  expect(dialog().textContent).not.toContain("single-review")
  expect(dialog().textContent).not.toContain("display only")
  expect(q(".tavern-script-source").textContent).toBe(script.content)
  expect(q(".tavern-script-reply").textContent).toBe('<i>original</i> password="••••••"')
  expect(dialog().querySelector("img,i,script")).toBeNull()
  await press("取消")
  expect(service.TavernRunReplyScript).not.toHaveBeenCalled()
  await click(".tavern-script-receive")
  service.TavernRunReplyScript.mockResolvedValueOnce({
    echoes: ["processed"],
    input: "suggestion",
    changed: false,
  })
  const confirm = q(".tavern-script-confirm")
  confirm.click()
  confirm.click()
  await tick()
  expect(service.TavernRunReplyScript).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    script.digest,
    "single-review",
  )
  expect(service.TavernRunScript).not.toHaveBeenCalled()
  expect(q(".tavern-script-echo").textContent).toBe("processed")
  expect(draft().value).toBe("")
  await press("返回列表")
  expect(q(".tavern-script-receive")).toBeNull()
  dialog().close()
  await click(".tavern-scripts-open")
  expect(q(".tavern-script-receive")).toBeNull()
})

it("does not reoffer a consumed receipt after a missing listener", async () => {
  await sendWithReply()
  service.TavernRunReplyScript.mockRejectedValueOnce(new Error("tavern/script-no-listener"))
  await click(".tavern-script-receive")
  await click(".tavern-script-confirm")
  expect(dialog().textContent).toContain("未监听 MESSAGE_RECEIVED")
  await press("刷新")
  expect(q(".tavern-script-receive")).toBeNull()
  expect(service.TavernRunReplyScript).toHaveBeenCalledOnce()
  expect(service.TavernRunScript).not.toHaveBeenCalled()
})

it("does not infer reply eligibility from reopened history or script flags", async () => {
  service.TavernChat.mockResolvedValueOnce({ ...room, messages: [{ role: "assistant", content: "history" }] })
  service.TavernChatScripts.mockResolvedValue({ scripts: [{ ...script, replyAvailable: true }] })
  await mount()
  await click(".tavern-scripts-open")
  expect(q(".tavern-script-run")).not.toBeNull()
  expect(q(".tavern-script-receive")).toBeNull()
})

const first = { id: "a", name: "First", enabled: false, folder: false }
const second = { ...first, id: "b", name: "Second" }
const folder = { id: "f", name: "Folder", folder: true, enabled: true, children: [first, second] }
it("manages folders and scripts without a chat and re-reads every write without ever running an import", async () => {
  await mount(true)
  service.TavernGlobalScripts.mockResolvedValueOnce(null).mockResolvedValue([folder])
  service.TavernImportGlobalScripts.mockResolvedValueOnce(false).mockResolvedValueOnce(true)
  service.TavernExportGlobalScripts.mockResolvedValue(true)
  await click(".tavern-script-library-open")
  await click(".tavern-script-import")
  expect(service.TavernGlobalScripts).toHaveBeenCalledOnce()
  await click(".tavern-script-import")
  expect(dialog().textContent).toContain(folder.name)
  await click(".tavern-script-export-all")
  expect(service.TavernExportGlobalScripts).toHaveBeenCalledExactlyOnceWith("")
  await click(".tavern-script-folder")
  await press("导出 JSON")
  expect(service.TavernExportGlobalScripts).toHaveBeenLastCalledWith("a")
  const enabled = { ...first, enabled: true }
  service.TavernGlobalScripts.mockResolvedValue([{ ...folder, children: [enabled, second] }])
  await press("启用")
  expect(service.TavernSetGlobalScriptEnabled).toHaveBeenCalledExactlyOnceWith("a", true)
  expect(q(".tavern-script-entry").textContent).toContain("已启用")
  service.TavernGlobalScripts.mockResolvedValue([{ ...folder, children: [second, enabled] }])
  await click("dialog [aria-label=下移]")
  expect(service.TavernSetGlobalScriptOrder).toHaveBeenCalledExactlyOnceWith("f", ["b", "a"])
  expect(q(".tavern-script-entry").textContent).toContain("Second")
  await press("返回")
  await press("删除")
  expect(dialog().textContent).toContain("全部脚本")
  await press("取消")
  expect(service.TavernDeleteGlobalScript).not.toHaveBeenCalled()
  service.TavernGlobalScripts.mockResolvedValue([])
  await press("删除")
  await press("确认删除")
  expect(service.TavernDeleteGlobalScript).toHaveBeenCalledExactlyOnceWith("f")
  expect(service.TavernGlobalScripts).toHaveBeenCalledTimes(5)
  expect(dialog().textContent).not.toContain(folder.name)
  expect(service.TavernRunScript).not.toHaveBeenCalled()
})

it("retries only the read after a library write whose result could not be checked", async () => {
  await mount()
  service.TavernGlobalScripts.mockResolvedValueOnce([first, second])
    .mockRejectedValueOnce(new Error("tavern/storage"))
    .mockResolvedValueOnce([second, first])
  await click(".tavern-script-library-open")
  await click("dialog [aria-label=下移]")
  expect(dialog().textContent).toContain("无法读写")
  await press("刷新")
  expect(service.TavernSetGlobalScriptOrder).toHaveBeenCalledExactlyOnceWith("", ["b", "a"])
  expect(q(".tavern-script-entry").textContent).toContain("Second")
})

async function manualMessage(narrator: boolean, group = false) {
  await mount()
  const write = narrator ? service.TavernNarrate : service.TavernSendOnly
  write.mockResolvedValue({
    ...room,
    group: group ? { title: "Night", members: [] } : undefined,
    messages: [{ role: narrator ? "assistant" : "user", content: '<i>saved</i> password="sample-only"' }],
    branches: [{ node: 2, narrator, choices: [], display: "display only" }],
    scriptSent: "one manual review",
  })
  service.TavernChatScripts.mockResolvedValue({
    scripts: [
      { ...script, sentAvailable: true },
      { ...script, source: "preset", digest: "late", replyAvailable: true },
    ],
  })
  draft().value = "text before expansion"
  const button = [...document.querySelectorAll("button")].find(
    el => el.textContent === (narrator ? "旁白" : "只发台词"),
  )!
  button.click()
  await tick()
  if (narrator) await press("插入旁白")
  expect(write).toHaveBeenCalledOnce()
  expect(service.TavernRunSentScript).not.toHaveBeenCalled()
  await click(".tavern-scripts-open")
  expect(dialog().querySelectorAll(".tavern-script-sent")).toHaveLength(1)
  expect(q(".tavern-script-receive")).toBeNull()
  await click(".tavern-script-sent")
}

it.each([[false, false], [true, false], [false, true], [true, true]])(
  "reviews a committed manual message without sending to a model (narrator %s, group %s)",
  async (narrator, group) => {
    await manualMessage(narrator, group)
    expect(dialog().textContent).toContain("MESSAGE_SENT")
    expect(dialog().textContent).not.toContain("one manual review")
    expect(q(".tavern-script-reply").textContent).toBe('<i>saved</i> password="••••••"')
    expect(dialog().querySelector("img,i,script")).toBeNull()
    await press("取消")
    expect(service.TavernRunSentScript).not.toHaveBeenCalled()
    service.TavernRunSentScript.mockResolvedValue({ echoes: ["observed"], changed: false })
    await click(".tavern-script-sent")
    await click(".tavern-script-confirm")
    expect(q(".tavern-script-echo").textContent).toBe("observed")
    expect(service.TavernRunSentScript).toHaveBeenCalledExactlyOnceWith(
      "card",
      "room",
      script.digest,
      "one manual review",
    )
    expect(service.TavernRunReplyScript).not.toHaveBeenCalled()
    expect(service.TavernRunScript).not.toHaveBeenCalled()
    expect(service.TavernSend).not.toHaveBeenCalled()
    await press("返回列表")
    expect(q(".tavern-script-sent")).toBeNull()
  },
)

it("consumes a sent receipt even if the reviewed script has no matching listener", async () => {
  await manualMessage(false)
  service.TavernRunSentScript.mockRejectedValueOnce(new Error("tavern/script-no-sent-listener"))
  await click(".tavern-script-confirm")
  expect(dialog().textContent).toContain("未监听 MESSAGE_SENT")
  await press("刷新")
  expect(q(".tavern-script-sent")).toBeNull()
  expect(service.TavernRunScript).not.toHaveBeenCalled()
})

function instance(receipt: string, count: number, changed = false) {
  return {
    receipt,
    buttons: receipt ? [script.buttons[0]] : [],
    result: { echoes: ["<i>" + count], input: count ? "suggest " + count : undefined, changed },
  }
}

async function startPanel() {
  await mount()
  draft().value = "original"
  await click(".tavern-scripts-open")
  await click(".tavern-script-panel-open")
  expect(q(".tavern-script-source").textContent).toBe(script.content)
  expect(dialog().textContent).toContain("面板保留脚本状态")
  expect(dialog().textContent).toContain("没有可见消息时不提供对话标识")
  expect(service.TavernStartScriptPanel).not.toHaveBeenCalled()
  await click(".tavern-script-confirm")
  const [card, chat, digest, id] = service.TavernStartScriptPanel.mock.calls[0]
  expect([card, chat, digest]).toEqual(["card", "room", "hash-1"])
  expect(id).toBeTruthy()
  return id as string
}

it.each(["solo", "group"])("reviews each %s press and rotates the receipt without rerunning the script", async mode => {
  if (mode === "group") service.TavernChat.mockResolvedValueOnce({ ...room, group: { title: "Night", members: [] } })
  service.TavernStartScriptPanel.mockResolvedValue(instance("private-1", 0, true))
  service.TavernPressScriptPanel.mockResolvedValueOnce(instance("private-2", 1)).mockResolvedValueOnce(
    instance("private-3", 2),
  )
  const id = await startPanel()
  expect(dialog().innerHTML).not.toContain("private-")
  expect(dialog().innerHTML).not.toContain(id)
  expect(q(".tavern-script-echo").textContent).toBe("<i>0")
  expect(dialog().querySelector("i")).toBeNull()
  await click(".tavern-script-panel-button")
  await press("取消")
  expect(service.TavernPressScriptPanel).not.toHaveBeenCalled()
  for (const n of [1, 2]) {
    await click(".tavern-script-panel-button")
    const confirm = q(".tavern-script-panel-confirm")
    confirm.click()
    confirm.click()
    await tick()
    expect(service.TavernPressScriptPanel).toHaveBeenCalledTimes(n)
    expect(service.TavernPressScriptPanel).toHaveBeenLastCalledWith(id, "private-" + n, "Read <i>")
    expect(q(".tavern-script-echo").textContent).toBe("<i>" + n)
    expect(draft().value).toBe("original")
  }
  expect(service.TavernStartScriptPanel).toHaveBeenCalledOnce()
  expect(service.TavernRunScript).not.toHaveBeenCalled()
  expect(service.TavernChat).toHaveBeenCalledTimes(1)
  await click(".tavern-script-apply")
  expect(draft().value).toBe("suggest 2")
  expect(service.TavernCloseScriptPanel).toHaveBeenCalledExactlyOnceWith(id)
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
})

it("releases an in-flight panel when hidden, even if the delayed start later succeeds", async () => {
  let resolve!: (value: unknown) => void
  service.TavernStartScriptPanel.mockReturnValue(new Promise(r => (resolve = r)))
  const id = await startPanel()
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  hidden.mockRestore()
  expect(dialog()).toBeNull()
  expect(service.TavernCloseScriptPanel).toHaveBeenCalledWith(id)
  resolve(instance("late", 1))
  await tick()
  expect(service.TavernCloseScriptPanel).toHaveBeenCalledTimes(2)
  expect(q(".tavern-script-apply")).toBeNull()
  expect(draft().value).toBe("original")
})

it("removes stale controls after failure and never replays a button", async () => {
  service.TavernStartScriptPanel.mockResolvedValue(instance("receipt", 0))
  service.TavernPressScriptPanel.mockRejectedValue(new Error("tavern/script-stale"))
  const id = await startPanel()
  await click(".tavern-script-panel-button")
  await click(".tavern-script-panel-confirm")
  expect(dialog().textContent).toContain("脚本已变更")
  expect(service.TavernCloseScriptPanel).toHaveBeenCalledExactlyOnceWith(id)
  await press("刷新")
  expect(service.TavernPressScriptPanel).toHaveBeenCalledOnce()
  expect(q(".tavern-script-panel-button")).toBeNull()
  expect(q(".tavern-script-panel-open")).toBeTruthy()
})

it("finishes on the final listener and discards the old controls", async () => {
  service.TavernStartScriptPanel.mockResolvedValue(instance("receipt", 0))
  service.TavernPressScriptPanel.mockResolvedValue(instance("", 1))
  await startPanel()
  await click(".tavern-script-panel-button")
  await click(".tavern-script-panel-confirm")
  expect(dialog().textContent).toContain("面板已关闭")
  expect(q(".tavern-script-panel-button")).toBeNull()
  await press("返回列表")
  expect(service.TavernChatScripts).toHaveBeenCalledTimes(2)
  expect(service.TavernCloseScriptPanel).not.toHaveBeenCalled()
})
