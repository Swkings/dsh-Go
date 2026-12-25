import { translatedLabels, tr, locale } from "../i18n"
import { Cloud } from "lucide"
import QRCode from "qrcode"
import { api } from "../api"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, card, confirmAction, field, row } from "./common"

type State = Record<string, any>

const labels = translatedLabels({
  off: "离线",
  connecting: "正在连接",
  connected: "已连接",
  error: "连接失败",
  created: "等待扫码",
  expired: "已过期",
  cancelled: "已取消",
  failed: "验证失败",
})

export const remoteAccount: Tool = {
  id: "remote-account",
  label: "DSH Remote",
  icon: Cloud,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const content = el("div", "tool-list")
    const error = el("p", "problem")
    error.setAttribute("role", "alert")
    root.append(el("h2", "", "DSH Remote"), error, content)
    let disposed = false
    let timer: number | undefined
    let challenge = false
    let qr: HTMLCanvasElement | undefined
    let expires = 0
    const code = field(tr("输入手机上的 8 位验证码"), "password")
    code.inputMode = "numeric"

    async function load(command: State = {}) {
      window.clearTimeout(timer)
      error.textContent = ""
      content.inert = true
      try {
        const state = await api.remote(command)
        if (disposed) {
          if (state.needs2fa) await api.remote({ action: "cancel-2fa" })
          return
        }
        challenge = !!state.needs2fa
        content.replaceChildren()
        if (challenge) {
          const step = card(tr("双重验证"), tr("输入验证器提供的验证码。"))
          const second = field(tr("验证码"), "password")
          const submit = action(
            tr("验证"),
            async () => {
              const value = second.value.trim()
              second.value = ""
              if (value) await load({ action: "login-2fa", code: value })
            },
            "primary",
          )
          step.append(
            row(
              second,
              submit,
              action(tr("取消"), () => load({ action: "cancel-2fa" })),
            ),
          )
          content.append(step)
          second.focus()
          return
        }
        if (state.signedIn) {
          signedIn(state)
        } else if (state.oauth || state.pairing) {
          await waiting(state)
          return
        } else {
          signIn(state)
        }
        code.value = ""
        qr = undefined
      } catch (failure) {
        error.textContent = errorText(failure)
        if (!content.childElementCount) content.append(action(tr("重新读取"), () => load()))
        throw failure
      } finally {
        content.inert = false
      }
    }

    function signIn(state: State) {
      const server = field(tr("服务器地址"), "url", state.serverUrl)
      const email = field(tr("邮箱"), "email")
      const password = field(tr("密码"), "password")
      const login = card(tr("登录本机主机"), tr("登录后，账号内的设备可通过 DSH Remote 访问这台电脑。"))
      const providers = row()
      const discover = action(tr("查询扫码方式"), async () => {
        const serverUrl = server.value.trim()
        const data = await api.remote({ action: "providers", serverUrl })
        if (disposed || server.value.trim() !== serverUrl) return
        providers.replaceChildren()
        if (data.supportsPairing) {
          providers.append(action(tr("手机配对"), () => load({ action: "pair-start", serverUrl })))
        }
        for (const p of data.providers ?? []) {
          if (p.supportsQrLogin)
            providers.append(
              action(p.displayName || p.id, () => load({ action: "oauth-start", serverUrl, providerId: p.id })),
            )
        }
        if (!providers.childElementCount) providers.append(el("p", "muted", tr("此服务器没有提供扫码登录方式")))
      })
      server.oninput = () => providers.replaceChildren()
      const submit = action(
        tr("登录"),
        async () => {
          if (!email.value.trim() || !password.value) return ctx.notify(tr("请填写邮箱和密码"))
          const secret = password.value
          password.value = ""
          await load({
            action: "login-password",
            serverUrl: server.value.trim(),
            email: email.value.trim(),
            password: secret,
          })
        },
        "primary",
      )
      login.append(row(server, discover), providers, row(email, password, submit))
      content.append(login)
    }

    async function waiting(state: State) {
      const pair = state.pairing
      const flow = pair ?? state.oauth
      const login = card(pair ? tr("手机配对") : tr("扫码登录"), state.serverUrl)
      const text = pair ? pair.qrText : flow.loginUrl
      const expired = flow.expiresAt <= Date.now()
      const terminal = ["expired", "failed", "cancelled"].includes(flow.status) || expired
      if (text) {
        qr = await QRCode.toCanvas(text, { width: 420, margin: 3 })
        if (disposed) return
        qr.className = "qr"
        expires = flow.expiresAt
      }
      if (qr && expires === flow.expiresAt && !terminal) login.append(qr)
      else qr = undefined
      if (pair?.fingerprint) {
        const fingerprint = pair.fingerprint
          .toUpperCase()
          .match(/.{1,4}/g)
          .join(" ")
        login.append(el("p", "muted", tr("请在手机上核对主机指纹")), el("code", "", fingerprint))
      }
      const status = expired ? labels.expired : labels[flow.status] || flow.status || tr("等待授权")
      login.append(
        el(
          "p",
          "",
          [status, flow.mobileName, tr("{0} 到期", new Date(flow.expiresAt).toLocaleTimeString(locale()))]
            .filter(Boolean)
            .join(" · "),
        ),
      )
      const controls = row(
        action(tr("刷新"), () => load()),
        action(tr("取消"), () => load({ action: pair ? "pair-cancel" : "oauth-cancel" })),
      )
      if (pair && !terminal) {
        const verify = action(
          tr("提交验证码"),
          async () => {
            const value = code.value.trim()
            code.value = ""
            if (!/^[0-9]{8}$/.test(value)) return ctx.notify(tr("请输入 8 位验证码"))
            await load({ action: "pair-confirm", code: value })
          },
          "primary",
        )
        controls.prepend(code, verify)
      }
      login.append(controls)
      content.append(login)
      function poll() {
        if (flow.expiresAt <= Date.now()) {
          qr?.remove()
          code.value = ""
        } else if (pair && (code.value || document.activeElement === code)) {
          // Keep focus while typing, but continue checking the QR deadline.
          timer = window.setTimeout(poll, Math.min(2000, flow.expiresAt - Date.now()))
          return
        }
        void load().catch(() => {})
      }
      if (!terminal) timer = window.setTimeout(poll, Math.min(2000, flow.expiresAt - Date.now()))
    }

    function signedIn(state: State) {
      const profile = card(
        state.account || tr("已登录"),
        [state.serverUrl, labels[state.status] || state.status].join(" · "),
      )
      const reload = () => load(state.hostOnly ? {} : { action: "refresh-hosts" })
      const signOut = action(
        tr("退出登录"),
        () =>
          confirmAction(tr("退出 DSH Remote"), tr("结束本机远程连接并注销登录状态。"), () =>
            load({ action: "logout" }),
          ),
        "danger",
      )
      profile.append(row(action(tr("刷新"), reload), signOut))
      content.append(profile)
      if (state.hostOnly) {
        profile.append(el("p", "muted", tr("当前账号仅允许本机作为主机接入。")))
        return
      }
      const others = el("div", "tool-grid")
      for (const host of state.hosts ?? []) {
        const item = card(
          host.name || host.id,
          [host.online ? tr("在线") : tr("离线"), host.platform, host.harnessVersion].filter(Boolean).join(" · "),
        )
        if (host.fingerprint) item.append(el("code", "", host.fingerprint))
        const hostId = host.id
        const toggle = action(host.connected ? tr("断开蜂巢") : tr("加入蜂巢"), () =>
          load({ action: host.connected ? "disconnect-host" : "connect-host", hostId }),
        )
        toggle.disabled = !host.connected && !host.online
        const remove = action(
          tr("移除"),
          () =>
            confirmAction(tr("移除主机"), tr("撤销「{0}」的账号成员资格？", host.name || host.id), () =>
              load({ action: "remove-host", hostId }),
            ),
          "danger",
        )
        item.append(row(toggle, remove))
        others.append(item)
      }
      if (!others.childElementCount) others.append(el("p", "muted", tr("刷新可查看账号下的其他主机。")))
      content.append(others)
    }

    void load().catch(() => {})
    return () => {
      disposed = true
      window.clearTimeout(timer)
      if (challenge) void api.remote({ action: "cancel-2fa" }).catch(() => {})
    }
  },
}
