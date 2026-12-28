// @vitest-environment jsdom
import { beforeAll, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const off = vi.hoisted(() => vi.fn())
const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernSend: vi.fn(),
  TavernChange: vi.fn(),
  TavernRegenerate: vi.fn(),
  TavernUpdateCard: vi.fn(),
  TavernPreviewMigration: vi.fn(),
  TavernConfirmMigration: vi.fn(),
  TavernConfirmMigrationBindings: vi.fn(),
  TavernBooks: vi.fn(),
  TavernImportBook: vi.fn(),
  TavernUseBook: vi.fn(),
  TavernPrompts: vi.fn(),
  TavernSetPrompts: vi.fn(),
  TavernImportPreset: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => off }, System: { IsMobile: () => false } }))

function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(item => item.textContent === label)
  if (!button) throw new Error("button unavailable: " + label)
  button.click()
}

test("Tavern rolls back a failed turn and clears credentials when changing the endpoint or leaving", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const chat = { id: "chat", user: "User", messages: [{ role: "assistant", content: "Opening" }] }
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Bird" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue(chat)
  service.TavernSend.mockRejectedValueOnce(new Error("tavern/stream-interrupted"))
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("Opening"))
  const endpoint = root.querySelector<HTMLInputElement>("input[type=url]")!
  const key = root.querySelector<HTMLInputElement>("input[type=password]")!
  const text = root.querySelector("textarea")!
  key.value = crypto.randomUUID()
  endpoint.value = "http://localhost:1234/v1"
  endpoint.dispatchEvent(new Event("input"))
  expect(key.value).toBe("")
  root.querySelector<HTMLInputElement>("input[placeholder='模型名称']")!.value = "local"
  text.value = "Hello"
  click("发送")
  await vi.waitFor(() => expect(root.textContent).toContain("tavern/stream-interrupted"))
  expect(root.querySelector("[role=log]")!.textContent).not.toContain("Hello")
  expect(text.value).toBe("Hello")
  expect(off).toHaveBeenCalledTimes(1)
  key.value = crypto.randomUUID()
  if (dispose) dispose()
  expect(key.value).toBe("")
  root.remove()
})

test("Tavern selects a remembered path, regenerates its reply, and keeps an unsent draft", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const choices = [
    { node: 1, label: "one", preview: "Opening" },
    { node: 2, label: "two", preview: "Alternate" },
  ]
  const first = {
    id: "chat",
    user: "User",
    messages: [{ role: "assistant", content: "Opening" }],
    branches: [{ node: 1, choices }],
  }
  const next = {
    ...first,
    messages: [{ role: "assistant", content: "[expression:shy] Alternate" }],
    branches: [{ node: 2, choices }],
  }
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Bird" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue(first)
  service.TavernChange.mockResolvedValue(next)
  service.TavernRegenerate.mockResolvedValue({
    ...next,
    messages: [{ role: "assistant", content: "Answer" }],
  })
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.querySelector(".markdown")?.textContent).toContain("Opening"))
  const path = root.querySelector<HTMLSelectElement>("select[aria-label=切换分支]")!
  path.value = "2"
  path.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(root.querySelector(".markdown")?.textContent?.trim()).toBe("Alternate"))
  expect(service.TavernChange).toHaveBeenCalledWith("card", "chat", 2, "select", "")
  root.querySelector<HTMLInputElement>("input[type=url]")!.value = "http://localhost:1234/v1"
  root.querySelector<HTMLInputElement>("input[placeholder='模型名称']")!.value = "local"
  const draft = root.querySelector("textarea")!
  draft.value = "Draft"
  click("重新生成")
  await vi.waitFor(() => expect(root.querySelector(".markdown")?.textContent).toContain("Answer"))
  expect(service.TavernRegenerate).toHaveBeenCalledWith(
    "card",
    "chat",
    2,
    expect.any(String),
    expect.objectContaining({ model: "local" }),
    { endpoint: "", model: "", key: "" },
  )
  expect(draft.value).toBe("Draft")
  if (dispose) dispose()
  root.remove()
})

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
    this.remove()
  }
})
test("editing a character retains the current conversation and alternate greetings", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const card = { id: "card", name: "Bird", alternate_greetings: ["Hello!", "Hi!"] }
  service.TavernShelf.mockResolvedValue([{ card, chats: [{ id: "chat", updatedAt: 1 }] }])
  service.TavernChat.mockResolvedValue({ id: "chat", user: "User", messages: [] })
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("编辑角色卡"))
  click("编辑角色卡")
  document.querySelector<HTMLInputElement>("dialog input[placeholder=角色名称]")!.value = "Sky"
  click("保存角色")
  await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull())
  expect(service.TavernUpdateCard).toHaveBeenCalledWith(expect.objectContaining({ ...card, name: "Sky" }))
  expect(service.TavernChat).toHaveBeenLastCalledWith("card", "chat")
  if (dispose) dispose()
  root.remove()
})

