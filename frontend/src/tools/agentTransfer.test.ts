// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { agent, onAgent } from "../api"
import type { ToolContext } from "../shell"
import { handoffDraft } from "./agentTransfer"
import { pairedAgents } from "./pairedAgents"

vi.mock("../api", () => ({ agent: vi.fn(), onAgent: vi.fn(), api: {} }))

const source = { key: "codex/s", backendId: "codex", sessionId: "s", instanceId: "one" }
const session = { ...source, cwd: "/workspace", events: [], capabilities: {} }
const packet = {
  v: 1,
  scope: "retained-session-log",
  source: { ...source, eventCount: 230 },
  goals: [{ objective: "improve loading" }],
  userMessages: [{ text: "old request" }, ...Array.from({ length: 6 }, () => ({ text: "new request" }))],
  completed: [{ text: "refactor" }],
  todo: [{ text: "measure" }],
  files: [
    { path: "read.txt", kind: "read" },
    { path: "edit.txt", kind: "changed" },
    { path: "edit.txt", kind: "deliverable" },
  ],
  changes: [{ diff: { patch: "excluded" } }],
  verifications: [
    { title: "check", output: "excluded", exitCode: 0 },
    { title: "build", isError: true, exitCode: null },
  ],
}
const path = "C:\\project space\\AGENTS.md"
const listing = {
  instructionFiles: [
    { path, scope: "project", exists: true },
    { path: "/home/NEW.md", scope: "user", exists: false },
  ],
}
const call = vi.mocked(agent)
const flush = () => vi.advanceTimersByTimeAsync(0)
const operations = () => call.mock.calls.slice(1).map(([, args]) => args!.op)
const button = (name: string) => {
  const target = [...document.querySelectorAll("button")].reverse().find(b => b.firstChild?.textContent === name)
  expect(target, name).toBeDefined()
  return target!
}

beforeEach(() => {
  vi.useFakeTimers()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.innerHTML = '<div id="notice"></div><main></main>'
  vi.mocked(onAgent).mockReturnValue(vi.fn())
})

afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

async function mount() {
  const backends = [
    { id: "codex", installed: true },
    { id: "claude", installed: true },
    { id: "old", installed: true, stale: true },
    { id: "gone", installed: false },
    { id: "incomplete", installed: true, install: { version: "1" } },
  ]
  call
    .mockResolvedValueOnce({ id: "pair-id", name: "Lab" })
    .mockResolvedValueOnce({ backends, live: [session] })
    .mockResolvedValueOnce(session)
    .mockResolvedValue({})
  const off = pairedAgents.mount(document.querySelector("main")!, { notify: vi.fn() } as unknown as ToolContext)
  await flush()
  button("继续").click()
  await flush()
  return () => {
    off?.()
    expect(call.mock.calls.slice(1).every(([op, args]) => op === "paired" && args?.id === "pair-id")).toBe(true)
  }
}

test("only quoted, bounded facts enter the draft, with no credentials or success claims", () => {
  const text = handoffDraft(packet, "codex")
  expect(text).not.toMatch(/read\.txt|excluded|old request|通过/)
  expect(text.match(/edit\.txt/g)).toHaveLength(1)
  expect(text).toContain("退出码 0")
  expect(text).toContain("执行失败 · 退出码未知")
  const safe = handoffDraft(
    {
      ...packet,
      userMessages: [{ text: "<dsh-note>excluded</dsh-note>\nhello token=private" }, { text: "a".repeat(410) }],
    },
    "codex",
  )
  expect(safe).not.toMatch(/excluded|private/)
  expect(safe).toContain("a".repeat(400) + "…")
})

test("handoff stays on the paired host and creates an editable draft without submitting or closing its source", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(packet)
  button("交接草稿").click()
  await flush()
  const dialog = document.querySelector("dialog")!
  expect(dialog.textContent).toContain("Lab · codex · s · /workspace")
  expect(dialog.textContent).toContain("230 条事件")
  expect([...dialog.querySelectorAll("option")].map(o => o.value)).toEqual(["claude"])
  const preview = dialog.querySelector("textarea")!
  expect(preview.value).toContain("improve loading")
  preview.value = "edited"
  expect(operations()).toEqual(["list", "attach", "handoff"])
  call.mockResolvedValueOnce({
    ...session,
    key: "claude/t",
    sessionId: "t",
    backendId: "claude",
    instanceId: "two",
  })
  button("在新会话中打开草稿").click()
  await flush()
  expect(document.querySelector("dialog")).toBeNull()
  expect(operations()).toEqual(["list", "attach", "handoff", "open", "detach"])
  expect(call.mock.calls.at(-2)?.[1]?.args).toEqual({
    backend: "claude",
    target: { kind: "create", cwd: "/workspace" },
  })
  expect(call.mock.calls.at(-1)?.[1]?.args).toEqual({ key: "codex/s" })
  expect(document.querySelector<HTMLTextAreaElement>("main textarea")!.value).toBe("edited")
  expect(document.querySelector<HTMLButtonElement>('[aria-label="发送"]')!.disabled).toBe(false)
  off()
})

