// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { api, subscribe } from "./api"
import { ChatQuickActions } from "./chatQuickActions"
import { ChatUI } from "./chatUI"
import { Composer, Draft } from "./composer"
import { insertComposerToken } from "./composerSkill"
import { applyLanguage, languages, tr } from "./i18n"

vi.mock("./api", () => ({ api: { commands: vi.fn() }, subscribe: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ References: vi.fn() }))

const data = (text = "plain text", label = "检查") => ({
  turnFooter: false,
  tokenCount: false,
  quickActions: [{ label, text }],
})
let ui: ChatUI
const next = () => vi.mocked(subscribe).mock.calls.at(-1)![2]
beforeEach(() => {
  document.body.innerHTML = '<div id="notice"></div>'
  vi.mocked(subscribe).mockReturnValue(vi.fn())
})
afterEach(async () => {
  ui?.close()
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it.each([
  ["", 0, 0, "one two ", 8],
  ["abc def", 0, 3, "abc one two def", 12],
  ["abc def", 4, 4, "abc one two def", 12],
  ["one two\nmore", 0, 2, "one two\nmore", 8],
  ["done two", 0, 0, "one two done two", 8],
  ["你好　", 3, 3, "你好　one two ", 11],
])("preserves the selection and reuses the existing token in %j", (value, start, end, expected, caret) => {
  const message = document.createElement("textarea")
  message.value = value
  message.setSelectionRange(start, end, "backward")
  const edit = vi.fn()
  message.oninput = edit
  insertComposerToken(message, "one two")
  expect(message.value).toBe(expected)
  expect([message.selectionStart, message.selectionEnd]).toEqual([caret, caret])
  expect(edit).toHaveBeenCalledTimes(value === expected ? 0 : 1)
})

it("ignores an empty token instead of repeatedly matching the end of a nonempty draft", () => {
  const input = document.createElement("textarea")
  input.value = "keep"
  insertComposerToken(input, "")
  expect(input.value).toBe("keep")
})

it("only inserts on tap, keeps existing draft options and waits for the separate send", async () => {
  const send = vi.fn(async () => {})
  const command = vi.fn(async () => true)
  const edited = vi.fn()
  const composer = new Composer(send, vi.fn(), { session: true, command, edited })
  const draft = new Draft()
  draft.text = "检查附件"
  draft.quote = "引用"
  const image = { name: "demo.png", data: "", mediaType: "image/png" }
  draft.images = [image]
  const setup = { preset: "minimal", permission: "workspace-write" }
  draft.setup = setup
  const actions = new ChatQuickActions(text => composer.insertQuickAction(text))
  const apply = vi.fn()
  ui = new ChatUI(apply, actions)
  document.body.append(actions.root, composer.root)
  composer.fill(draft, false)
  composer.bindSession("s", "one")
  ui.bind("s", "one")
  const input = composer.root.querySelector("textarea")!
  input.setSelectionRange(0, 2, "backward")
  next()(data())
  expect(apply).not.toHaveBeenCalled()
  expect(actions.root.textContent).not.toContain("plain text")
  expect(draft.text).toBe("检查附件")
  const item = actions.root.querySelector("button")!
  item.click()
  expect(item.type).toBe("button")
  expect(draft.text).toBe("检查 plain text 附件")
  expect(input.selectionEnd).toBe(14)
  expect(input).toBe(document.activeElement)
  expect(draft.quote).toBe("引用")
  expect(draft.images).toEqual([image])
  expect(draft.setup).toBe(setup)
  item.click()
  expect(edited).toHaveBeenCalledExactlyOnceWith(draft.text)
  expect(send).not.toHaveBeenCalled()
  expect(command).not.toHaveBeenCalled()
  expect(api.commands).not.toHaveBeenCalled()
  composer.submitDraft()
  await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
})

it("rejects stale buttons even when a replacement host uses the same session and labels", () => {
  const insert = vi.fn(() => true)
  const actions = new ChatQuickActions(insert)
  document.body.append(actions.root)
  ui = new ChatUI(vi.fn(), actions)
  ui.bind("s", "before")
  const old = next()
  old(data())
  const first = actions.root.querySelector("button")!
  old({ ...data(), tokenCount: true })
  expect(actions.root.querySelector("button")).toBe(first)
  old(data("edited"))
  first.click()
  const revised = actions.root.querySelector("button")!
  revised.click()
  expect(insert).toHaveBeenCalledExactlyOnceWith("edited")
  ui.bind("s", "after")
  old(data("old host"))
  revised.click()
  expect(actions.root.hidden).toBe(true)
  next()(data("new host"))
  const newest = actions.root.querySelector("button")!
  newest.click()
  expect(insert).toHaveBeenLastCalledWith("new host")
  vi.mocked(subscribe).mock.calls.at(-1)![3]("offline")
  expect(actions.root.hidden).toBe(true)
  newest.click()
  expect(insert).toHaveBeenCalledTimes(2)
})

it("clears host snippets on backgrounding and waits for the resumed observer", () => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const actions = new ChatQuickActions(vi.fn(() => true))
  document.body.append(actions.root)
  ui = new ChatUI(vi.fn(), actions)
  ui.bind("s", "key")
  const old = next()
  old(data())
  hidden.mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(actions.root.hidden).toBe(true)
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  old(data("stale"))
  expect(actions.root.hidden).toBe(true)
  next()(data("fresh"))
  expect(actions.root.hidden).toBe(false)
  ui.close()
  expect(actions.root.textContent).toBe("")
})

it("does not add command arguments or change locked drafts and preserves explicitly selected skills", () => {
  const command = vi.fn()
  const composer = new Composer(vi.fn(), vi.fn(), { session: true, command })
  const actions = new ChatQuickActions(text => composer.insertQuickAction(text))
  document.body.append(actions.root, composer.root)
  const draft = new Draft()
  draft.text = "/plan"
  composer.fill(draft, false)
  composer.bindSession("s", "bound")
  actions.update(data().quickActions)
  const item = actions.root.querySelector("button")!
  item.click()
  expect(draft.text).toBe("/plan")
  expect(document.getElementById("notice")?.textContent).toContain("编辑命令")
  draft.skills = ["plan"]
  draft.loading = true
  item.click()
  draft.loading = false
  draft.sending = true
  item.click()
  draft.sending = false
  composer.syncing(true)
  item.click()
  expect(draft.text).toBe("/plan")
  composer.syncing(false)
  item.click()
  expect(draft.text).toBe("/plan plain text ")
  expect(draft.skills).toEqual(["plan"])
  expect(command).not.toHaveBeenCalled()
  expect(api.commands).not.toHaveBeenCalled()
})

it("keeps host labels literal and announces insertion in each language", async () => {
  const insert = vi.fn(() => true)
  const actions = new ChatQuickActions(insert)
  document.body.append(actions.root)
  actions.update(data("body", "<b>{0}").quickActions)
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    actions.relabel()
    const item = actions.root.querySelector("button")!
    expect(item.textContent).toBe("<b>{0}")
    expect(item.querySelector("b")).toBeNull()
    expect(item.getAttribute("aria-label")).toBe(tr("将“{0}”插入草稿，不会发送", "<b>{0}"))
    expect(actions.root.getAttribute("aria-label")).toBe(tr("主机快捷文本"))
  }
  expect(insert).not.toHaveBeenCalled()
})
