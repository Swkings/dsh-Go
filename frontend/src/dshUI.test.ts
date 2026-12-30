// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { Chat } from "./chat"
import type { ChatEvent } from "./api"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage } from "./i18n"
import { markdown } from "./ui"

const api = vi.hoisted(() => ({
  watch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  unwatch: vi.fn(),
  onChat: vi.fn(),
  send: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const metric = { type: "metric", label: "趋势", value: 12345.678, caption: "本周", tone: "success" }
const ticks = "\x60\x60\x60"
const fence = (json: unknown, marker = ticks) => marker + "dsh-ui\n" + JSON.stringify(json) + "\n" + marker

afterEach(async () => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

it("renders committed assistant fences, leaving drafts, users, tools and other Markdown unchanged", () => {
  let emit!: (event: ChatEvent) => void
  api.onChat.mockImplementation(fn => {
    emit = fn
  })
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.open("a")
  const text = fence(metric)
  const message = { text, role: "assistant", seq: 4, reasoning: "private notes" }
  const messages = ["user", "tool", "system"].map((role, i) => ({ role, text, seq: i + 1 }))
  const target = { scope: "s", sessionId: "a" }
  emit({ ...target, type: "snapshot", messages: [...messages] })
  expect(chat.root.querySelector(".dsh-ui-card")).toBeNull()
  expect(markdown(text).querySelector(".dsh-ui-card")).toBeNull()
  for (const line of [text.slice(0, -3), text]) {
    emit({ ...target, type: "draft", message: { ...message, text: line, seq: -1 } })
    expect(chat.root.querySelector(".streaming .message > .plain")?.textContent).toBe(line)
    expect(chat.root.querySelector(".dsh-ui-card")).toBeNull()
  }
  emit({ ...target, type: "append", message })
  expect(chat.root.querySelectorAll(".message.assistant .dsh-ui-card")).toHaveLength(1)
  expect(chat.root.querySelector(".streaming .message > .plain")).toBeNull()
  chat.root.querySelector<HTMLDetailsElement>(".dsh-ui-source")!.open = true
  emit({ ...target, type: "snapshot", messages: [...messages, message] })
  expect(chat.root.querySelector(".assistant > details[open]")).toBeNull()
  expect(chat.root.querySelector(".dsh-ui-source[open]")).not.toBeNull()
  expect(chat.root.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
  expect(api.send).not.toHaveBeenCalled()
})

it("keeps surrounding text and copyable code, rendering only closed Markdown fences", () => {
  const raw = JSON.stringify(metric)
  const code = ticks + "json\n" + raw + "\n" + ticks
  const text = ["Before", code, fence(metric), fence(metric, "~~~"), "After", ticks + "dsh-ui\n" + raw].join(
    "\n\n",
  )
  const body = assistantMarkdown(text)
  expect(body.firstElementChild?.textContent).toBe("Before")
  expect(body.textContent).toContain("After")
  expect(body.querySelectorAll(".dsh-ui-card")).toHaveLength(2)
  expect(body.querySelectorAll(".dsh-ui-source pre button")).toHaveLength(2)
  expect(body.querySelector(".dsh-ui-source code")?.textContent?.trim()).toBe(raw)
  expect(body.querySelectorAll(":scope > pre")).toHaveLength(2)
  expect(body.querySelector(":scope > pre > code.language-json")).not.toBeNull()
  expect(body.querySelector(":scope > pre > code.language-dsh-ui")).not.toBeNull()
  expect(assistantMarkdown(fence(metric, ticks + "\x60").slice(0, -1)).querySelector(".dsh-ui-card")).toBeNull()
})

it("supports original layouts, typed metrics, Markdown text, callouts, aliases and comparison pairs", () => {
  const body = assistantMarkdown(
    fence({
      type: "stack",
      title: "项目",
      children: {
        item: [
          { type: "text", text: "**状态**" },
          { type: "row", children: [metric, { type: "metric", label: "通过", value: false }] },
          {
            type: "steps",
            items: [
              { title: "一", status: "completed" },
              { label: "二", status: "running", detail: "检查" },
              { label: "三", status: "blocked" },
              "四",
            ],
          },
          { type: "callout", tone: "caution", text: "继续检查" },
          {
            type: "compare",
            items: [
              { title: "A", badge: "推荐", rows: { 大小: 4 } },
              { title: "B", rows: [["大小", 6], { name: "数目", value: 1 }] },
            ],
          },
        ],
      },
    }),
  )
  const values = (selector: string) => [...body.querySelectorAll(selector)].map(el => el.textContent)
  expect(values(".dsh-ui-title")).toEqual(["项目"])
  expect(values(".dsh-ui-stack > .markdown strong")).toEqual(["状态"])
  expect(values(".dsh-ui-row .dsh-ui-metric strong")).toEqual(["12,345.68", "否"])
  expect(values(".dsh-ui-steps li > span")).toEqual(["已完成", "进行中", "失败", "待开始"])
  expect(values(".dsh-ui-steps small")).toEqual(["检查"])
  expect(values(".dsh-ui-callout[data-tone=warn] p")).toEqual(["继续检查"])
  expect(values(".dsh-ui-compare dd")).toEqual(["4", "6", "1"])
})

it("renders tables inside a root list, with explicit or inferred alignment, empty cells and localized labels", async () => {
  await applyLanguage("en")
  const body = assistantMarkdown(
    fence([
      {
        type: "table",
        columns: [{ label: "Name", align: "left" }, "Total", { label: "ID", align: "end" }],
        rows: [
          ["A", 11, "X"],
          ["B", null],
        ],
      },
      { type: "metric", label: "Pass", value: true },
    ]),
  )
  expect(body.querySelectorAll("th.numeric")).toHaveLength(2)
  expect(body.querySelectorAll("tbody td")).toHaveLength(6)
  expect(body.querySelector("tbody tr:last-child td:last-child")?.textContent).toBe("")
  expect(body.querySelector(".dsh-ui-metric strong")?.textContent).toBe("Yes")
  expect(body.querySelector(".dsh-ui-source summary")?.textContent).toBe("Show original")
})

it("escapes untrusted values, masks decoded credentials, and never makes nested cards or active resources", () => {
  const unsafe = "<img src=x onerror=alert(1)>"
  const nested = fence(metric)
  const body = assistantMarkdown(
    fence([
      { type: "metric", label: unsafe, value: "token=sample" },
      { type: "text", text: unsafe + "\n\n[link](https://example.invalid/) ![alt](bad)\n\n" + nested },
      { type: "table", columns: [unsafe], rows: [["<script>alert(1)</script>"]] },
    ]).replace("token=", "token\\u003d"),
  )
  expect(body.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
  expect(body.querySelector(".dsh-ui-metric strong")?.textContent).toBe("token=••••••")
  expect(body.querySelector(".dsh-ui-metric small")?.textContent).toBe(unsafe)
  expect(body.querySelector("script, img, iframe, a, input, [onclick], [onerror]")).toBeNull()
  expect(api.send).not.toHaveBeenCalled()
})

it.each([
  "{",
  "null",
  JSON.stringify({ type: "unknown" }),
  JSON.stringify([metric, { type: "unknown" }]),
  JSON.stringify({ ...metric, action: { id: "a" } }),
  JSON.stringify({ ...metric, value: { "=": "data.n()" } }),
  JSON.stringify({ type: "table", columns: ["a"], rows: [["a", "b"]] }),
  JSON.stringify({ type: "steps", items: Array(13).fill("step") }),
  JSON.stringify({ type: "stack", children: Array(17).fill(metric) }),
  JSON.stringify(
    Array(6)
      .fill(0)
      .reduce(node => ({ type: "row", children: [node] }), metric),
  ),
  JSON.stringify({ type: "stack", children: Array(4).fill({ type: "row", children: Array(10).fill(metric) }) }),
  JSON.stringify({ ...metric, extra: "中".repeat(5500) }),
])("keeps malformed, dynamic or out-of-budget input as source (%#)", raw => {
  const body = assistantMarkdown(ticks + "dsh-ui\n" + raw + "\n" + ticks)
  expect(body.querySelector(".dsh-ui-card")).toBeNull()
  expect(body.querySelector("pre > code.language-dsh-ui")?.textContent?.trim()).toBe(raw)
  expect(body.querySelector("pre > button")).not.toBeNull()
})