test("legacy import waits for confirmation and reloads the shelf only after applying the preview", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  service.TavernShelf.mockResolvedValueOnce([]).mockResolvedValue([
    { card: { id: "card", name: "Bell" }, chats: [] },
  ])
  service.TavernPreviewMigration.mockResolvedValue({
    id: "review",
    version: 5,
    cards: 1,
    books: 1,
    presets: 1,
    personas: 2,
    regexes: 3,
    directorMemories: 8,
    globals: 0,
    chats: 1,
    messages: 12,
    alternatives: 2,
    skipped: 0,
  })
  service.TavernConfirmMigration.mockResolvedValue(undefined)
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("CHARX"))
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("含 2 条候选"))
  expect(service.TavernPreviewMigration).toHaveBeenCalledWith(true)
  expect(document.querySelector("dialog")?.textContent).toContain("新增 1 个预设、2 个人设")
  expect(document.querySelector("dialog")?.textContent).toContain("新增 3 条正则规则")
  expect(document.querySelector("dialog")?.textContent).toContain("随对话导入 8 条导演记忆。默认关闭")
  expect(document.querySelector("dialog input[type=checkbox]")).toBeNull()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(root.textContent).toContain("Bell"))
  expect(service.TavernConfirmMigration).toHaveBeenCalledWith("review")
  expect(document.querySelector("dialog")).toBeNull()
  if (dispose) dispose()
  root.remove()
})

test("a migrated unselected branch stays available, world book activation is scoped to this chat", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const chat = {
    id: "chat",
    title: "海港",
    user: "游客",
    messages: [],
    continuations: [{ node: 5, preview: "出发" }],
  }
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Bell" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue(chat)
  service.TavernChange.mockResolvedValue({
    ...chat,
    continuations: [],
    messages: [{ role: "assistant", content: "Depart" }],
  })
  const book = { name: "Lights", id: "book", entries: 2 }
  service.TavernBooks.mockResolvedValueOnce([])
    .mockResolvedValueOnce([book])
    .mockResolvedValue([{ ...book, active: true }])
  service.TavernImportBook.mockResolvedValue("book")
  service.TavernUseBook.mockResolvedValue(undefined)
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("海港"))
  click("继续 · 出发")
  await vi.waitFor(() => expect(root.textContent).toContain("Depart"))
  expect(service.TavernChange).toHaveBeenLastCalledWith("card", "chat", 5, "select", "")
  click("世界书")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("当前没有世界书"))
  click("导入世界书")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("未启用"))
  click("启用")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("已启用"))
  expect(service.TavernUseBook).toHaveBeenCalledWith("card", "chat", "book", true)
  document.querySelector("dialog")!.close()
  if (dispose) dispose()
  root.remove()
})

