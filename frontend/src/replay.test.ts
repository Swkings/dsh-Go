// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { reviewExport } from "./export"
import { replayReview } from "./replayReview"
import { mountReplay, replay } from "./tools/replay"
import type { Replay } from "../bindings/github.com/Swkings/dsh-Go/internal/share/models"
import type { ToolContext } from "./shell"
const api = vi.hoisted(() => ({ saveReplay: vi.fn(), openReplay: vi.fn(), decodeReplay: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))

const stamp = 1782201000000
const example: Replay = {
  v: 2,
  schema: 1,
  title: "Timeline",
  start: new Date(stamp).toISOString(),
  assets: {},
  tools: false,
  thinking: false,
  entries: [
    { type: "user", t: 0, text: "<dsh-note>hidden</dsh-note>\nQuestion" },
    { type: "reply", t: 1000, text: "Answer" },
    { type: "notice", t: 5000, text: "Last" },
  ],
}

beforeEach(() => {
  vi.resetAllMocks()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  document.body.innerHTML = '<div id="notice"></div>'
})

it("serializes only the editable and reviewed version of a conversation", async () => {
  reviewExport(
    "Chat /home/bob/work",
    [
      {
        seq: 1,
        time: stamp,
        role: "user",
        text: "<dsh-note>hidden</dsh-note>\nPrompt",
        attachments: [{ kind: "image", name: "photo.png", attachmentId: "opaque" }],
      },
      { seq: 2, time: stamp + 500, role: "tool", text: "sensitive result" },
      { seq: 3, time: stamp + 600, role: "assistant", reasoning: "private thought", text: "Answer" },
      { seq: 4, time: stamp + 900, role: "system", text: "Warning" },
    ],
    false,
  )
  const dialog = document.querySelector("dialog")!
  const format = dialog.querySelector("select")!
  format.value = "replay"
  format.dispatchEvent(new Event("change"))
  const checked = dialog.querySelector<HTMLInputElement>(".actions input")!
  const save = dialog.querySelector<HTMLButtonElement>("button.primary")!
  const fields = dialog.querySelectorAll("textarea")
  expect(fields.length).toBe(3)
  expect(fields[0].value).toBe("Prompt\nphoto.png")
  checked.click()
  fields[1].value = "Edited password=sample"
  fields[1].dispatchEvent(new Event("input", { bubbles: true }))
  expect(checked.checked).toBe(false)
  expect(format.disabled).toBe(true)
  checked.click()
  save.click()
  expect(api.saveReplay).not.toHaveBeenCalled()
  expect(fields[1].value).toBe("Edited password=••••••")
  checked.click()
  dialog.querySelectorAll<HTMLButtonElement>(".replay-review button")[2].click()
  expect(checked.checked).toBe(false)
  checked.click()
  api.saveReplay.mockResolvedValue(false)
  save.click()
  expect(api.saveReplay).toHaveBeenCalledExactlyOnceWith({
    start: example.start,
    title: "Chat ~/work",
    thinking: false,
    tools: false,
    entries: [
      { type: "user", t: 0, text: "Prompt\nphoto.png" },
      { type: "reply", t: 600, text: "Edited password=••••••" },
    ],
  })
})

it("matches completed tools to calls without leaking call IDs or unselected arguments", () => {
  const preview = replayReview(
    "Conversation",
    [
      { seq: 2, time: stamp, role: "tool", text: "run", toolStart: true, toolCallId: "a" },
      { seq: 3, time: stamp + 200, role: "tool", text: "result", toolFailed: true, toolCallId: "a" },
      { seq: 4, time: stamp + 250, role: "assistant", text: "Answer", reasoning: "Thought" },
    ],
    true,
    true,
  )
  expect(preview.review()!.entries).toEqual([
    { type: "tool", t: 200, name: "run", result: "result", status: "failed" },
    { type: "reply", t: 250, text: "Answer", think: "Thought" },
  ])
})

it("plays the original timeline, seeks, stops and releases timers", () => {
  vi.useFakeTimers()
  try {
    const parent = document.createElement("div")
    const stop = mountReplay(parent, example)
    const play = parent.querySelector<HTMLButtonElement>(".replay-controls button")!
    const progress = parent.querySelector("input")!
    expect(parent.textContent).toContain("Last")
    play.click()
    expect(parent.textContent).toContain("Question")
    expect(parent.textContent).not.toMatch(/hidden|Answer|Last/)
    vi.advanceTimersByTime(1000)
    expect(parent.textContent).toContain("Answer")
    progress.value = "1"
    progress.dispatchEvent(new Event("input"))
    expect(vi.getTimerCount()).toBe(0)
    play.click()
    stop()
    expect(vi.getTimerCount()).toBe(0)
  } finally {
    vi.useRealTimers()
  }
})

it("opens a local file as inert rows, without external navigation, scripts or raw secrets", async () => {
  const parent = document.createElement("div")
  const stop = replay.mount(parent, {} as ToolContext)
  const file = {
    ...example,
    entries: [
      { type: "tool", name: "inspect", args: "password=sample", t: 0 },
      { type: "reply", text: '<img src="https://invalid.test/a">[click](https://invalid.test/b)', t: 9 },
      { type: "user", images: [{ id: "missing", name: "photo" }], t: 10 },
      { type: "command", line: "/command", text: "line", t: 11 },
    ],
  }
  api.openReplay.mockResolvedValue(file)
  parent.querySelector("button")!.click()
  await vi.waitFor(() => expect(parent.textContent).toContain("photo"))
  expect(parent.textContent).not.toContain("sample")
  expect(parent.querySelector(".replay-body a,img,script,iframe")).toBeNull()
  if (stop) stop()
})

it("keeps a window of the last 80 entries and reveals earlier history on request", () => {
  const parent = document.createElement("div")
  const stop = mountReplay(parent, {
    ...example,
    entries: Array.from({ length: 142 }, (_, i) => ({ type: "notice", t: i, text: String(i) })),
  })
  expect(parent.querySelectorAll("article")).toHaveLength(80)
  parent.querySelector<HTMLButtonElement>(".replay-body button")!.click()
  expect(parent.querySelectorAll("article")).toHaveLength(142)
  stop()
})

it("renders inert charts only in assistant replies and preserves the decoded source", () => {
  const parent = document.createElement("div")
  const text = '~~~dsh-ui\n{"type":"chart","kind":"bar","categories":["A","B"],"values":[-2,3]}\n~~~'
  const stop = mountReplay(parent, {
    ...example,
    entries: [
      { type: "user", t: 0, text },
      { type: "reply", t: 1, text },
      { type: "tool", t: 2, result: text },
    ],
  })
  expect(parent.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
  expect(parent.querySelectorAll(".reply .dsh-ui-plot rect")).toHaveLength(2)
  expect(parent.querySelector(".reply .dsh-ui-source code")?.textContent).toContain("categories")
  expect(parent.querySelector(".user .plain")?.textContent).toBe(text)
  expect(parent.querySelector(".tool .plain")?.textContent).toBe(text)
  stop()
})
