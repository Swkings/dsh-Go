// @vitest-environment jsdom
import { readFileSync } from "node:fs"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import themes from "../../../internal/workshop/themes.json"
import whale from "../../../app/assets/pets/deepy-whale/pack.json"
import { startWorkshop, workshop } from "./workshop"
import { applyTheme, themeSample } from "./workshopTheme"
import { setPet, sprite } from "./workshopPet"
import type { Detail, Entry } from "./workshopModel"

const invoke = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Workshop: invoke }))
vi.mock("../api", () => ({ api: {} }))
const paper = themes.find(t => t.id === "paper")!
const item: Entry = {
  id: paper.id,
  kind: "theme",
  title: paper.title,
  author: "小海",
  description: paper.description,
  source: "",
  license: "MIT",
  tags: paper.tags,
  preview: false,
  installed: true,
  active: false,
  sha256: "paper",
  size: 1024,
  minApp: "",
  version: "1.0.0",
  builtin: true,
}
const image = "data:image/png;base64,aGVsbG8="
const fish: Detail = {
  entry: { ...item, id: whale.id, title: { zh: whale.name }, kind: "pet", sha256: "fish" },
  manifest: whale,
  assets: Object.fromEntries(Object.values(whale.animations).map(a => [a.sheet, image])),
}
const local: Detail = { entry: item, manifest: paper, assets: {} }
const online: Entry = {
  ...item,
  title: { zh: "薄雾" },
  id: "mist",
  sha256: "new",
  tags: ["山林"],
  installed: false,
  builtin: false,
}
const origin = "https://example.invalid"
let root: HTMLElement
let dispose: ReturnType<typeof workshop.mount>
let entries: Entry[]
let market: Entry[]
let active: Detail | undefined
let reduced = false
const changes = () =>
  invoke.mock.calls
    .map(call => call[0])
    .filter(cmd => ["apply", "install", "uninstall", "discard", "export"].includes(cmd.action))

function resolve(cmd: Record<string, unknown>) {
  switch (cmd.action) {
    case "library":
      return { origin, entries, canFiles: true }
    case "appearance":
      return { theme: active }
    case "list":
      return { origin, entries: market }
    case "preview":
      return { image }
    case "detail":
      return cmd.kind === "pet"
        ? fish
        : { ...local, entry: [...entries, ...market].find(e => e.sha256 === cmd.sha256) }
    case "install":
      entries = [{ ...online, installed: true }]
      return { ok: true }
    case "apply":
      active = cmd.id ? local : undefined
      entries = entries.map(e => ({ ...e, active: e.id === cmd.id }))
      return { ok: true }
    case "uninstall":
      entries = []
      return { ok: true }
    case "export":
    case "discard":
      return { ok: true }
    default:
      throw new Error("unexpected operation")
  }
}