test("a preset can be inspected before applying it to one chat and editing a persona keeps the draft", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  const chat = {
    id: "chat",
    user: "Me",
    messages: [{ role: "user", content: "Hello" }],
    branches: [{ node: 1, speaker: "Original", choices: [] }],
  }
  const person = { id: "p", name: "Mina", description: "Lighthouse keeper", descriptionPosition: 3 }
  const book = { id: "settings", name: "Ocean", preview: "<img src=bad>\n{{char}}" }
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Sea" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue(chat)
  service.TavernPrompts.mockResolvedValue({
    choice: { presetId: "", persona: person },
    personas: [person],
    presets: [],
  })
  service.TavernImportPreset.mockResolvedValueOnce(null).mockResolvedValue(book)
  service.TavernSetPrompts.mockRejectedValueOnce(new Error("tavern/chat-busy")).mockResolvedValue({
    user: "Rin",
  })
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("Hello"))
  const draft = root.querySelector("textarea")!
  draft.value = "A wave"
  click("预设与人设")
  await vi.waitFor(() => expect(document.querySelector("dialog textarea")).toBeTruthy())
  const dialog = document.querySelector("dialog")!
  const preset = dialog.querySelector("select")!
  expect(dialog.querySelector("textarea")?.value).toBe("Lighthouse keeper")
  expect(dialog.querySelector<HTMLInputElement>("input[type=checkbox]")!.checked).toBe(false)
  click("导入预设")
  await vi.waitFor(() => expect(dialog.querySelector("fieldset")!.disabled).toBe(false))
  expect(preset.value).toBe("")
  click("导入预设")
  await vi.waitFor(() => expect(preset.value).toBe(book.id))
  expect(dialog.textContent).toContain(book.preview)
  expect(dialog.querySelector("img")).toBeNull()
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  const name = dialog.querySelector<HTMLInputElement>("input[type=text]")!
  name.value = "Rin"
  name.dispatchEvent(new Event("input"))
  click("保存")
  await vi.waitFor(() => expect(dialog.textContent).toContain("tavern/chat-busy"))
  expect(service.TavernSetPrompts).toHaveBeenLastCalledWith("card", "chat", {
    presetId: book.id,
    persona: { ...person, id: "", name: "Rin" },
  })
  expect(name.value).toBe("Rin")
  expect(root.querySelector(".mine strong")?.textContent).toBe("Original")
  service.TavernChat.mockResolvedValueOnce({
    ...chat,
    user: "Rin",
    regexSkipped: 2,
    packIssues: ["pack_runtime_identity"],
    branches: [{ ...chat.branches[0], display: "**Welcome**" }],
  })
  click("保存")
  await vi.waitFor(() => expect(dialog.isConnected).toBe(false))
  expect(root.querySelector(".mine strong")?.textContent).toBe("Original")
  expect(draft.value).toBe("A wave")
  expect(root.querySelector(".mine .markdown strong")?.textContent).toBe("Welcome")
  expect(root.textContent).toContain("跳过了 2 条")
  expect(root.textContent).toContain("已跳过受影响的世界书。错误码为 pack_runtime_identity。")
  click("编辑")
  expect(document.querySelector<HTMLTextAreaElement>("dialog textarea")?.value).toBe("Hello")
  dispose?.()
  root.remove()
})

async function promptPage() {
  const root = document.createElement("section")
  document.body.append(root)
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Sea" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue({
    id: "chat",
    user: "Me",
    messages: [{ role: "user", content: "A note" }],
  })
  service.TavernPrompts.mockResolvedValue({
    choice: {
      presetId: "",
      persona: { id: "", name: "Custom", description: "Current chat", descriptionPosition: 3 },
    },
    personas: [{ id: "library", name: "Library", description: "Library entry", descriptionPosition: 0 }],
    presets: [],
  })
  service.TavernSetPrompts.mockClear().mockResolvedValue({ user: "Custom" })
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("A note"))
  return () => {
    dispose?.()
    root.remove()
  }
}