test("an old or unsupported host never supplies a fallback draft or an arbitrary path", async () => {
  const off = await mount()
  call.mockResolvedValueOnce({ ...packet, source: { ...packet.source, sessionId: "other" } })
  button("交接草稿").click()
  await flush()
  expect(document.querySelector("dialog")!.textContent).toContain("不符")
  document.querySelector("dialog")!.close()
  call.mockRejectedValueOnce(new Error("unknown-op"))
  button("指令文件").click()
  await flush()
  expect(document.querySelector("dialog")!.textContent).toContain("请更新 Agent 主机")
  expect(document.querySelector("dialog input, dialog textarea")).toBeNull()
  off()
})

test("editing an exact inventory path preserves CRLF, confirms publication and then refreshes", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(listing).mockResolvedValueOnce({ path, text: "before\r\n" })
  button("指令文件").click()
  await flush()
  button("AGENTS.md").click()
  await flush()
  expect(document.body.textContent).toContain("项目级 · " + path)
  const text = document.querySelector<HTMLTextAreaElement>("dialog textarea")!
  text.value = "  after\n中文\n"
  button("保存").click()
  expect(text.readOnly).toBe(true)
  expect(operations()).toEqual(["list", "attach", "inventory", "instruction-file"])
  button("取消").click()
  await flush()
  expect(text.readOnly).toBe(false)
  call.mockResolvedValueOnce({ path }).mockResolvedValueOnce(listing)
  button("保存").click()
  button("确定").click()
  await flush()
  expect(call.mock.calls.at(-2)?.[1]).toEqual({
    id: "pair-id",
    op: "instruction-file-save",
    args: { key: "codex/s", path, text: "  after\r\n中文\r\n" },
  })
  expect(operations().at(-1)).toBe("inventory")
  expect(text.isConnected).toBe(false)
  off()
})

test("missing files skip reads and unknown write outcomes preserve text without replay", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(listing).mockRejectedValueOnce(new Error("instruction-readback-failed"))
  button("指令文件").click()
  await flush()
  button("NEW.md").click()
  await flush()
  const text = document.querySelector<HTMLTextAreaElement>("dialog textarea")!
  text.value = "new content"
  button("保存").click()
  expect(document.body.textContent).toContain("创建此指令文件")
  button("确定").click()
  await flush()
  expect(document.body.textContent).toContain("勿重复保存")
  expect(text.value).toBe("new content")
  expect(button("保存").disabled).toBe(true)
  text.closest("dialog")!.dispatchEvent(new Event("cancel", { cancelable: true }))
  expect(document.body.textContent).toContain("放弃未保存的修改")
  button("取消").click()
  await flush()
  expect(button("保存").disabled).toBe(true)
  expect(operations()).toEqual(["list", "attach", "inventory", "instruction-file-save", "inventory"])
  off()
  expect(document.querySelector("dialog")).toBeNull()
})

test("an instruction containing a credential cannot be displayed or overwritten by a redacted copy", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(listing).mockResolvedValueOnce({ path, text: "token=fixture" })
  button("指令文件").click()
  await flush()
  button("AGENTS.md").click()
  await flush()
  expect(document.body.textContent).toContain("请在主机上编辑")
  expect(document.body.textContent).not.toContain("fixture")
  expect(document.querySelector("dialog textarea")).toBeNull()
  off()
})

test("disconnect retires a pending confirmation and prevents a stale save", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(listing)
  button("指令文件").click()
  await flush()
  button("NEW.md").click()
  await flush()
  button("保存").click()
  const save = button("确定")
  vi.mocked(onAgent).mock.calls[0][0]({ paired: "pair-id", data: { op: "disconnected" } })
  save.click()
  await flush()
  expect(document.querySelector("dialog")).toBeNull()
  expect(operations()).not.toContain("instruction-file-save")
  off()
})

test("a late target snapshot cannot reopen a disconnected session or submit its draft", async () => {
  const off = await mount()
  call.mockResolvedValueOnce(packet)
  button("交接草稿").click()
  await flush()
  let answer!: () => void
  call.mockImplementationOnce(
    () =>
      new Promise(resolve => {
        answer = () => resolve({ ...session, key: "claude/t", backendId: "claude", sessionId: "t" })
      }),
  )
  button("在新会话中打开草稿").click()
  vi.mocked(onAgent).mock.calls[0][0]({ paired: "pair-id", data: { op: "disconnected" } })
  answer()
  await flush()
  expect(document.querySelector("dialog, main textarea")).toBeNull()
  expect(operations()).toEqual(["list", "attach", "handoff", "open"])
  off()
})