beforeEach(() => {
  vi.useFakeTimers()
  reduced = false
  vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: reduced }))
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    if (this.open) {
      this.open = false
      this.dispatchEvent(new Event("close"))
    }
  }
  root = document.createElement("section")
  document.documentElement.lang = "zh-CN"
  document.documentElement.dataset.theme = "light"
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(root, notice)
  entries = [item, fish.entry]
  active = undefined
  market = [online]
  invoke.mockReset().mockImplementation(async cmd => resolve(cmd))
})
afterEach(() => {
  dispose?.()
  dispose = undefined
  applyTheme()
  setPet(undefined, vi.fn())
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const flush = () => vi.advanceTimersByTimeAsync(0)
async function mount() {
  dispose = workshop.mount(root, { notify: vi.fn() } as unknown as ToolContext)
  await flush()
}
async function click(label: string) {
  const scope = document.querySelector("dialog[open]") || document
  const button = Array.from(scope.querySelectorAll("button")).find(
    b => b.textContent === label && !b.closest("[hidden]"),
  )
  expect(button, label).toBeDefined()
  button!.click()
  await flush()
}
async function openCard() {
  document.querySelector<HTMLButtonElement>(".ws-tile")!.click()
  await flush()
}

it("启动只读本机状态，换肤追随明暗偏好，结束预览恢复上一套主题", async () => {
  await startWorkshop(vi.fn())
  expect(invoke).toHaveBeenCalledExactlyOnceWith({ action: "appearance" })
  await mount()
  expect(invoke.mock.calls.some(([cmd]) => cmd.action === "list")).toBe(false)
  await openCard()
  await click("深色")
  expect(document.documentElement.dataset.theme).toBe("light")
  await click("全窗口试看")
  const html = document.documentElement
  expect(html.style.getPropertyValue("--bg")).toBe(paper.palette.light.surface!.toLowerCase())
  expect(changes()).toEqual([])
  document.querySelector("dialog")!.close()
  expect(html.style.getPropertyValue("--bg")).toBe("")
  await openCard()
  expect(document.querySelector("dialog")!.textContent).not.toContain("卸载")
  await click("应用主题")
  expect(changes()).toEqual([{ action: "apply", kind: "theme", id: "paper", sha256: "paper" }])
  html.dataset.theme = "dark"
  await flush()
  expect(html.style.getPropertyValue("--bg")).toBe(paper.palette.dark.surface!.toLowerCase())
  await openCard()
  await click("恢复默认主题")
  expect(html.hasAttribute("data-workshop-theme")).toBe(false)
})

it("搜索、标签筛选与完整预览均不安装，点击安装才写入并刷新本机库", async () => {
  market = [online, { ...online, id: "cloud", title: { zh: "云" }, sha256: "cloud", tags: [] }]
  await mount()
  await click("发现")
  const search = root.querySelector<HTMLInputElement>("input[type=search]")!
  search.value = "山林 小海"
  search.dispatchEvent(new Event("input"))
  await flush()
  expect(root.querySelectorAll(".ws-tile")).toHaveLength(1)
  await openCard()
  await click("下载并预览")
  expect(changes()).toEqual([])
  expect(invoke).toHaveBeenCalledWith({ action: "detail", local: false, kind: "theme", id: "mist", sha256: "new" })
  await click("下载并安装")
  expect(changes()).toEqual([{ action: "install", kind: "theme", id: "mist", sha256: "new" }])
  expect(root.textContent).toContain("薄雾")
  expect(document.documentElement.dataset.workshopTheme).toBeUndefined()
  await openCard()
  await click("导出 ZIP")
  expect(document.querySelector("dialog")?.textContent).toContain("已导出")
  await click("卸载")
  expect(changes().some(c => c.action === "uninstall")).toBe(false)
  await click("确认卸载")
  expect(root.querySelectorAll(".ws-tile")).toHaveLength(0)
})

it("离线缓存与已撤回作品均不能再次安装，来源不会成为可执行链接", async () => {
  await mount()
  const blocked = { ...online, source: "https://example.invalid/?token=privateValue", description: "<img src=x>" }
  invoke.mockResolvedValueOnce({ origin, entries: [blocked], stale: true, generatedAt: "2026-02-19T00:00:00Z" })
  await click("发现")
  expect(root.textContent).toContain("缓存")
  await openCard()
  let d = document.querySelector("dialog")!
  expect(d.querySelector("a,img")).toBeNull()
  expect(d.textContent).not.toContain("privateValue")
  expect(d.textContent).not.toContain("下载并安装")
  d.close()
  market = [{ ...blocked, unavailable: "workshop_version_withdrawn" }]
  await click("刷新")
  await openCard()
  d = document.querySelector("dialog")!
  expect(d.textContent).toContain("已经撤回")
  expect(d.textContent).not.toContain("下载并安装")
})

it("导入同名包先预览，取消释放暂存，覆盖确认绑定新快照和本机原摘要", async () => {
  entries = [{ ...online, sha256: "old", installed: true }]
  await mount()
  const staged = { ...local, entry: { ...online, installedHash: "old" }, importId: "staged" }
  invoke.mockResolvedValueOnce(staged)
  await click("导入 ZIP")
  expect(document.querySelector(".ws-theme")).toBeTruthy()
  document.querySelector("dialog")!.close()
  expect(changes()).toEqual([{ action: "discard", importId: "staged" }])
  invoke.mockResolvedValueOnce({ ...staged, importId: "second" })
  await click("导入 ZIP")
  await click("更新或替换")
  expect(changes()).toHaveLength(1)
  await click("确认替换")
  expect(changes().at(-1)).toEqual({ action: "install", replace: true, installedHash: "old", importId: "second" })
})

it("本机文件能力按平台隐藏，加载失败仍可刷新", async () => {
  invoke.mockRejectedValueOnce(new Error("workshop_storage"))
  await mount()
  expect(root.textContent).toContain("无法读写")
  invoke.mockResolvedValueOnce({ origin, entries: [online], canFiles: false })
  await click("刷新")
  expect(Array.from(root.querySelectorAll("button")).find(b => b.textContent === "导入 ZIP")?.hidden).toBe(true)
  await openCard()
  expect(document.querySelector("dialog")?.textContent).not.toContain("导出 ZIP")
})

it("主题隔离远端资源并保护低对比度文本", () => {
  const sample = themeSample(
    {
      ...local,
      manifest: {
        palette: { light: { surface: "#ffffff", onSurface: "#fffefe", primary: "url(https://example.invalid)" } },
        surfaces: { backdropImage: "look.png" },
      },
      assets: { "look.png": "https://example.invalid/image.png" },
    },
    false,
  )
  expect(sample.getAttribute("style")).not.toContain("example.invalid")
  const hex = sample.style.getPropertyValue("--ink").slice(1)
  const brightness = hex.match(/../g)!.map(x => ((parseInt(x, 16) / 255 + 0.055) / 1.055) ** 2.4)
  expect(
    1.05 / (brightness[0] * 0.2126 + brightness[1] * 0.7152 + brightness[2] * 0.0722 + 0.05),
  ).toBeGreaterThanOrEqual(4.5)
})

it("使用内置精灵表帧时长和裁切，隐身与减少动效时停止计时", async () => {
  const life = new AbortController()
  const { stage } = sprite(fish, life.signal)
  const img = stage.querySelector("img")!
  expect(img.dataset.sheet).toBe("idle.png")
  const first = img.style.left
  await vi.advanceTimersByTimeAsync(whale.animations.idle.frames[0].ms)
  expect(img.style.left).not.toBe(first)
  life.abort()
  const last = img.style.left
  await vi.advanceTimersByTimeAsync(500)
  expect(img.style.left).toBe(last)
  reduced = true
  const fixed = sprite(fish, new AbortController().signal)
  await vi.advanceTimersByTimeAsync(500)
  expect(fixed.stage.querySelector("img")!.style.left).toBe(first)
})

it("当前对话忙闲事件只改变桌宠动作，不发送内容", async () => {
  invoke.mockResolvedValueOnce({ pet: fish })
  await startWorkshop(vi.fn())
  const image = document.querySelector<HTMLImageElement>(".ws-friend img")!
  document.dispatchEvent(new CustomEvent("workshop:busy", { detail: true }))
  expect(image.dataset.sheet).toBe(whale.animations.typing.sheet)
  document.dispatchEvent(new CustomEvent("workshop:busy", { detail: false }))
  expect(image.dataset.sheet).toBe(whale.animations.idle.sheet)
  expect(invoke).toHaveBeenCalledTimes(1)
})

it("引用和多行输入抬高桌宠，拖放后仍避开回到底部按钮，退出对话后恢复位置", () => {
  let layout!: () => void
  const disconnect = vi.fn()
  const observe = vi.fn()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(callback: () => void) {
        layout = callback
      }
      observe = observe
      disconnect = disconnect
    },
  )
  root.className = "chat"
  root.innerHTML = '<div class="dock"><button class="icon-button"></button></div>'
  const dock = root.firstElementChild!
  const jump = dock.firstElementChild!
  dock.getBoundingClientRect = () => new DOMRect(13, innerHeight - 178, 294, 178)
  setPet(fish, vi.fn())
  const friend = document.querySelector<HTMLButtonElement>(".ws-friend")!
  const bottom = () => friend.style.getPropertyValue("--ws-bottom")
  friend.getBoundingClientRect = () => new DOMRect(220, 300, 86, 86)
  Object.defineProperty(friend, "offsetHeight", { value: 86 })
  expect(observe).toHaveBeenCalledWith(dock)
  expect(observe).toHaveBeenCalledWith(jump)
  layout()
  expect(bottom()).toBe("184px")
  dock.getBoundingClientRect = () => new DOMRect(13, innerHeight - 248, 294, 248)
  layout()
  expect(bottom()).toBe("254px")

  jump.getBoundingClientRect = () => new DOMRect(143, innerHeight - 290, 34, 34)
  friend.setPointerCapture = vi.fn()
  friend.dispatchEvent(new PointerEvent("pointerdown", { isPrimary: true, clientX: 263, clientY: 343 }))
  friend.getBoundingClientRect = () => new DOMRect(117, 300, 86, 86)
  friend.dispatchEvent(new PointerEvent("pointermove", { isPrimary: true, clientX: 160, clientY: innerHeight }))
  friend.dispatchEvent(new PointerEvent("lostpointercapture"))
  expect(bottom()).toBe("296px")
  dock.getBoundingClientRect = jump.getBoundingClientRect = () => new DOMRect()
  layout()
  expect(bottom()).toBe("0px")
  localStorage.removeItem("dsh-go.pet.position")
  setPet(undefined, vi.fn())
  expect(disconnect).toHaveBeenCalledOnce()
})

it("指令和引用菜单打开时桌宠停止接收点击，关闭后恢复", () => {
  const style = document.createElement("style")
  style.textContent = readFileSync(`${import.meta.dirname}/workshop.css`, "utf8")
  root.append(style)
  const dock = document.createElement("div")
  dock.className = "dock"
  root.append(dock)
  setPet(fish, vi.fn())
  const friend = document.querySelector(".ws-friend")!
  for (const menu of ["slash", "references"]) {
    dock.innerHTML = `<div class="${menu}"></div>`
    expect(getComputedStyle(friend).visibility).toBe("hidden")
    dock.firstElementChild!.setAttribute("hidden", "")
    expect(getComputedStyle(friend).visibility).toBe("visible")
  }
})