test("switching persona and back preserves the custom name, unsaved fields and injection setting", async () => {
  const close = await promptPage()
  click("预设与人设")
  await vi.waitFor(() => expect(document.querySelector("dialog textarea")).not.toBeNull())
  const person = document.querySelector<HTMLSelectElement>("dialog select[aria-label=选择人设]")!
  const name = document.querySelector<HTMLInputElement>("dialog input[type=text]")!
  const description = document.querySelector<HTMLTextAreaElement>("dialog textarea")!
  const inject = document.querySelector<HTMLInputElement>("dialog input[type=checkbox]")!
  function switchTo(id: string) {
    person.value = id
    person.dispatchEvent(new Event("change"))
  }
  switchTo("library")
  expect(description.value).toBe("Library entry")
  expect(inject.checked).toBe(true)
  switchTo("")
  expect(description.value).toBe("Current chat")
  expect(name.value).toBe("Custom")
  expect(inject.checked).toBe(false)
  description.value = "Edited draft"
  description.dispatchEvent(new Event("input"))
  switchTo("library")
  switchTo("")
  expect(description.value).toBe("Edited draft")
  click("保存")
  await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull())
  expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", {
    presetId: "",
    persona: { id: "", name: "Custom", description: "Edited draft", descriptionPosition: 3 },
  })
  close()
})

test("explicitly clearing the custom persona discards the draft", async () => {
  const close = await promptPage()
  click("预设与人设")
  await vi.waitFor(() => expect(document.querySelector("dialog textarea")).not.toBeNull())
  click("清除人设")
  const person = document.querySelector<HTMLSelectElement>("dialog select[aria-label=选择人设]")!
  for (const id of ["library", ""]) {
    person.value = id
    person.dispatchEvent(new Event("change"))
  }
  expect(document.querySelector<HTMLInputElement>("dialog input[type=text]")!.value).toBe("")
  expect(document.querySelector<HTMLTextAreaElement>("dialog textarea")!.value).toBe("")
  expect(document.querySelector<HTMLInputElement>("dialog input[type=checkbox]")!.checked).toBe(true)
  close()
})

test("leaving Tavern retires preset actions without closing unrelated dialogs", async () => {
  const close = await promptPage()
  service.TavernImportPreset.mockClear()
  click("预设与人设")
  await vi.waitFor(() => expect(document.querySelector("dialog textarea")).not.toBeNull())
  const old = document.querySelector("dialog")!
  const actions = [...old.querySelectorAll("button")].filter(button =>
    ["保存", "导入预设"].includes(button.textContent),
  )
  expect(actions).toHaveLength(2)
  const unrelated = document.createElement("dialog")
  document.body.append(unrelated)
  unrelated.showModal()
  close()
  expect(old.open).toBe(false)
  expect(unrelated.open).toBe(true)
  for (const button of actions) button.click()
  await Promise.resolve()
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  expect(service.TavernImportPreset).not.toHaveBeenCalled()
  unrelated.close()
})

test("a late preset read cannot restore a closed dialog or enable writes", async () => {
  const close = await promptPage()
  let resolve!: (value: unknown) => void
  service.TavernPrompts.mockReturnValueOnce(new Promise(done => (resolve = done)))
  click("预设与人设")
  const old = document.querySelector("dialog")!
  close()
  resolve({
    choice: { presetId: "", persona: { id: "", name: "ignored", description: "", descriptionPosition: 0 } },
  })
  await Promise.resolve()
  await Promise.resolve()
  expect(old.querySelector("textarea")).toBeNull()
  expect(document.querySelector("dialog")).toBeNull()
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
})

