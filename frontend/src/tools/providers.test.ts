// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { modelSettings } from "./models"
import { mountProviders } from "./providers"

const service = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  providers: vi.fn(),
  discoverProvider: vi.fn(),
  createProvider: vi.fn(),
  setProviderKey: vi.fn(),
  removeProviderKey: vi.fn(),
  removeProvider: vi.fn(),
  sessions: vi.fn(),
  credential: vi.fn(),
}))
const rpc = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ api: service, rpc }))

const profile = {
  id: "custom-ocean-2",
  name: "Ocean",
  baseURL: "https://service.invalid/v1",
  api: "openai-responses",
  models: [{ id: "deep" }],
  configured: false,
  keyWritable: true,
  removable: true,
}
const state = { revision: 8, writable: true, providers: [profile] }
const saved = { ...state, providers: [{ ...profile, configured: true }] }
const empty = { revision: 7, writable: true, providers: [] }
const host = "Lab"
const root = document.createElement("div")
const updated = vi.fn()
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const password = () => query<HTMLInputElement>("dialog input[type=password]")
const click = (selector: string) => query(selector).click()
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
let dispose: ReturnType<typeof modelSettings.mount>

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
  service.promptConnection.mockResolvedValue("17")
  root.replaceChildren()
  document.body.replaceChildren(root)
})
afterEach(async () => {
  dispose?.()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

async function open(initial: unknown = empty) {
  service.providers.mockResolvedValue(initial)
  dispose = mountProviders(root, host, updated)
  await settle()
}

function add(address = "https://service.invalid") {
  click(".provider-add")
  const base = query<HTMLInputElement>("dialog input[type=url]")
  base.value = address
  base.dispatchEvent(new Event("input"))
  return base
}

it("creates from handpicked models, then saves a separately entered key on the confirmed route only", async () => {
  await open()
  expect(service.providers).toHaveBeenCalledExactlyOnceWith("17")
  const base = add()
  query<HTMLInputElement>("dialog input[type=text]").value = " Ocean "
  const protocol = query<HTMLSelectElement>("dialog select")
  protocol.value = profile.api
  protocol.dispatchEvent(new Event("change"))
  click("dialog summary")
  expect(service.discoverProvider).not.toHaveBeenCalled()
  const secret = crypto.randomUUID()
  password().value = secret
  const model = { id: "deep", name: "Deep", contextWindow: 123, maxTokens: 9, input: ["image", "text"] }
  service.discoverProvider.mockResolvedValue({ baseURL: profile.baseURL, models: [model, { id: "skip" }] })
  click(".provider-discover")
  await settle()
  expect(service.discoverProvider).toHaveBeenCalledExactlyOnceWith(
    "17",
    profile.api,
    "https://service.invalid",
    secret,
  )
  expect(password().value).toBe("")
  expect(base.value).toBe(profile.baseURL)
  click(".provider-candidates input")
  query<HTMLTextAreaElement>("textarea").value = "extra\ndeep\nextra"
  service.createProvider.mockResolvedValue({ ...state, createdId: profile.id })
  click("dialog .primary")
  await settle()
  expect(service.createProvider).toHaveBeenCalledExactlyOnceWith("17", 7, {
    name: profile.name,
    api: profile.api,
    baseURL: profile.baseURL,
    models: [{ id: "extra" }, model],
  })
  expect(service.setProviderKey).not.toHaveBeenCalled()
  expect(query(".provider-key").textContent).toContain(host)
  expect(query(".provider-key").textContent).toContain(profile.baseURL)
  expect(password().value).toBe("")
  const second = crypto.randomUUID()
  password().value = second
  service.setProviderKey.mockRejectedValueOnce(new Error("provider/rejected"))
  click("dialog .primary")
  await settle()
  expect(password().value).toBe("")
  expect(service.setProviderKey).toHaveBeenCalledExactlyOnceWith("17", 8, profile.id, second)
  expect(query("dialog [role=alert]").textContent).toContain("拒绝")
  expect(root.textContent).toContain(profile.id)
  expect(document.body.innerHTML).not.toContain(secret)
  expect(document.body.innerHTML).not.toContain(second)
  service.setProviderKey.mockResolvedValue(saved)
  password().value = crypto.randomUUID()
  click("dialog .primary")
  await settle()
  expect(service.createProvider).toHaveBeenCalledOnce()
  expect(updated).toHaveBeenCalledTimes(2)
  expect(query("dialog")).toBeNull()
  expect(query(".provider-profile").textContent).toContain("主机已保存密钥")
})

it("does not require discovery or include a query password in manual setup", async () => {
  await open()
  const base = add(profile.baseURL)
  click("dialog .primary")
  expect(query("dialog [role=alert]").textContent).toContain("模型")
  password().value = crypto.randomUUID()
  query<HTMLTextAreaElement>("textarea").value = "  m1 \n m2  "
  service.createProvider.mockRejectedValue(new Error("provider/invalid"))
  click("dialog .primary")
  await settle()
  expect(service.createProvider).toHaveBeenCalledExactlyOnceWith("17", 7, {
    name: "",
    api: "openai-completions",
    baseURL: base.value,
    models: [{ id: "m1" }, { id: "m2" }],
  })
  expect(service.discoverProvider).not.toHaveBeenCalled()
  expect(password().value).toBe("")
  expect(query("dialog [role=alert]").textContent).toContain("协议")
})

it("clears keys and model choices on target changes and drops a late result even after switching back", async () => {
  await open()
  const base = add()
  const key = password()
  key.value = crypto.randomUUID()
  const protocol = query<HTMLSelectElement>("dialog select")
  protocol.value = "anthropic-messages"
  protocol.dispatchEvent(new Event("change"))
  expect(key.value).toBe("")
  service.discoverProvider.mockResolvedValueOnce({ baseURL: base.value, models: profile.models })
  click(".provider-discover")
  await settle()
  expect(service.discoverProvider).toHaveBeenCalledExactlyOnceWith("17", protocol.value, base.value, "")
  click(".provider-candidates input")
  key.value = crypto.randomUUID()
  base.value = "https://other.invalid"
  base.dispatchEvent(new Event("input"))
  expect(key.value).toBe("")
  expect(query(".provider-candidates input")).toBeNull()
  let finish!: (value: unknown) => void
  service.discoverProvider.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  click(".provider-discover")
  await settle()
  for (const target of ["https://third.invalid", "https://other.invalid"]) {
    base.value = target
    base.dispatchEvent(new Event("input"))
  }
  finish({ baseURL: profile.baseURL, models: profile.models })
  await settle()
  expect(base.value).toBe("https://other.invalid")
  expect(query(".provider-candidates input")).toBeNull()
  click("dialog .primary")
  expect(service.createProvider).not.toHaveBeenCalled()
  key.value = crypto.randomUUID()
  dispose?.()
  expect(key.value).toBe("")
  expect(query("dialog")).toBeNull()
})

it("never transfers a key to a replacement host", async () => {
  await open(state)
  click(".provider-edit-key")
  const key = password()
  key.value = crypto.randomUUID()
  service.promptConnection.mockResolvedValue("18")
  click("dialog .primary")
  await settle()
  expect(service.setProviderKey).not.toHaveBeenCalled()
  expect(key.value).toBe("")
  expect(query("dialog")).toBeNull()
  expect(root.textContent).toContain("重新打开")
  click(".provider-settings button")
  await settle()
  expect(service.providers).toHaveBeenCalledOnce()
})

it("closing during a connection check cancels discovery before transmission", async () => {
  await open()
  add()
  password().value = crypto.randomUUID()
  click(".provider-discover")
  query<HTMLDialogElement>("dialog").close()
  await settle()
  expect(service.discoverProvider).not.toHaveBeenCalled()
})

it("hides discovery diagnostics and leaves repeated endpoint suffixes for the host to strip only once", async () => {
  await open()
  const address = "https://service.invalid/chat/completions/chat/completions"
  const base = add(address)
  const marker = crypto.randomUUID()
  password().value = marker
  service.discoverProvider.mockRejectedValueOnce(new Error(marker)).mockResolvedValueOnce({
    baseURL: "https://service.invalid/chat/completions",
    models: profile.models,
  })
  click(".provider-discover")
  await settle()
  expect(query("dialog [role=alert]").textContent).toContain("无法获取模型")
  expect(document.body.textContent).not.toContain(marker)
  click(".provider-discover")
  await settle()
  expect(service.discoverProvider).toHaveBeenLastCalledWith("17", "openai-completions", address, "")
  expect(base.value).toBe(address)
  click(".provider-candidates input")
  service.createProvider.mockResolvedValue(state)
  click("dialog .primary")
  await settle()
  expect(service.createProvider.mock.calls[0][2].baseURL).toBe(address)
})

it.each(["provider/conflict", "provider/unverified", "opaque host diagnostic"])(
  "requires another read after %s without replaying key writes",
  async reason => {
    await open(state)
    click(".provider-edit-key")
    password().value = crypto.randomUUID()
    service.setProviderKey.mockRejectedValue(new Error(reason))
    const submit = query("dialog .primary")
    submit.click()
    submit.click()
    await settle()
    expect(query(".provider-settings [role=alert]").textContent).toContain("刷新")
    expect(root.textContent).not.toContain(reason)
    expect(query(".provider-edit-key")).toBeNull()
    service.providers.mockResolvedValue(saved)
    click(".provider-settings button")
    await settle()
    expect(query(".provider-remove-key")).toBeTruthy()
    expect(service.setProviderKey).toHaveBeenCalledOnce()
  },
)

it("confirms each removal independently and never chains key deletion to route removal", async () => {
  await open(saved)
  click(".provider-remove-key")
  expect(service.removeProviderKey).not.toHaveBeenCalled()
  service.removeProviderKey.mockResolvedValue(state)
  click("dialog .danger")
  await settle()
  expect(service.removeProviderKey).toHaveBeenCalledExactlyOnceWith("17", 8, profile.id)
  expect(query(".provider-remove-key")).toBeNull()
  service.providers.mockResolvedValue({ ...saved, revision: 10 })
  click(".provider-settings button")
  await settle()
  click(".provider-remove")
  expect(query("dialog").textContent).toContain("不会删除密钥")
  expect(service.removeProvider).not.toHaveBeenCalled()
  service.removeProvider.mockResolvedValue({ ...empty, revision: 11 })
  click("dialog .danger")
  await settle()
  expect(service.removeProvider).toHaveBeenCalledExactlyOnceWith("17", 10, profile.id)
  expect(service.removeProviderKey).toHaveBeenCalledOnce()
  expect(query(".provider-profile")).toBeNull()
})

it("uses the current language and honors the read-only snapshot", async () => {
  await applyLanguage("en")
  await open({ ...saved, writable: false })
  expect(root.textContent).toContain(tr("服务商配置为只读。"))
  expect(query(".provider-add")).toBeNull()
  expect(query(".provider-profile button")).toBeNull()
  service.providers.mockResolvedValue({ ...state, providers: [{ ...profile, keyWritable: false }] })
  click(".provider-settings button")
  await settle()
  expect(query(".provider-edit-key")).toBeNull()
  click(".provider-remove")
  expect(query("dialog").textContent).toContain(tr("移除服务商不会删除密钥。如需删除，请先单独移除密钥。"))
})

it("keeps the existing catalog usable on an older host and drops credential-bearing URLs and errors", async () => {
  const marker = crypto.randomUUID()
  service.sessions.mockResolvedValue([])
  service.credential.mockResolvedValue({ configured: false, writable: false })
  service.providers.mockRejectedValue(new Error("provider/unavailable"))
  rpc.mockImplementation(async method => {
    switch (method) {
      case "models/catalog":
        return {
          groups: [{ id: "ocean", name: "Ocean", models: profile.models }],
          failures: [{ id: "offline", message: marker }],
        }
      case "llm/listConfigurableProviders":
        return [
          { displayName: "Ocean", defaultBaseURL: "https://user:" + marker + "@ocean.invalid/api/" + marker },
          { provider: "offline", error: marker },
        ]
      case "permissionPresets/catalog":
        return { options: [] }
    }
  })
  dispose = modelSettings.mount(root, { host } as ToolContext)
  await settle()
  expect(root.textContent).toContain("请检查主机版本")
  expect(root.textContent).toContain("https://ocean.invalid")
  expect(root.textContent).toContain("Ocean · deep")
  expect(root.textContent).not.toContain(marker)
})

it("refreshes both catalogs after a write and checks the exact model acknowledgement", async () => {
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(notice)
  service.sessions.mockResolvedValue([{ sessionId: "test" }])
  service.credential.mockResolvedValue({ writable: false })
  service.providers.mockResolvedValue(state)
  service.setProviderKey.mockResolvedValue(saved)
  let oldModels!: (value: unknown) => void
  let oldList!: (value: unknown) => void
  const previous = new Promise(resolve => (oldModels = resolve))
  const directory = new Promise(resolve => (oldList = resolve))
  let selected = "wrong"
  rpc.mockImplementation(async method => {
    const updated = service.setProviderKey.mock.calls.length
    switch (method) {
      case "permissionPresets/catalog":
        return { options: [] }
      case "models/catalog":
        return updated ? { groups: [profile] } : previous
      case "llm/listConfigurableProviders":
        return updated ? [{ displayName: "Fresh directory" }] : directory
      case "session/selectModel":
        return { selected: { provider: selected, model: "deep" } }
    }
  })
  dispose = modelSettings.mount(root, { host, sessionID: "test" } as ToolContext)
  await settle()
  click(".provider-edit-key")
  password().value = crypto.randomUUID()
  click("dialog .primary")
  await settle()
  oldModels({ groups: [] })
  oldList([{ displayName: "Stale directory" }])
  await settle()
  expect(root.textContent).toContain("Fresh directory")
  expect(root.textContent).not.toContain("Stale directory")
  expect(root.textContent).toContain("Ocean · deep")
  const models = query<HTMLSelectElement>('select[aria-label="选择模型"]')
  models.selectedIndex = 1
  const submit = models.parentElement!.querySelector("button")!
  submit.click()
  await settle()
  expect(notice.textContent).toContain("未返回所选模型")
  selected = profile.id
  submit.click()
  await settle()
  expect(notice.textContent).toContain("已切换到 deep")
})
