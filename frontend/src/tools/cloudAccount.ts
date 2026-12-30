import { translatedLabels, tr, locale } from "../i18n"
import { startCloudPairing } from "./cloudPairing"
import { Cloud } from "lucide"
import QRCode from "qrcode"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Tool } from "../shell"
import { el, errorText, modal } from "../ui"
import { action, card, confirmAction, field, row } from "./common"

type Status = Awaited<ReturnType<typeof service.CloudState>>
type Host = NonNullable<Awaited<ReturnType<typeof service.CloudHosts>>>[number]

const trustLabels = translatedLabels({
  pinned: "已信任",
  unpinned: "待核对",
  keyChanged: "密钥已变更",
  unknown: "身份不可用",
})

const errors = translatedLabels({
  INVALID_SERVER: "请输入完整的 HTTPS 服务器地址。只有本机或局域网可使用 HTTP。",
  INVALID_DEVICE_NAME: "请填写设备名称，长度不超过 128 字节。",
  INVALID_CREDENTIALS: "邮箱或密码错误。",
  AUTH_INVALID: "授权无效，请检查登录信息。",
  ACCOUNT_AUTH_REQUIRED: "此设备的授权已失效，请重新登录。",
  LOGIN_EXPIRED: "登录二维码已过期，请重新获取。",
  PEER_IDENTITY_MISMATCH: "主机密钥已变化，已阻止连接。请先向主机所有者核实。",
  HOST_NOT_TRUSTED: "主机指纹与选择时不同，请刷新后核实。",
  HOST_OFFLINE: "主机不在线。",
  RATE_LIMITED: "请求过于频繁，请稍后重试。",
  CONNECTION_FAILED: "无法连接远程服务器，请检查地址和网络。",
  INVALID_MESSAGE: "服务器返回的数据不符合 DSH Remote 协议。",
  "vault/unavailable": "无法使用系统密钥环，请先解锁密钥环再重试。",
})

function explain(error: unknown) {
  const text = errorText(error)
  return errors[text] ?? text
}

function grouped(fingerprint: string) {
  return fingerprint.match(/.{1,4}/g)?.join(" ") || tr("不可用")
}

