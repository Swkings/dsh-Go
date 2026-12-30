// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"

vi.mock("@wailsio/runtime", () => import("./ohos"))

// Keep the generated bindings and ArkWeb transport, including cancellation.
// Label each synchronous send by its binding instead of copying Wails method IDs.
let method = ""
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", async original => {
  const bindings = await original<Record<string, (...args: unknown[]) => unknown>>()
  return Object.fromEntries(
    Object.entries(bindings).map(([name, invoke]) => [
      name,
      (...args: unknown[]) => {
        method = name
        return invoke(...args)
      },
    ]),
  )
})

const receive = (frame: object) => window.dshReceive(JSON.stringify(frame))
const tick = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
function tool(label: string) {
  button("所有工具").click()
  ;[...document.querySelectorAll<HTMLButtonElement>(".tool-grid button")]
    .find(b => b.textContent === label)!
    .click()
}

afterEach(() => {
  delete window.dshBridge
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
  localStorage.clear()
  document.body.replaceChildren()
})

function mountDocument() {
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
}

function nativeHost() {
  const room = { sessionId: "daily", title: "Daily", updatedAt: 1 }
  const space = { workspaceId: "ws", path: "/work", title: "Work", sessionIds: [room.sessionId] }
  const local: Record<string, unknown> = {
    HasMobileEngine: false,
    PromptConnection: "1",
    TakeChatAlertClick: "",
    PendingReplay: "",
    LoadDrafts: { scope: "" },
    LoadSessionFolders: { scope: "cloud", folders: [] },
    LoadSessionSeen: { scope: "cloud", baseline: 1, seen: {} },
    LoadWorkspaceSelection: { scope: "cloud", workspaceId: "" },
    ReplyVersions: { forks: [], recent: [] },
    Sessions: [room],
  }
  const requests: { name: string; id: string; args: unknown[] }[] = []
  const cancelled: string[] = []
  window.dshBridge = {
    send(raw) {
      const { id, args, cancel } = JSON.parse(raw)
      if (cancel) cancelled.push(cancel)
      else if (method.includes("Cloud") || ["Backup", "Compaction", "Watch"].includes(method))
        requests.push({ name: method, id, args })
      else {
        receive({ id, result: local[method] ?? null })
        if (method === "Subscribe") {
          const [stream, route] = args
          const value =
            route === "sessions"
              ? { type: "ready", scope: "cloud" }
              : { type: "baseline", value: { items: [space] } }
          if (route === "sessions" || route === "workspace/follow")
            queueMicrotask(() => receive({ event: "tool:" + stream, data: { value } }))
        }
      }
      return true
    },
  }
  async function take(name: string, ...args: unknown[]) {
    await tick()
    const request = requests.shift()
    expect(request).toMatchObject({ name, args })
    return request!.id
  }
  async function reply(id: string, result: unknown) {
    receive({ id, result })
    await tick()
  }
  return { room, space, requests, cancelled, take, reply }
}

