// @vitest-environment jsdom
import { beforeAll, beforeEach, afterEach, expect, it, vi } from "vitest"
import { whaleScene } from "./whaleScene"
import { frameSource, sceneData } from "./whaleSceneFrame"
import html from "../../../app/assets/whale_island/index.html?raw"
import { porch } from "./porch"
import type { ToolContext } from "../shell"

const run = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Porch: run }))
vi.mock("../api", () => ({ api: {} }))

const sample = {
  serialNo: 41309,
  dna: { theme: "forest_letter", defaultMood: "morning", login: "private", extra: "hidden" },
  login: "hidden-identity",
  accountId: "1234",
  verified: true,
}
const postMessage = vi.fn(),
  close = vi.fn()
const channel = {
  port1: {
    postMessage,
    close,
    onmessage: ({ data }: { data: unknown }) => {
      void data
    },
  },
  port2: {},
}
const deliver = (data: unknown) => channel.port1.onmessage({ data })
const frame = () => document.querySelector<HTMLIFrameElement>(".whale-stage iframe")!
const controls = () => document.querySelector<HTMLElement>(".whale-controls")!
const control = (label: string) => [...controls().querySelectorAll("button")].find(b => b.textContent === label)!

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
  vi.resetAllMocks()
  vi.useFakeTimers()
  vi.stubGlobal(
    "MessageChannel",
    class {
      port1 = channel.port1
      port2 = channel.port2
    },
  )
})
afterEach(() => {
  document.querySelector("dialog")?.close()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it("confines the bundled offline script and adapter with a fresh nonce and no outside dependencies", () => {
  const markup = frameSource(html)
  const doc = new DOMParser().parseFromString(markup, "text/html")
  const csp = doc.querySelector<HTMLMetaElement>('meta[http-equiv="Content-Security-Policy"]')!.content
  expect(csp).toContain("default-src 'none'")
  expect(csp).toContain("connect-src data: blob:")
  expect(csp).not.toMatch(/https?:|unsafe-eval/)
  expect(doc.scripts).toHaveLength(2)
  const nonce = doc.scripts[0].getAttribute("nonce")!
  expect(csp).toContain("script-src 'nonce-" + nonce + "'")
  expect(doc.scripts[1].getAttribute("nonce")).toBe(nonce)
  expect(frameSource(html)).not.toContain(nonce)
  expect(doc.querySelector("iframe,object,embed,script[src],link[href],a[href],form")).toBeNull()
  expect(doc.scripts[1].textContent).toContain("window.__WHALE_API__")
  expect(doc.scripts[1].textContent).not.toMatch(
    /window\.(top|parent|dshBridge|wails)|document\.cookie|localStorage|https:\/\//,
  )
  expect(doc.scripts[0].textContent).toContain("event.source !== parent")
})

it("transfers only public traits to that frame and updates the controls only after port acknowledgement", async () => {
  const dispose = whaleScene(sample)
  await vi.dynamicImportSettled()
  expect(frame().sandbox?.value ?? frame().getAttribute("sandbox")).toBe("allow-scripts")
  expect(frame().getAttribute("src")).toBeNull()
  expect(frame().referrerPolicy).toBe("no-referrer")
  expect(frame().srcdoc).not.toContain("41309")
  expect(frame().srcdoc).not.toContain(sample.login)
  if (frame().onload) frame().dispatchEvent(new Event("load"))
  expect(postMessage.mock.calls).toEqual([
    [{ type: "configure", serialNo: sample.serialNo, dna: { theme: "forest_letter", defaultMood: "morning" } }],
  ])
  window.dispatchEvent(new MessageEvent("message", { data: "ready" }))
  expect(controls().hidden).toBe(true)
  deliver("ready")
  deliver("morning")
  deliver("overview")
  expect(controls().hidden).toBe(false)
  expect(control("清晨").getAttribute("aria-pressed")).toBe("true")
  control("落日").click()
  expect(control("落日").getAttribute("aria-pressed")).toBe("false")
  expect(postMessage).toHaveBeenLastCalledWith("sunset")
  deliver("sunset")
  expect(control("落日").getAttribute("aria-pressed")).toBe("true")
  control("铭牌").click()
  expect(postMessage).toHaveBeenLastCalledWith("plaque")
  deliver("plaque")
  expect(control("铭牌").getAttribute("aria-pressed")).toBe("true")
  dispose()
  expect(frame()).toBeNull()
  expect(close).toHaveBeenCalledOnce()
  deliver("ready")
  expect(document.querySelector("dialog")).toBeNull()
})

it("does not expose untrusted styles, arbitrary selectors or a fake serial in preview", () => {
  expect(sceneData()).toEqual({ serialNo: null, dna: {} })
  expect(sceneData({ serialNo: 19, dna: { layout: "bad/path", theme: "<script>", extra: "text" } })).toEqual({
    serialNo: 19,
    dna: {},
  })
})

it("releases the scene on lost context and does not accept a later ready message", async () => {
  whaleScene()
  await vi.dynamicImportSettled()
  deliver("ready")
  deliver("failed")
  deliver("ready")
  expect(document.body.textContent).toContain("无法加载")
  expect(frame()).toBeNull()
  expect(controls().hidden).toBe(true)
  expect(close).toHaveBeenCalledOnce()
})

it("times out the same way as the original stage and ignores a late import after disposal", async () => {
  const stop = whaleScene()
  stop()
  await vi.dynamicImportSettled()
  expect(frame()).toBeNull()
  whaleScene()
  await vi.dynamicImportSettled()
  vi.advanceTimersByTime(25000)
  expect(document.body.textContent).toContain("无法加载")
  expect(frame()).toBeNull()
})

it("opens only attested neighbor and postcard islands, never calls the network and closes with Porch", async () => {
  const card = {
    fishId: "peer",
    fishName: "彩",
    island: { serialNo: sample.serialNo, dna: sample.dna },
    githubLogin: sample.login,
  }
  run.mockResolvedValueOnce({
    fishId: "local",
    neighbors: [
      { card, pairedAt: 5000 },
      { card: { ...card, fishId: "other", island: undefined }, pairedAt: 4000 },
    ],
    postcards: [
      {
        id: "letter",
        kind: "received",
        guest: card,
        host: { fishId: "mine", fishName: "海" },
        at: 6000,
        report: "回来啦",
        read: true,
        transcript: [],
      },
    ],
  })
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  const dispose = porch.mount(root, {} as ToolContext)
  await vi.advanceTimersByTimeAsync(0)
  const links = () => [...document.querySelectorAll("button")].filter(b => b.textContent === "查看鲸屿")
  root.querySelector<HTMLButtonElement>(".porch-post")!.click()
  links()[0].click()
  await vi.dynamicImportSettled()
  expect(frame().title).toContain(String(sample.serialNo))
  document.querySelector<HTMLDialogElement>(".whale-scene")!.close()
  document.querySelector("dialog")!.close()
  const neighbor = [...root.querySelectorAll("button")].find(b => b.textContent === "邻居")!
  neighbor.click()
  expect(links()).toHaveLength(1)
  links()[0].click()
  await vi.dynamicImportSettled()
  expect(frame().title).toContain(String(sample.serialNo))
  expect(document.body.textContent).not.toContain(sample.login)
  expect(run.mock.calls).toEqual([["state", {}]])
  dispose?.()
  expect(frame()).toBeNull()
  expect(document.querySelector("dialog")).toBeNull()
})