test("migrating only missing globals needs a fresh confirmation and explains their scope", async () => {
  const close = await promptPage()
  service.TavernConfirmMigration.mockClear().mockRejectedValueOnce(new Error("tavern/migration-changed"))
  const preview = {
    id: "vars",
    version: 5,
    cards: 0,
    books: 0,
    chats: 0,
    presets: 0,
    personas: 0,
    messages: 0,
    alternatives: 0,
    skipped: 2,
    globals: 3,
  }
  service.TavernPreviewMigration.mockResolvedValueOnce(preview).mockResolvedValueOnce({ ...preview, globals: 0 })
  click("迁移旧版酒馆")
  click("选择旧目录")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("新增 3 个全局变量"))
  expect(dialog.textContent).toContain("同名变量保留本机值")
  expect(dialog.textContent).toContain("变量值可能随提示词发给模型")
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(dialog.textContent).toContain("预览后数据发生了变化"))
  expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("vars")
  expect(dialog.querySelector(".primary")).toBeNull()
  click("选择旧目录")
  await vi.waitFor(() => expect(dialog.textContent).toContain("没有新内容可导入"))
  expect(dialog.querySelector(".primary")).toBeNull()
  expect(service.TavernConfirmMigration).toHaveBeenCalledOnce()
  close()
})

test("migration sends an interrupted local catalog through SQLite recovery before retrying", async () => {
  const close = await promptPage()
  service.TavernPreviewMigration.mockRejectedValueOnce(new Error("tavern/pack-recovery"))
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("先打开「玩法包」完成恢复"))
  expect(dialog.querySelector(".primary")).toBeNull()
  close()
})

const catalogPreview = {
  id: "catalog",
  version: 18,
  cards: 0,
  books: 0,
  chats: 0,
  presets: 0,
  personas: 0,
  globals: 0,
  messages: 0,
  alternatives: 0,
  skipped: 0,
  regexes: 0,
  packs: 2,
}

test("a pack-only backup requires confirmation and keeps removed versions inactive", async () => {
  const close = await promptPage()
  service.TavernConfirmMigration.mockClear().mockResolvedValueOnce(undefined)
  service.TavernPreviewMigration.mockResolvedValueOnce(catalogPreview)
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("新增 2 个玩法包版本"))
  expect(dialog.textContent).toContain("保留已移除状态，不自动启用或创建角色")
  expect(dialog.querySelector("input[type=checkbox]")).toBeNull()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("catalog"))
  close()
})

test("a saved draft can be imported on its own without replacing the existing card", async () => {
  const close = await promptPage()
  service.TavernConfirmMigration.mockClear().mockResolvedValueOnce(undefined)
  service.TavernPreviewMigration.mockResolvedValueOnce({
    ...catalogPreview,
    id: "revision",
    packs: 0,
    drafts: 1,
    skippedDrafts: 2,
  })
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("新增 1 份单角色作者草稿"))
  expect(dialog.textContent).toContain("旧稿可能含私密声明和世界书原文")
  expect(dialog.textContent).toContain("当前角色卡和世界书保持不变")
  expect(dialog.textContent).toContain("跳过 2 份重复、没有可导出内容或暂不支持的草稿")
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("revision"))
  close()
})

test.each([0, 1])("standalone book drafts are not counted as character revisions (%i)", async cards => {
  const close = await promptPage()
  service.TavernConfirmMigration.mockClear().mockResolvedValueOnce(undefined)
  service.TavernPreviewMigration.mockResolvedValueOnce({
    ...catalogPreview,
    id: "independent",
    packs: 0,
    bookDrafts: 2,
    drafts: 2 + cards,
  })
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("新增 2 份独立世界书草稿"))
  expect(dialog.textContent!.includes("新增 1 份单角色作者草稿")).toBe(!!cards)
  expect(dialog.textContent).not.toContain("新增 2 份单角色作者草稿")
  expect(dialog.querySelector(".tavern-book-drafts")).toBeTruthy()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("independent"))
  close()
})

const bindingPreview = {
  ...catalogPreview,
  id: "links",
  packs: 0,
  bindings: 2,
  enabledBindings: 1,
  skippedBindings: 3,
  skippedAliases: 2,
}