it("uses the ArkWeb account and tunnel for cloud sessions, workspace uploads and backups", async () => {
  mountDocument()
  const { room, space, requests, cancelled, take, reply } = nativeHost()
  const server = "https://server.test"
  const user = { server, deviceId: "mobile", account: "user@example.test", deviceName: "DSH Go" }
  const host = { id: "desk", name: "Office", fingerprint: "AABC1234", online: true, trust: "unpinned" }
  const connection = { name: host.name, dsh: true, target: "peer", transport: "relay" }

  await import("./main")
  expect(requests).toHaveLength(0)
  button("云端主机").click()
  await reply(await take("CloudState"), { user: { server } })
  button("用电脑配对码登录").click()
  const code = document.querySelector<HTMLInputElement>('dialog input[type="password"]')!
  code.value = "pair-fixture"
  button("核对主机身份").click()
  const preview = await take("CloudResolvePairing", server, user.deviceName, "pair-fixture")
  expect(code.value).toBe("")
  button("取消").click()
  await tick()
  expect(cancelled).toEqual([preview])

  const password = document.querySelector<HTMLInputElement>('.tool-page input[type="password"]')!
  document.querySelector<HTMLInputElement>('input[type="email"]')!.value = user.account
  const secret = crypto.randomUUID()
  password.value = secret
  button("登录").click()
  expect(password.value).toBe("")
  await reply(await take("CloudLogin", server, user.deviceName, user.account, secret), null)
  await reply(await take("CloudState"), { user })
  await reply(await take("CloudHosts"), [])
  button("刷新设备授权").click()
  await reply(await take("CloudRefresh", user.deviceId), null)
  await reply(await take("CloudState"), { user })
  await reply(await take("CloudHosts"), [host])
  button("连接").click()
  expect(document.querySelector("dialog")?.textContent).toContain("AABC 1234")
  expect(requests).toHaveLength(0)
  button("信任并连接").click()
  await reply(await take("ConnectCloud", host.id, host.fingerprint), connection)
  const watch = await take("WatchCloud", connection.target)
  expect(document.querySelector(".host-picker")?.textContent).toContain(host.name)
  await reply(watch, null)
  expect(button("重连").hidden).toBe(false)
  button("重连").click()
  await reply(await take("ReconnectCloud", connection.target), connection)
  const resumed = await take("WatchCloud", connection.target)
  button(room.title).click()
  await reply(await take("Watch", room.sessionId, -1, "1"), null)
  receive({ event: "chat", data: { type: "snapshot", sessionId: room.sessionId, scope: "mux", messages: [] } })
  await reply(await take("Compaction", room.sessionId, "mux", "resume"), { state: "idle" })

  tool("工作区")
  await reply(await take("CloudUploadTarget"), { id: connection.target, hostName: host.name })
  const uploadWatch = await take("WatchCloud", connection.target)
  button("上传文件").click()
  button("选择文件并上传").click()
  const upload = requests[0]
  await take("CloudUpload", connection.target, room.sessionId, expect.any(String))
  receive({ event: "cloudUpload:progress", data: { id: upload.args[2], percent: 45, committing: false } })
  expect(document.querySelector("dialog")?.textContent).toContain("45%")
  await reply(upload.id, { path: "./note.txt", bytes: 10 })
  expect(document.querySelector("dialog")?.textContent).toContain("./note.txt")
  document.querySelector("dialog")!.close()

  tool("对话备份")
  const catalog = {
    target: connection.target,
    host: host.name,
    canExport: true,
    canImport: true,
    backups: [],
    restores: [],
  }
  await reply(await take("Backup", { action: "list" }), catalog)
  expect(cancelled).toContain(uploadWatch)
  const backupWatch = await take("WatchCloud", connection.target)
  button("备份到本机").click()
  const backup = await take("Backup", {
    action: "export",
    target: connection.target,
    workspaceId: space.workspaceId,
    sessionId: "",
    titles: { daily: room.title },
  })
  receive({ event: "backup:progress", data: { saved: 1 } })
  expect(document.querySelector(".tool-page")?.textContent).toContain("已加密保存 1 条对话")
  const saved = { id: "copy", title: room.title, source: host.name, createdAt: 1, size: 42 }
  await reply(backup, { ...catalog, saved: 1, backups: [saved] })
  button("恢复").click()
  expect(document.querySelector("dialog")?.textContent).toContain("Office / Work")
  expect(requests).toHaveLength(0)
  button("确定").click()
  const restore = await take("Backup", {
    action: "restore",
    target: connection.target,
    workspaceId: space.workspaceId,
    id: saved.id,
    confirmed: true,
  })
  const result = { sessionId: "restored", backupId: saved.id, attached: true, sameHost: true, host: host.name }
  await reply(restore, { ...catalog, backups: [saved], restores: [result], result })
  expect(document.querySelector(".tool-page")?.textContent).toContain("已恢复对话 restored")

  tool("云端主机")
  await reply(await take("CloudState"), { user, connected: host.id })
  expect(cancelled).toContain(backupWatch)
  await reply(await take("CloudHosts"), [{ ...host, trust: "pinned" }])
  button("退出登录").click()
  button("确定").click()
  await reply(await take("CloudLogout", user.deviceId), { disconnected: true, revoked: true })
  await reply(resumed, null)
  expect(button("重连").hidden).toBe(true)
  expect(document.querySelector(".connect-cloud")).toBeTruthy()
  expect(document.querySelector(".session-row")).toBeNull()
  expect(requests).toHaveLength(0)
})
