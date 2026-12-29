import {
  DesktopClientVersion,
  VerifyDesktopPackage,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { button, el } from "../ui"
import { card } from "./common"

function updateSteps(platform: string) {
  if (platform === "windows")
    return tr("完全退出客户端。安装版运行新的 -setup.exe，便携版将 ZIP 解压到新文件夹并从那里启动。")
  if (platform === "darwin")
    return tr(
      "退出客户端，打开对应架构的 DMG 或解压 ZIP。将 DSH Go (Wails).app 拖入「应用程序」，替换同名应用后再启动。",
    )
  return tr(
    "完全退出 Wails 客户端。用系统软件包管理器更新 DEB。将 tar.gz 解压到新目录后启动。使用 AppImage 时，将新文件放在个人目录，允许执行后以普通用户启动。请勿覆盖旧版 Flutter 客户端。",
  )
}

function failure(error: unknown) {
  switch (error instanceof Error ? error.message : String(error)) {
    case "desktop-package/digest":
      return tr("请粘贴 64 位十六进制 SHA-256 或一行 sha256sum。")
    case "desktop-package/name":
      return tr("请选择适用于当前系统和架构的 Wails 包，保留原文件名并核对摘要行中的名称。")
    case "share/dialog":
      return tr("无法打开文件选择器。")
    default:
      return tr("无法核对文件。请确认下载已完成且文件可读，再试一次。")
  }
}

export function mountClientVersion(root: HTMLElement) {
  const panel = card(tr("桌面客户端版本"))
  const info = el("p", "desktop-client-version", tr("正在读取…"))
  panel.append(info)
  root.append(panel)
  let closed = false
  let pending: ReturnType<typeof VerifyDesktopPackage> | undefined

  async function load() {
    const { version, platform, arch, supported } = await DesktopClientVersion()
    if (closed) return
    const platforms: Record<string, string> = { windows: "Windows", darwin: "macOS", linux: "Linux" }
    info.textContent = "DSH Go (Wails) " + version + " · " + (platforms[platform] || platform) + " · " + arch
    if (!supported) {
      panel.append(el("p", "muted", tr("当前平台暂不支持核对客户端安装包。")))
      return
    }
    const guide = el("details")
    guide.append(el("summary", "", tr("手动更新客户端")), el("p", "", updateSteps(platform)))
    const label = el("label", "", tr("请粘贴 64 位十六进制 SHA-256 或一行 sha256sum。"))
    const input = el("textarea", "desktop-package-sha256")
    input.autocomplete = "off"
    input.spellcheck = false
    input.rows = 2
    input.style.width = "100%"
    label.style.display = "block"
    label.append(input)
    const choose = button(tr("选择安装包并核对"), undefined, "desktop-package-check")
    const result = el("p")
    result.setAttribute("role", "status")
    panel.append(
      el(
        "p",
        "muted",
        tr("仅在本机核对，不安装客户端，也不更新独立 Agent 主机。请从独立渠道获取摘要。匹配不能证明来源可信。"),
      ),
      label,
      choose,
      result,
      guide,
    )
    input.oninput = () => {
      result.textContent = ""
    }
    choose.onclick = async () => {
      const line = input.value.trim()
      if (!/^[a-fA-F0-9]{64}(?: [ *]\S+)?$/.test(line)) {
        result.className = "problem"
        result.textContent = tr("请粘贴 64 位十六进制 SHA-256 或一行 sha256sum。")
        input.focus()
        return
      }
      input.disabled = choose.disabled = true
      result.className = "muted"
      result.textContent = tr("正在读取…")
      try {
        pending = VerifyDesktopPackage(line)
        const file = await pending
        if (closed) return
        if (!file) {
          result.textContent = ""
          return
        }
        result.className = file.matched ? "" : "problem"
        const comparison =
          file.comparison > 0
            ? tr("文件名版本 {0} 高于当前版本。", file.version)
            : file.comparison < 0
              ? tr("文件名版本 {0} 低于当前版本。", file.version)
              : tr("文件名版本 {0} 与当前版本相同。", file.version)
        result.replaceChildren(
          el("strong", "", file.matched ? tr("SHA-256 匹配。") : tr("SHA-256 不匹配，请勿使用此文件。")),
          " " + file.name + " · " + comparison,
        )
      } catch (error) {
        if (closed) return
        result.className = "problem"
        result.textContent = failure(error)
      } finally {
        pending = undefined
        input.disabled = choose.disabled = false
      }
    }
  }
  void load().catch(() => {
    if (!closed) info.textContent = tr("无法读取客户端版本。")
  })
  return () => {
    closed = true
    void pending?.cancel()
  }
}
