// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernSearch: vi.fn(),
  TavernChange: vi.fn(),
  Live2D: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => {
    resolve = done
  })
  return { promise, resolve }
}

const scroll = vi.fn()
const write = vi.fn()
const hit = { node: 81, speaker: "林晚", text: "Go to the Cellar." }
const first = {
  id: "room",
  user: "User",
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 2, choices: [] }],
}
const loaded = {
  ...first,
  messages: [first.messages[0], { role: "assistant", content: hit.text }, { role: "user", content: "Later" }],
  branches: [first.branches[0], { node: hit.node, choices: [] }, { node: 95, choices: [] }],
}
const select = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const dialog = () => select<HTMLDialogElement>("dialog.tavern-search")
const input = () => select<HTMLInputElement>(".tavern-search input")
const find = (text: string, composing = false) => {
  input().value = text
  input().dispatchEvent(new InputEvent("input", { isComposing: composing }))
}
const advance = (ms = 250) => vi.advanceTimersByTimeAsync(ms)
let dispose: (() => void) | void

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  HTMLElement.prototype.scrollIntoView = scroll
  Object.defineProperty(navigator, "clipboard", { value: { writeText: write }, configurable: true })
})
beforeEach(async () => {
  vi.useFakeTimers()
  const root = document.createElement("section")
  document.body.append(root)
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernShelf.mockResolvedValue([
    {
      card: { id: "card", name: "Inn" },
      chats: [
        { id: "room", updatedAt: 1 },
        { id: "other", updatedAt: 2 },
      ],
    },
  ])
  service.TavernChat.mockResolvedValue(first)
  service.TavernSearch.mockResolvedValue([hit])
  dispose = tavern.mount(root, {} as ToolContext)
  await advance(0)
  select(".tavern-search-open").click()
  expect(document.activeElement).toBe(input())
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

test("debounces IME input and ignores a superseded request even during the next debounce", async () => {
  const slow = deferred<(typeof hit)[]>()
  const cancel = vi.fn()
  service.TavernSearch.mockReturnValueOnce(Object.assign(slow.promise, { cancel })).mockResolvedValueOnce([])
  find("cellar", true)
  await advance()
  expect(service.TavernSearch).not.toHaveBeenCalled()
  input().dispatchEvent(new CompositionEvent("compositionend"))
  await advance(249)
  expect(service.TavernSearch).not.toHaveBeenCalled()
  await advance(1)
  expect(service.TavernSearch).toHaveBeenCalledExactlyOnceWith("card", "room", "cellar")
  find("  码头  ")
  expect(cancel).toHaveBeenCalledOnce()
  slow.resolve([hit])
  await advance(1)
  expect(select(".tavern-search-hit")).toBeNull()
  await advance()
  expect(dialog().textContent).toContain("没有找到「码头」")
  find("")
  expect(dialog().textContent).toContain("本局全部分支")
  find("pending")
  dialog().close()
  await advance()
  expect(service.TavernSearch).toHaveBeenCalledTimes(2)
})

test.each([
  ["  演出\n甲  乙\t落幕  ", "甲  乙", "演出 ", "甲 乙", " 落幕"],
  ["A城\nB区在左侧；应去A城 B区右侧", "A城 B区", "A城 B区在左侧；应去", "A城 B区", "右侧"],
  ["前文🌊" + "雨".repeat(19) + "🌟到了", "🌟", "…🌊" + "雨".repeat(19), "🌟", "到了"],
  ["MÖWE从窗边飞过。", "möwe", "MÖWE从窗边飞过。", "", ""],
  ["MÖWE从窗边飞过。", "mÖwe", "", "MÖWE", "从窗边飞过。"],
  ["x.*[a]", " .* ", "x", ".*", "[a]"],
])("literal ASCII-folded excerpt: %s", async (text, query, before, match, after) => {
  service.TavernSearch.mockResolvedValue([{ ...hit, text, speaker: query }])
  find(query)
  await advance()
  const preview = select(".tavern-search-hit span")
  expect(preview.textContent).toBe(before + match + after)
  expect(preview.querySelector("mark")?.textContent ?? "").toBe(match)
})

test("a hit only previews plain text and copies the full message without selecting a branch", async () => {
  const text = "<a href='about:blank'>\n" + "雨".repeat(80) + " Cellar."
  service.TavernSearch.mockResolvedValue([
    { ...hit, text },
    { ...hit, node: 4 },
  ])
  find("cellar")
  await advance()
  expect(dialog().textContent).toContain("找到 2 条")
  select(".tavern-search-hit").click()
  expect(select(".tavern-search-whole").textContent).toBe(text)
  expect(select(".tavern-search-whole mark").textContent).toBe("Cellar")
  expect(dialog().querySelector("a")).toBeNull()
  expect(write).not.toHaveBeenCalled()
  select(".tavern-search-copy").click()
  await advance(0)
  expect(write).toHaveBeenCalledExactlyOnceWith(text)
  expect(select(".tavern-search [role=status]").textContent).toBe("已复制")
  expect(input().value).toBe("cellar")
  expect(service.TavernChange).not.toHaveBeenCalled()
})

test("masked labels and bodies stay masked when clipboard access fails", async () => {
  service.TavernSearch.mockResolvedValue([{ ...hit, speaker: "password=fixture", text: "cellar token=fixture" }])
  write.mockRejectedValue(new Error("fixture"))
  find("cellar")
  await advance()
  select(".tavern-search-hit").click()
  select(".tavern-search-copy").click()
  await advance(0)
  expect(write.mock.calls[0][0]).not.toContain("fixture")
  expect(dialog().textContent).not.toContain("fixture")
  expect(dialog().textContent).toContain("手动复制")
})

test.each(["same", "close", "other", "cover", "dispose", "missing"])(
  "jump selects by node and respects %s",
  async state => {
    const pending = deferred<typeof loaded>()
    service.TavernChange.mockReturnValue(pending.promise)
    const draft = select<HTMLTextAreaElement>(".tool-card textarea")
    draft.value = "not sent"
    find("cellar")
    await advance()
    select(".tavern-search-hit").click()
    expect(service.TavernChange).not.toHaveBeenCalled()
    const go = select(".tavern-search-go")
    go.click()
    go.click()
    expect(service.TavernChange).toHaveBeenCalledExactlyOnceWith("card", "room", 81, "select", "")
    if (state === "close") dialog().close()
    if (state === "cover") {
      const cover = [...document.querySelectorAll("button")].find(b => b.textContent === "编辑角色卡")
      cover!.click()
    }
    if (state === "dispose") dispose?.()
    if (state === "other") {
      const picker = select<HTMLSelectElement>("select[aria-label=选择酒馆对话]")
      picker.value = "other"
      picker.dispatchEvent(new Event("change"))
    }
    pending.resolve(state === "missing" ? first : loaded)
    await advance(0)
    if (state === "same") {
      expect(dialog()).toBeNull()
      const target = select(".tavern-bubble.tavern-jump")
      expect(target.dataset.node).toBe("81")
      expect(target.nextElementSibling?.textContent).toContain("Later")
      expect(scroll.mock.contexts).toEqual([target])
      expect(scroll).toHaveBeenCalledWith(expect.objectContaining({ block: "center" }))
      expect(draft.value).toBe("not sent")
      await advance(2000)
      expect(select(".tavern-jump")).toBeNull()
    } else {
      expect(scroll).not.toHaveBeenCalled()
      const committed = select(".tavern-bubble[data-node='81']")
      if (state === "close" || state === "cover") {
        expect(committed.textContent).toContain(hit.text)
        expect(draft.value).toBe("not sent")
        expect(select(".tavern-jump")).toBeNull()
      } else expect(committed).toBeNull()
      if (state === "missing") expect(dialog().textContent).toContain("无法定位")
      if (state === "cover") expect(select("dialog.tavern-editor[open]")).not.toBeNull()
    }
  },
)

test("disposal cancels pending search and rejects its late result", async () => {
  const search = deferred<(typeof hit)[]>()
  const cancel = vi.fn()
  service.TavernSearch.mockReturnValue(Object.assign(search.promise, { cancel }))
  find("late")
  await advance()
  const stale = dialog()
  dispose?.()
  expect(cancel).toHaveBeenCalledOnce()
  search.resolve([hit])
  await advance(0)
  expect(stale.querySelector(".tavern-search-hit")).toBeNull()
  expect(service.TavernChange).not.toHaveBeenCalled()
})
