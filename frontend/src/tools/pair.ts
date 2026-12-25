import { translatedLabels, tr } from "../i18n"
import { MonitorSmartphone } from "lucide"
import { api } from "../api"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, card, confirmAction, field, row } from "./common"

export async function readPairCode(pixels: ImageData) {
  const { default: jsQR } = await import("jsqr")
  const result = jsQR(pixels.data, pixels.width, pixels.height)
  if (!result?.data.startsWith("dshgo://pair?")) throw new Error(tr("图片中没有 DSH Go 配对码。"))
  return result.data
}

async function readPairImage(file: File) {
  const image = await createImageBitmap(file)
  try {
    const canvas = el("canvas")
    canvas.width = image.width
    canvas.height = image.height
    const ctx = canvas.getContext("2d")!
    ctx.drawImage(image, 0, 0)
    return await readPairCode(ctx.getImageData(0, 0, image.width, image.height))
  } finally {
    image.close()
  }
}

const errors = translatedLabels({
  "vault/unavailable": "无法访问系统凭据存储。请解锁后重试，或取消勾选「记住电脑」进行临时配对。",
  "vault/invalid": "无法读取已保存的配对。请检查系统凭据及应用数据。",
  "gateway/discovery-unavailable": "无法使用局域网查找，请确认已授权本地网络访问。",
  "gateway/not-found": "未在局域网找到这台电脑，请确认电脑已联网并开启设备配对。",
  "gateway/in-use": "请先断开与这台电脑的连接。",
  "gateway/save-failed": "配对成功，但本机保存失败。可用「重新连接」在本次启动期间继续使用。",
  "gateway/invalid-relay": "中继地址无效，公网中继需要 HTTPS 或 WSS。",
  "gateway/relay-auth": "中继拒绝访问，请检查令牌。",
  "gateway/relay-unreachable": "无法连接中继。",
  "gateway/relay-unavailable": "中继未建立连接，请确认远端电脑在线。",
  "gateway/invalid-link": "请使用电脑生成的 dshgo 配对链接。",
  "gateway/invalid-computers-file": "请选择含有旧版电脑列表的 JSON 或 XML 文件。",
  "gateway/computer-changed": "新配对码与旧电脑公钥不符，已停止连接。",
  "gateway/no-lan-address": "此链接没有局域网地址，请检查电脑的网络。",
  "gateway/expired": "配对码已过期或已使用，请在电脑上重新生成。",
  "gateway/unreachable": "无法连接电脑，请确认两台设备位于同一局域网。",
  "gateway/unknown": "此设备已被移除，请重新配对。",
  "gateway/not-paired": "本次启动后尚未配对，请先粘贴配对链接。",
  "gateway/handshake-failed": "未通过主机身份验证，请核对配对链接。",
  "gateway/dsh-not-running": "电脑尚未运行 DSH。请在电脑上启动引擎，然后选择重新连接。",
})

function problem(e: unknown) {
  const message = errorText(e)
  return errors[message] || message
}

