import { tr, locale } from "../i18n"
import { Laptop, Network } from "lucide"
import QRCode from "qrcode"
import { api } from "../api"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, card, confirmAction, field, rename, row } from "./common"

export const computer: Tool = {
  id: "computer",
  get label() {
    return tr("这台电脑")
  },
  icon: Laptop,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const info = card(tr("本机 DSH"), tr("正在读取主机状态…"))
    const links = card(tr("独立 Agent 主机"), tr("本机主机可独立运行。关闭窗口后，其他设备仍可访问已启动的服务。"))
    links.append(
      row(
        action(tr("外部 Agent"), () => ctx.open("agents")),
        action(tr("配对设备"), () => ctx.open("devices")),
        action(tr("蜂巢"), () => ctx.open("hive")),
      ),
    )
    root.append(info, links)

    async function load(command = "") {
      info.replaceChildren(el("p", "muted", command ? tr("正在执行操作…") : tr("正在检查引擎…")))
      try {
        const state = await api.engine(command)
        const status = !state.installed ? tr("未安装") : state.running ? tr("正在运行") : tr("未启动")
        info.replaceChildren(el("h3", "", tr("本机 DSH · {0}", status)))
        if (state.installed) {
          info.append(
            el(
              "p",
              "muted",
              [state.version, state.running ? "127.0.0.1:" + state.port : ""].filter(Boolean).join(" · "),
            ),
          )
          const actions = row(action(state.running ? tr("连接") : tr("启动并连接"), ctx.connectLocal, "primary"))
          if (state.running && state.managed) {
            for (const [command, label] of [
              ["restart", tr("重启")],
              ["stop", tr("停止")],
            ]) {
              actions.append(
                action(
                  label,
                  () =>
                    confirmAction(tr("{0}引擎？", label), tr("所有连接到此引擎的会话都将中断。"), async () => {
                      await load(command)
                    }),
                  "danger",
                ),
              )
            }
          }
          info.append(actions)
        } else {
          info.append(
            el("p", "muted", tr("安装需要联网。也可以先使用外部 Agent，或用启动链接连接已有的 DSH 主机。")),
            action(
              tr("安装 DSH"),
              () =>
                confirmAction(tr("安装到这台电脑？"), tr("将由本机主机下载并安装 DSH。"), () => load("install")),
              "primary",
            ),
          )
        }
        info.append(action(tr("刷新状态"), () => load()))
      } catch (err) {
        info.replaceChildren(
          el("p", "problem", errorText(err)),
          action(tr("重新检查"), () => load()),
        )
      }
    }
    void load()
  },
}

interface Gateway {
  name: string
  listening: boolean
  addresses: string[]
  pairing?: { link?: string; expires: number }
  relay?: { enabled: boolean; status: string; url: string; hasToken: boolean }
  devices?: { name: string; platform: string; id: string; online: boolean; path?: string }[]
}

export const devices: Tool = {
  id: "devices",
  get label() {
    return tr("配对设备")
  },
  icon: Network,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const info = card(tr("设备网关"), tr("正在读取设备…"))
    const list = el("div", "tool-list")
    const relay = card(tr("自建中继"))
    root.append(info, list, relay)
    let timer: number | undefined
    let generation = 0
    let qr: HTMLCanvasElement | undefined
    let expiresAt = 0
    async function load(command: Record<string, unknown> = {}) {
      const current = ++generation
      const state = (await api.gateway(command)) as Gateway
      if (current !== generation) return
      window.clearTimeout(timer)
      const name = state.name
      const change = action(tr("改名"), () =>
        rename(tr("主机名"), name, text => load({ action: "rename", name: text })),
      )
      info.replaceChildren(
        row(
          el("h3", "", name),
          change,
          action(tr("刷新"), () => load()),
        ),
        el(
          "p",
          "muted",
          state.listening ? tr("监听中 · {0}", state.addresses.join(" / ")) : tr("未开放局域网监听"),
        ),
      )
      const pair = action(tr("生成配对码"), () => load({ action: "pair" }), "primary")
      if (state.pairing) {
        const { link, expires } = state.pairing
        if (link) {
          qr = await QRCode.toCanvas(link, { width: 420, margin: 3 })
          if (current !== generation) return
          qr.className = "qr"
          expiresAt = expires
        }
        if (qr && expires === expiresAt) info.append(qr)
        if (link)
          info.append(
            action(tr("复制一次性配对链接"), async () => {
              await navigator.clipboard.writeText(link)
              ctx.notify(tr("已复制，仅发给要授权的设备"))
            }),
          )
        info.append(
          el("p", "muted", tr("一次有效，过期时间 {0}", new Date(expires).toLocaleTimeString(locale()))),
          row(
            action(tr("撤销配对码"), () => load({ action: "cancel" })),
            pair,
          ),
        )
        timer = window.setTimeout(
          () => {
            qr?.remove()
            qr = undefined
            void load().catch(e => ctx.notify(errorText(e)))
          },
          Math.max(0, expires - Date.now()) + 200,
        )
      } else {
        qr = undefined
        info.append(el("p", "muted", tr("生成后将开启局域网监听。仅向要授权的设备展示配对码。")), pair)
      }
      list.replaceChildren()
      for (const d of state.devices ?? []) {
        const device = card(
          d.name,
          [d.platform, d.online ? tr("在线") : tr("离线"), d.path].filter(Boolean).join(" · "),
        )
        device.append(
          action(
            tr("移除设备"),
            () =>
              confirmAction(tr("移除 {0}？", d.name), tr("此设备再次连接时需要重新配对。"), () =>
                load({ action: "remove", id: d.id }),
              ),
            "danger",
          ),
        )
        list.append(device)
      }
      if (!list.childElementCount) list.append(el("p", "muted", tr("暂无已配对设备")))
      const join = card(tr("加入另一台电脑"))
      const code = field(tr("粘贴配对链接"), "password")
      const token = field(tr("中继访问令牌（可选）"), "password")
      join.append(
        row(
          code,
          token,
          action(tr("加入"), async () => {
            const link = code.value.trim()
            const relayToken = token.value
            token.value = code.value = ""
            if (link) await load({ action: "join", link, ...(relayToken ? { relayToken } : {}) })
          }),
        ),
      )
      list.append(join)
      const config = state.relay
      if (!config) {
        relay.hidden = true
        return
      }
      const url = field(tr("中继服务地址"), "url", config.url)
      const key = field(config.hasToken ? tr("留空保留现有令牌") : tr("访问令牌（可选）"), "password")
      relay.replaceChildren(
        el("h3", "", tr("自建中继 · {0}", config.status)),
        row(url, key),
        row(
          action(tr("保存并启用"), async () => {
            const token = key.value
            key.value = ""
            await load({ action: "relay", enabled: true, url: url.value.trim(), ...(token ? { token } : {}) })
          }),
        ),
      )
      if (config.enabled)
        relay.lastElementChild!.append(action(tr("停用"), () => load({ action: "relay", enabled: false })))
      if (config.hasToken)
        relay.lastElementChild!.append(
          action(
            tr("清除令牌"),
            () =>
              confirmAction(tr("清除中继令牌？"), tr("需要鉴权的中继将无法继续使用。"), () =>
                load({ action: "relay", token: null }),
              ),
            "danger",
          ),
        )
    }
    void load().catch(e =>
      info.replaceChildren(
        el("p", "problem", errorText(e)),
        action(tr("重试"), () => load()),
      ),
    )
    return () => {
      generation++
      window.clearTimeout(timer)
      qr = undefined
    }
  },
}
