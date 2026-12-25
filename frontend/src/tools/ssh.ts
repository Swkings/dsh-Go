import { System } from "@wailsio/runtime"
import { Unplug } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { SSHProfile } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, errorText, modal } from "../ui"
import { action, card, confirmAction, field, row } from "./common"

const issues = translatedLabels({
  "ssh/invalid-profile": "请填写主机名、端口和用户名。",
  "ssh/invalid-hosts-file": "没有找到旧版 SSH 配置。请选择 JSON 或 Android 偏好设置 XML 文件。",
  "ssh/unknown-or-changed-host": "无法验证 SSH 主机指纹，已阻止连接。请通过其他渠道核实。",
  "ssh/known-hosts-unavailable": "请先用系统 SSH 核对指纹并保存到 known_hosts。",
  "ssh/password-required": "请填写必填项。",
  "ssh/handshake-failed": "SSH 登录失败，请检查主机和登录信息。",
  "ssh/agent-start-failed":
    "远端 Agent 主机无法启动。请检查是否已安装，并确认 SSH 环境可运行 Node.js 22 或更高版本。",
  "ssh/dsh-not-installed": "远端未安装 DSH，请先在主机上安装。",
  "ssh/dsh-start-failed": "远端 DSH 启动失败。请检查主机状态后重试。",
  "share/dialog": "无法打开文件选择器。",
  "vault/unavailable": "系统安全存储不可用，请检查是否已解锁。",
})

function problem(e: unknown) {
  const message = errorText(e)
  const code = Object.keys(issues).find(value => message.includes(value))
  return code ? issues[code] : message
}