export const cloudAccount: Tool = {
  id: "cloudAccount",
  get label() {
    return tr("云端主机")
  },
  get group() {
    return tr("连接")
  },
  icon: Cloud,
  mount(root, ctx) {
    const error = el("p", "problem")
    error.setAttribute("role", "alert")
    const content = el("div", "tool-list")
    root.append(el("h2", "", tr("DSH Remote · 云端主机")), error, content)
    let disposed = false
    let cancel: (() => void) | undefined
    const password = field(tr("密码"), "password")

    async function run(work: () => Promise<void>) {
      error.textContent = ""
      content.inert = true
      try {
        await work()
      } catch (failure) {
        if (disposed) return
        if (errorText(failure) === "ACCOUNT_AUTH_REQUIRED") {
          const state = await service.CloudState()
          if (!state.user.deviceId && !disposed) signedOut(state)
        }
        error.textContent = explain(failure)
        if (!content.childElementCount) content.append(action(tr("重新读取"), () => run(load)))
      } finally {
        content.inert = false
      }
    }

    async function load() {
      const state = await service.CloudState()
      if (disposed) return
      const user = state.user
      if (!user.deviceId) return signedOut(state)
      const profile = card(user.account, user.server)
      const refresh = action(tr("刷新设备授权"), () =>
        run(async () => {
          await service.CloudRefresh(user.deviceId)
          await load()
        }),
      )
      const logout = action(
        tr("退出登录"),
        () =>
          confirmAction(
            tr("退出云端账号"),
            tr(
              "撤销本设备的授权并退出登录。已信任的主机指纹将保留。{0}",
              state.connected || state.retainedHost ? tr("未发送的草稿会被清除。") : "",
            ),
            async () => {
              const result = await service.CloudLogout(user.deviceId)
              if (result.disconnected) ctx.cloudDisconnected()
              if (!result.revoked) ctx.notify(tr("已在本地退出。服务器未确认撤销，请在账号中检查已登录设备。"))
              if (!disposed) await run(load)
            },
          ),
        "danger",
      )
      profile.append(
        el("p", "muted", user.deviceName + " · " + user.deviceId),
        row(
          action(tr("刷新主机"), () => run(load)),
          refresh,
          logout,
        ),
      )
      content.replaceChildren(profile)
      const hosts = await service.CloudHosts()
      if (disposed) return
      if (!hosts?.length)
        content.append(card(tr("暂时没有主机"), tr("请先在电脑端将主机登录到同一个 DSH Remote 账号。")))
      for (const host of hosts ?? []) content.append(hostCard(state, host))
    }

    function hostCard(state: Status, host: Host) {
      const changed = host.trust === "keyChanged"
      const active = state.connected === host.id
      const retained = state.retainedHost === host.id
      const status = active ? tr("当前连接") : retained ? tr("连接已断开") : host.online ? tr("在线") : tr("离线")
      const item = card(host.name, [host.platform, status, host.version].filter(Boolean).join(" · "))
      if (!host.online && host.lastSeenAt)
        item.append(el("p", "muted", tr("上次在线 {0}", new Date(host.lastSeenAt).toLocaleString(locale()))))
      const trust = trustLabels[host.trust]
      item.append(el("p", changed ? "problem" : "muted", `${trust} · ${grouped(host.fingerprint)}`))
      if (changed)
        item.append(
          el("p", "problem", tr("原指纹 {0}。已阻止连接，请通过其他渠道核实变更。", grouped(host.pinned))),
        )
      const actions = row()
      if (host.online && !active && (host.trust === "pinned" || host.trust === "unpinned")) {
        const connect = () =>
          run(async () => {
            try {
              await ctx.connectCloud(host.id, host.fingerprint)
            } catch (e) {
              // A different descriptor may have arrived after the list was shown.
              if (
                !disposed &&
                ["PEER_IDENTITY_MISMATCH", "HOST_NOT_TRUSTED", "HOST_OFFLINE"].includes(errorText(e))
              )
                await load()
              throw e
            }
          })
        actions.append(
          action(
            tr("连接"),
            () => {
              if (host.trust === "pinned") return connect()
              const dialog = modal(tr("核对主机身份"))
              dialog.append(
                el("p", "", tr("请在「{0}」上核对以下指纹。仅在完全一致时信任。", host.name)),
                el("h3", "", grouped(host.fingerprint)),
                row(
                  action(tr("取消"), () => dialog.close()),
                  action(
                    tr("信任并连接"),
                    async () => {
                      dialog.close()
                      await connect()
                    },
                    "primary",
                  ),
                ),
              )
              dialog.showModal()
            },
            "primary",
          ),
        )
      }
      const change = (remove: boolean) =>
        action(
          remove ? tr("解除关联") : tr("忘记指纹"),
          () =>
            confirmAction(
              remove ? tr("解除主机关联") : tr("忘记主机指纹"),
              (remove
                ? tr("撤销此设备访问「{0}」的授权，其他设备不受影响。", host.name)
                : tr("下次连接「{0}」需重新核对主机指纹。", host.name)) +
                (active || retained ? tr("未发送的草稿会被清除。") : ""),
              async () => {
                const changeHost = remove ? service.CloudRemoveHost : service.CloudForgetHost
                if (await changeHost(state.user.deviceId, host.id)) ctx.cloudDisconnected()
                if (!disposed) await run(load)
              },
            ),
          remove ? "danger" : "",
        )
      if (host.pinned) actions.append(change(false))
      actions.append(change(true))
      item.append(actions)
      return item
    }

    function signedOut(state: Status) {
      if (state.connected || state.retainedHost) {
        const expired = card(tr("设备授权已失效"), tr("请先保存旧主机的草稿，再断开连接并重新登录。"))
        expired.append(
          action(
            tr("断开旧连接"),
            () =>
              confirmAction(tr("断开旧连接"), tr("当前连接将断开，未发送的草稿会被清除。"), async () => {
                const result = await service.CloudLogout("")
                if (result.disconnected) ctx.cloudDisconnected()
                if (!disposed) await run(load)
              }),
            "danger",
          ),
        )
        content.replaceChildren(expired)
        return
      }
      const initial = state.user.server
      const server = field(tr("服务器地址"), "url", initial)
      const name = field(tr("本设备名称"), "text", "DSH Go")
      const email = field(tr("邮箱"), "email")
      const providers = row()
      const login = card(
        tr("登录客户端"),
        tr("将本设备登记为客户端，访问已授权的远程主机。设备密钥和登录凭据由系统密钥环保护。"),
      )
      const warning = el("p", "problem")
      function checkServer() {
        providers.replaceChildren()
        password.value = ""
        warning.textContent = /^http:\/\//i.test(server.value.trim())
          ? tr("HTTP 会明文传输登录信息，仅在可信的本地网络使用。")
          : ""
      }
      server.oninput = checkServer
      checkServer()
      const discover = action(tr("查询扫码方式"), () =>
        run(async () => {
          providers.replaceChildren()
          const list = await service.CloudProviders(server.value)
          if (!list?.length) providers.append(el("p", "muted", tr("此服务器没有提供扫码登录方式。")))
          for (const p of list ?? [])
            providers.append(
              action(p.displayName, () =>
                run(async () => {
                  password.value = ""
                  const qr = await service.CloudStartQR(server.value, name.value, p.id)
                  const image = await QRCode.toCanvas(qr.url, { width: 420, margin: 3 })
                  if (disposed) return
                  image.className = "qr"
                  const dialog = modal(tr("扫码登录 · {0}", p.displayName))
                  const pending = service.CloudAwaitQR(qr.id)
                  let cancelled = false
                  cancel = () => {
                    cancelled = true
                    void pending.cancel()
                    dialog.remove()
                  }
                  dialog.onclose = () => cancel?.()
                  dialog.append(
                    image,
                    el(
                      "p",
                      "muted",
                      tr(
                        "请用另一台设备扫码，完成登录。有效至 {0}",
                        new Date(qr.expiresAt).toLocaleTimeString(locale()),
                      ),
                    ),
                  )
                  dialog.showModal()
                  try {
                    await pending
                  } catch (e) {
                    if (!cancelled) throw e
                  } finally {
                    cancel = undefined
                    dialog.remove()
                  }
                  if (!disposed) await load()
                }),
              ),
            )
        }),
      )
      const submit = action(
        tr("登录"),
        () =>
          run(async () => {
            if (!email.value.trim() || !password.value) return ctx.notify(tr("请填写邮箱和密码"))
            const secret = password.value
            password.value = ""
            await service.CloudLogin(server.value, name.value, email.value.trim(), secret)
            if (!disposed) await load()
          }),
        "primary",
      )
      const pair = action(tr("用电脑配对码登录"), () => {
        password.value = ""
        cancel = startCloudPairing(server.value, name.value, explain, () => {
          cancel = undefined
          if (!disposed) void run(load)
        })
      })
      login.append(row(server, name), warning, row(email, password, submit), row(pair, discover), providers)
      content.replaceChildren(login)
    }

    void run(load)
    return () => {
      disposed = true
      cancel?.()
      password.value = ""
    }
  },
}