export const pair: Tool = {
  id: "pair",
  get label() {
    return tr("配对电脑")
  },
  icon: MonitorSmartphone,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const ohos = import.meta.env.MODE === "ohos"
    let active = true
    let popup: HTMLDialogElement | undefined
    const box = card(
      tr("连接电脑"),
      tr("在电脑的「配对设备」中生成配对码。若需使用 DSH 对话，请先在电脑上启动引擎。"),
    )
    const saved = card(tr("已保存的电脑"))
    saved.hidden = true
    const savedStatus = el("p", "problem")
    savedStatus.setAttribute("role", "status")
    async function refresh() {
      try {
        const hosts = await api.savedComputers()
        saved.hidden = !hosts.length
        saved.replaceChildren(el("h3", "", tr("已保存的电脑")))
        for (const host of hosts) {
          const reconnect = (find: boolean) =>
            action(find ? tr("局域网查找并连接") : tr("连接"), async () => {
              savedStatus.textContent = tr("正在验证电脑身份…")
              try {
                await ctx.connectSaved(host.id, find)
              } catch (e) {
                savedStatus.textContent = problem(e)
              }
            })
          const forget = action(tr("忘记"), () => {
            popup = confirmAction(
              tr("忘记这台电脑？"),
              tr("仅删除本机保存的配对信息。要撤销授权，请在电脑的「配对设备」中移除此设备。"),
              async () => {
                if (!active || !popup?.open) return
                try {
                  await api.forgetComputer(host.id)
                } catch (e) {
                  throw new Error(problem(e))
                }
                await refresh()
              },
            )
          })
          saved.append(
            row(
              el("strong", "", host.name),
              el("code", "muted", host.id),
              reconnect(false),
              reconnect(true),
              forget,
            ),
          )
        }
        savedStatus.textContent = ""
      } catch (e) {
        saved.hidden = false
        savedStatus.textContent = problem(e)
      }
      saved.append(savedStatus)
    }
    const remember = field(tr("记住电脑"), "checkbox")
    const choice = el("label", "tool-row")
    choice.append(remember, tr("记住电脑，使用系统凭据存储保护配对身份和中继令牌"))
    const name = field(tr("这台设备的名称"), "text", "DSH Go")
    const link = field(tr("一次性配对链接"), "password")
    const image = field(tr("选择配对码图片"), "file")
    image.accept = "image/png,image/jpeg,image/webp"
    image.hidden = true
    const target = el("p", "muted")
    const token = field(tr("中继访问令牌（可选）"), "password")
    const status = el("p", "problem")
    status.setAttribute("role", "status")
    const reconnect = action(tr("重新连接"), () => connect(true))
    const previous = el("select")
    previous.setAttribute("aria-label", tr("选择旧版电脑"))
    const match = row(
      previous,
      action(tr("取消核对"), () => {
        previous.replaceChildren()
        previous.dispatchEvent(new Event("change"))
        match.hidden = true
        reconnect.hidden = false
      }),
    )
    match.hidden = true
    const compare = action(tr("核对旧版电脑"), async () => {
      try {
        const hosts = await api.previewLegacyComputers()
        if (!active || !hosts) return
        if (!hosts.length) {
          status.textContent = tr("旧配置中没有已配对的电脑。")
          return
        }
        previous.replaceChildren(
          ...hosts.map(
            h =>
              new Option(
                (maskSecrets(h.name) || tr("未命名电脑")) + " · " + h.fingerprint.slice(0, 16),
                h.fingerprint,
              ),
          ),
        )
        previous.dispatchEvent(new Event("change"))
        match.hidden = false
        reconnect.hidden = true
      } catch (e) {
        status.textContent = problem(e)
      }
    })
    let imageRequest = 0
    previous.onchange = () => {
      link.value = ""
      link.dispatchEvent(new Event("input"))
    }
    link.oninput = () => {
      imageRequest++
      token.value = ""
      target.textContent = ""
      status.textContent = ""
      if (!link.value.trim()) return
      try {
        const url = new URL(link.value.trim())
        if (url.protocol !== "dshgo:" || url.host !== "pair") throw new Error()
        const relay = url.searchParams.get("r")
        const host = maskSecrets(url.searchParams.get("n") || tr("未命名电脑"))
        target.textContent = host + (relay ? tr(" · 中继 {0}", new URL(relay).host) : tr(" · 局域网"))
      } catch {
        status.textContent = errors["gateway/invalid-link"]
      }
    }
    image.onchange = async () => {
      const file = image.files?.[0]
      if (!file) return
      const request = ++imageRequest
      image.value = link.value = token.value = ""
      target.textContent = ""
      status.textContent = tr("正在本机识别配对码…")
      try {
        const value = await readPairImage(file)
        if (request !== imageRequest) return
        link.value = value
        link.dispatchEvent(new Event("input"))
      } catch (e) {
        if (request === imageRequest) status.textContent = errorText(e)
      }
    }
    const connect = async (reuse: boolean) => {
      if (!active || (reuse && previous.value)) return
      if (reuse && link.value.trim()) {
        status.textContent = tr("当前已有新链接，请选择配对并连接。")
        return
      }
      const value = reuse ? "" : link.value.trim()
      if (!reuse && !value) {
        link.focus()
        return
      }
      const relayToken = token.value
      imageRequest++
      link.value = token.value = ""
      status.textContent = tr("正在验证电脑身份…")
      try {
        if (previous.value)
          await ctx.connectPair(value, name.value.trim(), relayToken, remember.checked, previous.value)
        else await ctx.connectPair(value, name.value.trim(), relayToken, !reuse && remember.checked)
      } catch (e) {
        status.textContent = problem(e)
        if (remember.checked) await refresh()
      }
    }
    box.append(row(name))
    if (!ohos) {
      box.append(
        row(compare, el("span", "muted", tr("可用旧配置核对电脑身份。请在同一台电脑上生成新配对码。"))),
        match,
      )
    }
    box.append(
      row(
        link,
        image,
        action(tr("从图片识别"), () => image.click()),
      ),
      target,
      row(token),
      choice,
      row(
        action(tr("配对并连接"), () => connect(false), "primary"),
        reconnect,
      ),
      status,
      el("p", "muted", tr("未勾选时，退出应用后需重新配对。一次性链接不会保存。")),
    )
    root.append(saved, box)
    void refresh()
    return () => {
      active = false
      imageRequest++
      link.value = token.value = ""
      popup?.close()
    }
  },
}