test.each([false, true])("migrating only pack bindings requires explicit activation (%s)", async restore => {
  const close = await promptPage()
  service.TavernShelf.mockClear()
  service.TavernConfirmMigration.mockClear()
  service.TavernConfirmMigrationBindings.mockClear()
  service.TavernPreviewMigration.mockResolvedValueOnce(bindingPreview)
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("新增 2 条玩法包绑定，其中 1 条在旧版中已启用"))
  expect(dialog.textContent).toContain("跳过 3 条重复或无法迁移的绑定")
  expect(dialog.textContent).toContain("有 2 个别名的目标未迁入")
  expect(dialog.textContent).toContain("本机已有绑定的范围保持不变")
  expect(dialog.textContent).toContain("新导入的绑定全部停用")
  expect(dialog.textContent).toContain("启用全局、角色或对话绑定可能影响已有对话")
  expect(dialog.textContent).toContain("手动或自动规划都可能向导演模型发送章节进度")
  expect(dialog.textContent).toContain("世界书内容可能发送给模型")
  expect(dialog.textContent).toContain("公开状态摘要和当前生效来源的提示")
  expect(dialog.textContent).toContain("规则可修改对话状态并发出通知")
  expect(dialog.querySelectorAll("input[type=checkbox]")).toHaveLength(1)
  const choice = dialog.querySelector<HTMLInputElement>("label input[type=checkbox]")!
  expect(choice.checked).toBe(false)
  if (restore) choice.click()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  expect(service.TavernConfirmMigrationBindings).not.toHaveBeenCalled()
  click("确认导入")
  await vi.waitFor(() => expect(service.TavernShelf).toHaveBeenCalledOnce())
  const normal = service.TavernConfirmMigration
  const enabled = service.TavernConfirmMigrationBindings
  expect(restore ? enabled : normal).toHaveBeenCalledExactlyOnceWith("links")
  expect(restore ? normal : enabled).not.toHaveBeenCalled()
  close()
})

test("changing the migration source clears consent and skipped bindings alone cannot be imported", async () => {
  const close = await promptPage()
  service.TavernPreviewMigration.mockResolvedValueOnce(bindingPreview)
    .mockResolvedValueOnce({ ...bindingPreview, id: "next" })
    .mockResolvedValueOnce({ ...bindingPreview, id: "off", enabledBindings: 0 })
    .mockResolvedValueOnce({ ...catalogPreview, packs: 0, skippedBindings: 2 })
  click("迁移旧版酒馆")
  const dialog = document.querySelector("dialog")!
  const choice = () => dialog.querySelector<HTMLInputElement>("input[type=checkbox]")
  click("选择旧目录")
  await vi.waitFor(() => expect(choice()?.checked).toBe(false))
  choice()!.click()
  expect(choice()?.checked).toBe(true)
  click("选择备份 ZIP")
  await vi.waitFor(() => expect(choice()?.checked).toBe(false))
  click("选择旧目录")
  await vi.waitFor(() => expect(dialog.textContent).toContain("其中 0 条在旧版中已启用"))
  expect(choice()).toBeNull()
  expect(dialog.querySelector(".primary")).not.toBeNull()
  click("选择备份 ZIP")
  await vi.waitFor(() => expect(dialog.textContent).toContain("跳过 2 条重复或无法迁移的绑定"))
  expect(dialog.textContent).toContain("没有新内容可导入")
  expect(choice()).toBeNull()
  expect(dialog.querySelector(".primary")).toBeNull()
  close()
})

test("retiring the migration review prevents a stale import", async () => {
  const close = await promptPage()
  service.TavernConfirmMigration.mockClear()
  service.TavernPreviewMigration.mockResolvedValue({
    id: "review",
    version: 5,
    cards: 0,
    books: 0,
    chats: 0,
    presets: 0,
    personas: 0,
    globals: 1,
    messages: 0,
    alternatives: 0,
    skipped: 0,
  })
  click("迁移旧版酒馆")
  click("选择备份 ZIP")
  await vi.waitFor(() => expect(document.querySelector("dialog .primary")).not.toBeNull())
  const accept = document.querySelector<HTMLButtonElement>("dialog .primary")!
  close()
  expect(document.querySelector("dialog")).toBeNull()
  accept.click()
  await Promise.resolve()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
})

