// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { mountClientVersion } from "./clientVersion"

const service = vi.hoisted(() => ({ DesktopClientVersion: vi.fn(), VerifyDesktopPackage: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const root = document.createElement("main")
const sha = "ab".repeat(32)
const name = "dsh-go_2.10.0_amd64.deb"
const input = () => root.querySelector("textarea")!
const choose = () => root.querySelector("button")!
const output = () => root.querySelector('[role="status"]')!.textContent

beforeEach(() => {
  vi.resetAllMocks()
  root.replaceChildren()
  document.body.replaceChildren(root)
  service.DesktopClientVersion.mockResolvedValue({ version: "2.9.0", platform: "linux", arch: "amd64", supported: true })
})

it.each([
  ["linux", "Linux", "amd64", "DEB", "tar.gz"],
  ["darwin", "macOS", "arm64", "ZIP", "DSH Go (Wails).app"],
  ["windows", "Windows", "amd64", "ZIP", "-setup.exe"],
])("identifies the client and gives offline %s instructions before the user chooses anything", async (platform, os, arch, a, b) => {
  service.DesktopClientVersion.mockResolvedValueOnce({ version: "2.9.0", platform, arch, supported: true })
  mountClientVersion(root)
  await vi.waitFor(() => expect(root.textContent).toContain("DSH Go (Wails) 2.9.0 · " + os + " · " + arch))
  for (const text of ["独立 Agent 主机", "独立渠道", "不能证明来源可信", a, b]) expect(root.textContent).toContain(text)
  expect(root.textContent?.includes("DMG")).toBe(platform === "darwin")
  expect(root.textContent?.includes("AppImage")).toBe(platform === "linux")
  expect(root.querySelector("a")).toBeNull()
  expect(service.VerifyDesktopPackage).not.toHaveBeenCalled()
})

it("checks a Linux AppImage in place and explains how to run it without replacing Flutter", async () => {
  mountClientVersion(root)
  await vi.waitFor(() => expect(input()).toBeTruthy())
  const guide = root.querySelector("details")!
  expect(guide.textContent).toContain("普通用户")
  expect(guide.textContent).toContain("请勿覆盖旧版 Flutter 客户端")
  const image = "dsh-go-2.10.0-linux-amd64.AppImage"
  service.VerifyDesktopPackage.mockResolvedValueOnce({ matched: true, comparison: 1, name: image, version: "2.10.0" })
  input().value = sha + "  " + image
  choose().click()
  await vi.waitFor(() => expect(output()).toContain("SHA-256 匹配。"))
  expect(service.VerifyDesktopPackage).toHaveBeenCalledExactlyOnceWith(sha + "  " + image)
  expect(output()).toContain(image)
  expect(root.querySelectorAll("button")).toHaveLength(1)
})

it("requires a single digest or checksum line, clears old results on edits and handles cancellation", async () => {
  mountClientVersion(root)
  await vi.waitFor(() => expect(input()).toBeTruthy())
  for (const bad of ["", sha.slice(1), "x".repeat(64), sha + "\n" + sha]) {
    input().value = bad
    choose().click()
    expect(output()).toContain("64 位")
  }
  expect(service.VerifyDesktopPackage).not.toHaveBeenCalled()
  service.VerifyDesktopPackage.mockResolvedValueOnce({ matched: true, comparison: 1, name, version: "2.10.0" })
  input().value = sha + "  " + name + "\n"
  input().dispatchEvent(new Event("input"))
  expect(service.VerifyDesktopPackage).not.toHaveBeenCalled()
  choose().click()
  choose().click()
  expect(choose().disabled && input().disabled).toBe(true)
  expect(service.VerifyDesktopPackage).toHaveBeenCalledExactlyOnceWith(sha + "  " + name)
  await vi.waitFor(() => expect(output()).toContain("SHA-256 匹配。"))
  expect(output()).toContain(name)
  expect(output()).toContain("文件名版本 2.10.0 高于当前版本")
  input().value = sha
  input().dispatchEvent(new Event("input"))
  expect(output()).toBe("")
  service.VerifyDesktopPackage.mockResolvedValueOnce(null)
  choose().click()
  await vi.waitFor(() => expect(choose().disabled).toBe(false))
  expect(output()).toBe("")
})

it("reports a mismatch independently of the filename version and never asserts that a build is current", async () => {
  mountClientVersion(root)
  await vi.waitFor(() => expect(input()).toBeTruthy())
  input().value = sha
  for (const comparison of [0, -1]) {
    const version = comparison === 0 ? "2.9.0" : "2.8.0"
    service.VerifyDesktopPackage.mockResolvedValueOnce({ matched: false, comparison, name: name.replace("2.10.0", version), version })
    choose().click()
    await vi.waitFor(() => expect(output()).toContain("不匹配，请勿使用"))
    expect(output()).toContain(comparison === 0 ? "相同" : "低于")
    expect(output()).not.toContain("最新")
  }
})

it("maps errors without exposing native paths, including wrong builds and filenames", async () => {
  mountClientVersion(root)
  await vi.waitFor(() => expect(input()).toBeTruthy())
  input().value = sha + " *" + name
  for (const [error, text] of [
    ["desktop-package/name", "保留原文件名"],
    ["desktop-package/digest", "64 位"],
    ["share/dialog", "无法打开文件选择器"],
    ["desktop-package/read", "确认下载已完成"],
    ["private-path", "确认下载已完成"],
  ]) {
    service.VerifyDesktopPackage.mockRejectedValueOnce(new Error(error))
    choose().click()
    await vi.waitFor(() => expect(output()).toContain(text))
    expect(output()).not.toContain(error)
  }
})

it("omits verification controls on unsupported platforms and when the version is unavailable", async () => {
  service.DesktopClientVersion.mockResolvedValueOnce({ version: "2.9.0", platform: "linux", arch: "arm64", supported: false })
  mountClientVersion(root)
  await vi.waitFor(() => expect(root.textContent).toContain("当前平台暂不支持"))
  expect(root.textContent).toContain("arm64")
  service.DesktopClientVersion.mockRejectedValueOnce(new Error("private-path"))
  mountClientVersion(root)
  await vi.waitFor(() => expect(root.textContent).toContain("无法读取客户端版本"))
  expect(root.textContent).not.toContain("private-path")
  expect(root.querySelector("textarea,button")).toBeNull()
})

it("cancels an outstanding file read when leaving settings and drops late results", async () => {
  const cancel = vi.fn()
  let resolve!: (value: unknown) => void
  const promise = new Promise(done => { resolve = done })
  service.VerifyDesktopPackage.mockReturnValueOnce(Object.assign(promise, { cancel }))
  const dispose = mountClientVersion(root)
  await vi.waitFor(() => expect(input()).toBeTruthy())
  input().value = sha
  choose().click()
  dispose()
  expect(cancel).toHaveBeenCalledOnce()
  resolve({ matched: true, comparison: 1, name, version: "2.10.0" })
  await promise
  expect(root.textContent).not.toContain(name)
})
