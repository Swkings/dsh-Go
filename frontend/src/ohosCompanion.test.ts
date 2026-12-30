// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"

const api = vi.hoisted(() => ({
  connect: vi.fn(),
  disconnect: vi.fn(),
  hasMobileEngine: async () => false,
  onChat: vi.fn(),
  onReplyVersions: vi.fn(),
  promptConnection: async () => "1",
  replyVersions: vi.fn(async (_connection: string) => ({ forks: [], recent: [] })),
  sessions: async () => [],
  loadDrafts: async () => ({ scope: "" }),
  send: vi.fn(),
}))
const companion = vi.hoisted(() => vi.fn())
vi.mock("./api", async original => ({ ...(await original<typeof import("./api")>()), api }))
vi.mock("@wailsio/runtime", () => import("./ohos"))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", async original => ({
  ...(await original<object>()),
  Companion: companion,
  WatchAutoResume: async () => {},
}))

const title = () => document.querySelector(".page-title h1")!.textContent
const chat = () => document.querySelector<HTMLButtonElement>('nav [data-id="chat"]')!.click()
const tap = () => {
  window.dshCompanionPending = true
  window.dispatchEvent(new Event("dsh:open-companion"))
}
const states = () => companion.mock.calls.filter(([operation]) => operation === "state")

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  localStorage.clear()
  document.body.replaceChildren()
  delete window.dshCompanionPending
})

it("routes cold and warm card taps once through the regular connection UI without replacing drafts or dialogs", async () => {
  vi.stubEnv("MODE", "ohos")
  vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: true }))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  localStorage.setItem("dsh-go.language", "zh")
  document.body.innerHTML = '<div id="app"></div><div id="notice"></div>'
  companion.mockImplementation(async operation =>
    operation === "lightLoad"
      ? {
          revision: "",
          api: "anthropic-messages",
          baseURL: "https://api.deepseek.com/anthropic",
          model: "deepseek-flash",
          hasKey: false,
          lines: [],
          draft: "",
        }
      : operation === "state"
        ? {
            connection: "1",
            storeId: "home",
            revision: 1,
            asOf: 1000,
            state: { valence: 0.5, closeness: 0.6, energy: 0.7, activity: "idle" },
          }
        : { available: false },
  )
  api.connect.mockResolvedValue("Test host")
  tap()
  await import("./main")
  expect(window.dshCompanionPending).toBe(false)
  expect(title()).toBe("伙伴小屋")
  expect(companion).toHaveBeenCalledExactlyOnceWith("lightLoad", null)
  expect(states()).toHaveLength(0)
  expect(api.connect).not.toHaveBeenCalled()

  chat()
  const link = document.querySelector<HTMLInputElement>(".connect-link input")!
  link.value = "local fixture"
  tap()
  expect(document.querySelector(".connect-link input")).toBe(link)
  expect(link.value).toBe("local fixture")
  link.form!.requestSubmit()
  await vi.waitFor(() => expect(states()).toHaveLength(1))
  expect(api.connect).toHaveBeenCalledExactlyOnceWith("local fixture")
  expect(api.replyVersions).toHaveBeenCalledExactlyOnceWith("1")
  expect(title()).toBe("伙伴小屋")
  tap()
  expect(states()).toHaveLength(1)
  chat()
  const draft = document.querySelector<HTMLTextAreaElement>(".composer textarea")!
  draft.value = "still writing"
  draft.dispatchEvent(new Event("input"))
  window.dispatchEvent(new Event("dsh:open-companion"))
  expect(title()).toBe("新对话")
  document.querySelector<HTMLButtonElement>(".host-picker")!.click()
  const dialog = document.querySelector("dialog")!
  tap()
  tap()
  expect(dialog.open).toBe(true)
  expect(title()).toBe("新对话")
  expect(api.disconnect).not.toHaveBeenCalled()
  dialog.close()
  await vi.waitFor(() => expect(states()).toHaveLength(2))
  expect(window.dshCompanionPending).toBe(false)
  expect(title()).toBe("伙伴小屋")
  chat()
  expect(draft.isConnected).toBe(true)
  expect(draft.value).toBe("still writing")
  expect(api.send).not.toHaveBeenCalled()
})