test("distinguishes world book copies after masking their names", async () => {
  const close = await promptPage()
  service.TavernBooks.mockResolvedValueOnce([
    { name: "Lights password=fixtureAlpha", id: "private-first", entries: 1, active: true },
    { name: "Lights password=fixtureBeta", id: "private-second", entries: 1, active: false },
  ])
  click("世界书")
  const dialog = document.querySelector("dialog")!
  await vi.waitFor(() => expect(dialog.textContent).toContain("世界书 2 · 1 条"))
  expect(dialog.textContent).toContain("世界书 1 · 1 条")
  expect(dialog.innerHTML).not.toMatch(/fixtureAlpha|fixtureBeta|private-first|private-second/)
  close()
})

test("leaving the world book dialog prevents a stale activation", async () => {
  const close = await promptPage()
  service.TavernUseBook.mockClear()
  service.TavernBooks.mockResolvedValue([{ name: "Lights", id: "book", entries: 1, active: false }])
  click("世界书")
  await vi.waitFor(() => expect(document.querySelector("dialog .primary")?.textContent).toBe("启用"))
  const enable = document.querySelector<HTMLButtonElement>("dialog .primary")!
  close()
  expect(document.querySelector("dialog")).toBeNull()
  enable.click()
  await Promise.resolve()
  expect(service.TavernUseBook).not.toHaveBeenCalled()
})

test.each(["编辑角色卡", "新分支"])("retiring %s prevents stale edits after navigation", async label => {
  const root = document.createElement("section")
  document.body.append(root)
  service.TavernShelf.mockResolvedValue([
    { card: { id: "card", name: "Sea" }, chats: [{ id: "chat", updatedAt: 1 }] },
  ])
  service.TavernChat.mockResolvedValue({
    id: "chat",
    user: "Me",
    messages: [{ role: "assistant", content: "A turn" }],
    branches: [{ node: 1, choices: [] }],
  })
  service.TavernUpdateCard.mockClear()
  service.TavernChange.mockClear()
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("A turn"))
  click(label)
  const save = document.querySelector<HTMLButtonElement>("dialog .primary")!
  expect(save).not.toBeNull()
  dispose?.()
  root.remove()
  expect(document.querySelector("dialog")).toBeNull()
  save.click()
  await Promise.resolve()
  expect(service.TavernUpdateCard).not.toHaveBeenCalled()
  expect(service.TavernChange).not.toHaveBeenCalled()
})

test("the Live2D selector belongs to one card and switching roles clears its controls", async () => {
  const root = document.createElement("section")
  document.body.append(root)
  service.TavernShelf.mockResolvedValue([
    { card: { id: "a", name: "A" }, chats: [] },
    { card: { id: "b", name: "B" }, chats: [] },
  ])
  service.Live2D.mockResolvedValueOnce({
    installed: true,
    name: "First model",
    revision: "one",
  }).mockResolvedValueOnce({ installed: false })
  const dispose = tavern.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.querySelector(".live2d")).not.toBeNull())
  expect(service.Live2D).not.toHaveBeenCalled()
  click("Live2D 舞台")
  await vi.waitFor(() => expect(root.textContent).toContain("First model"))
  expect(service.Live2D).toHaveBeenLastCalledWith("info", "a", "")
  const cards = root.querySelector<HTMLSelectElement>("select[aria-label=选择角色]")!
  cards.value = "b"
  cards.dispatchEvent(new Event("change"))
  expect(root.textContent).not.toContain("First model")
  click("Live2D 舞台")
  await vi.waitFor(() => expect(root.textContent).toContain("导入素材包"))
  expect(service.Live2D).toHaveBeenLastCalledWith("info", "b", "")
  dispose?.()
  root.remove()
})