export const ssh: Tool = {
  id: "ssh",
  get label() {
    return tr("SSH 连接")
  },
  icon: Unplug,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const ohos = import.meta.env.MODE === "ohos"
    const phone = System.IsMobile()
    const info = card(
      tr("连接 SSH 主机"),
      phone
        ? tr("首次连接须在主机上核对 SSH 指纹。密码和启动链接仅用于本次连接。")
        : tr("请先用系统 SSH 核对主机指纹。登录使用系统 known_hosts 和 SSH Agent，或本次输入的密码。"),
    )
    const name = field(tr("名称"))
    const address = field(tr("主机名:端口"))
    const user = field(tr("用户名"))
    const password = field(phone ? tr("密码") : tr("密码（留空使用 SSH Agent）"), "password")
    const launch = field(tr("远端 DSH 的回环启动链接"), "password")
    const mode = el("select")
    mode.setAttribute("aria-label", tr("SSH 连接方式"))
    mode.add(new Option(tr("连接已运行的 dsh web"), "attach"))
    if (!ohos) mode.add(new Option(tr("由远端 Agent 主机启动 DSH"), "managed"))
    const link = row(launch)
    mode.onchange = () => {
      edited()
      launch.value = ""
      link.hidden = mode.value === "managed"
    }
    const state = el("p", "muted")
    state.setAttribute("role", "status")
    const saved = el("div", "tool-list")
    const unavailable = el("p", "problem")
    let active = true
    let revision = 0
    const dialogs = new Set<HTMLDialogElement>()

    function own(dialog: HTMLDialogElement) {
      dialogs.add(dialog)
      dialog.addEventListener("close", () => dialogs.delete(dialog), { once: true })
      return dialog
    }

    function confirm(title: string, detail: string, run: () => Promise<void>) {
      if (!active) return
      const dialog = own(
        confirmAction(title, detail, async () => {
          if (active && dialog.open) await run()
        }),
      )
    }

    function edited() {
      revision++
      state.textContent = ""
    }

    const clear = () => {
      password.value = launch.value = ""
      edited()
    }
    name.oninput = edited
    address.oninput = user.oninput = clear

    function fill(profile: SSHProfile) {
      clear()
      address.value = profile.address
      user.value = profile.user
      name.value = profile.name
      password.focus()
    }

    function describe(p: SSHProfile) {
      return maskSecrets(p.name + " · " + p.user + "@" + p.address)
    }

    async function reload() {
      try {
        const profiles = await service.SSHProfiles()
        if (!active) return
        unavailable.textContent = ""
        saved.replaceChildren(
          ...(profiles ?? []).map(p =>
            row(
              action(describe(p), () => fill(p)),
              action(
                tr("忘记"),
                () =>
                  confirm(
                    tr("忘记 SSH 主机？"),
                    describe(p) +
                      " " +
                      (p.fingerprint
                        ? tr("下次连接「{0}」需重新核对主机指纹。", p.address)
                        : tr("仅移除本机记录。")),
                    async () => {
                      await service.ForgetSSHProfile(p.address, p.user)
                      await reload()
                    },
                  ),
                "danger",
              ),
            ),
          ),
        )
      } catch (e) {
        unavailable.textContent = problem(e)
      }
    }

    async function preview() {
      try {
        const profiles = await service.PreviewSSHProfiles()
        if (!profiles || !active) return
        const dialog = own(modal(tr("导入旧版 SSH 主机")))
        dialog.append(
          el("p", "muted", tr("只填入名称、地址和用户名。核对后点击保存。不会导入凭据、指纹或启动命令。")),
        )
        for (const p of profiles)
          dialog.append(
            action(describe(p), () => {
              dialog.close()
              fill(p)
            }),
          )
        dialog.showModal()
      } catch (e) {
        state.textContent = problem(e)
      }
    }

    async function connect(target: string, login: string, managed: boolean) {
      const label = name.value.trim()
      const url = launch.value.trim()
      const secret = password.value
      clear()
      const owner = revision
      const current = () => active && revision === owner
      state.textContent = tr("正在建立连接…")
      try {
        if (managed) await ctx.connectSSH("", target, login, secret, "managed")
        else await ctx.connectSSH(url, target, login, secret)
      } catch (e) {
        if (!current()) return
        state.textContent = ""
        if (!phone || !errorText(e).includes("ssh/verify-host")) {
          state.textContent = problem(e)
          return
        }
        const seen = await service.PendingSSHKey(target, login)
        if (!current()) return
        if (!seen) {
          state.textContent = issues["ssh/unknown-or-changed-host"]
          return
        }
        confirm(
          tr("核对 SSH 指纹"),
          tr("请在「{0}」上核对以下指纹。仅在完全一致时信任。", login + "@" + target) + " " + seen,
          async () => {
            if (!current()) return
            await service.SaveSSHProfile(label, target, login, seen)
            if (!current()) return
            state.textContent = managed
              ? tr("指纹已保存。请重新输入密码后连接。")
              : tr("指纹已保存。请重新输入密码和启动链接后连接。")
            await reload()
          },
        )
      }
    }

    const start = action(
      tr("连接主机"),
      () => {
        const host = address.value.trim()
        const login = user.value.trim()
        if (mode.value !== "managed") return connect(host, login, false)
        if (!host || !login) {
          state.textContent = issues["ssh/invalid-profile"]
          return
        }
        confirm(
          tr("启动并连接远端 DSH？"),
          tr(
            "将在「{0}」上启动或复用已安装的 Agent 主机与 DSH。断开 SSH 后它们会继续运行。",
            maskSecrets(login + "@" + host),
          ),
          () => connect(host, login, true),
        )
      },
      "primary",
    )
    const save = action(tr("保存"), async () => {
      try {
        await service.SaveSSHProfile(name.value.trim(), address.value.trim(), user.value.trim(), "")
        state.textContent = tr("SSH 主机已保存。")
        await reload()
      } catch (e) {
        state.textContent = problem(e)
      }
    })
    info.append(row(name), row(address, user), row(password))
    if (!ohos) info.append(row(mode))
    info.append(link, row(start, save), state)
    const book = card(tr("已保存的 SSH 主机"), tr("保存名称、地址和用户名。选择记录后仍须提供本次登录信息。"))
    if (!ohos) book.append(row(action(tr("导入旧版 SSH 主机"), preview)))
    book.append(unavailable, saved)
    root.append(info, book)
    void reload()
    return () => {
      active = false
      for (const dialog of dialogs) dialog.close()
      clear()
    }
  },
}
