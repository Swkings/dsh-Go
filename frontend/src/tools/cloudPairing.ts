import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { locale, translatedLabels, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el, errorText, modal, notify } from "../ui"
import { action, field, row } from "./common"
import { pairScanner, readPairImage } from "./pairImage"
import "./cloudPairing.css"

const errors = translatedLabels({
  PAIRING_SCAN_INVALID: "请使用电脑上 DSH Remote 生成的配对码。",
  PAIRING_UNSUPPORTED: "此服务器没有提供扫码登录方式。",
  PAIRING_SERVER_MISMATCH: "配对码来自其他服务器。请先核对并修改登录页的服务器地址。",
  PAIRING_IDENTITY_MISMATCH: "配对设备身份不符，已停止登录。",
  PAIRING_ACCOUNT_CONFLICT: "本设备已有其他登录，未替换账号。",
  ALREADY_SIGNED_IN: "本设备已有其他登录，未替换账号。",
  PAIRING_CODE_REJECTED: "验证码错误。请在电脑上生成新的配对码。",
  PAIRING_CANCELLED: "已取消。",
  PAIRING_CLOSED: "配对码已过期或已使用，请在电脑上重新生成。",
  PAIRING_EXPIRED: "配对码已过期或已使用，请在电脑上重新生成。",
  PAIRING_NOT_FOUND: "配对码已过期或已使用，请在电脑上重新生成。",
  PAIRING_BUSY: "正在进行另一项配对。",
  PAIRING_FAILED: "验证失败",
  PAIRING_PROOF_INVALID: "验证失败",
  PAIRING_RESTRICTED: "验证失败",
})

export function startCloudPairing(
  server: string,
  name: string,
  explain: (e: unknown) => string,
  reload: () => void,
) {
  const dialog = modal(tr("用电脑配对码登录"))
  const panel = el("div", "tool-list cloud-pairing")
  const input = field(tr("粘贴 DSH Remote 配对码"), "password")
  const image = field(tr("选择配对码图片"), "file")
  image.accept = "image/png,image/jpeg,image/webp"
  image.hidden = true
  const state = el("p", "muted")
  state.setAttribute("role", "status")
  const scanner = pairScanner(input, state)
  const code = el("strong", "cloud-pair-code")
  const hint = el("p")
  const waiting = tr("等待授权")
  let closed = false
  let id = ""
  let resolving: ReturnType<typeof service.CloudResolvePairing> | undefined
  let pending = false
  let polling = false
  let timer: number | undefined
  let expires: number | undefined

  function clearCode() {
    code.textContent = hint.textContent = ""
    code.remove()
    hint.remove()
  }

  function cancel(handle: string) {
    void service.CloudCancelPairing(handle).catch(() => {
      notify(tr("本机已停止配对，服务器未确认取消。请在电脑上检查配对状态。"))
    })
  }

  function finish(success = false) {
    if (closed) return
    closed = true
    scanner.cancel()
    image.onchange = null
    void resolving?.cancel()
    window.clearTimeout(timer)
    window.clearTimeout(expires)
    document.removeEventListener("visibilitychange", visibility)
    input.value = image.value = ""
    clearCode()
    dialog.remove()
    if (id && !success) cancel(id)
    if (success || polling) reload()
  }

  function visibility() {
    window.clearTimeout(timer)
    code.hidden = document.hidden
    if (!document.hidden && polling && !pending) void poll()
  }

  function fail(e: unknown) {
    if (closed) return
    resolving = undefined
    polling = false
    clearCode()
    if (id) {
      cancel(id)
      id = ""
    }
    panel.replaceChildren(el("p", "problem", errors[errorText(e)] || explain(e)))
  }

  async function poll() {
    if (closed || document.hidden) return
    pending = true
    try {
      const result = await service.CloudPollPairing(id)
      if (closed) return
      if (result.state === "completed") return finish(true)
      if (result.state === "approved" || result.state === "storage") clearCode()
      state.textContent =
        result.state === "retry"
          ? tr("正在重试…")
          : result.state === "storage"
            ? tr("无法使用系统密钥环，请先解锁密钥环再重试。")
            : result.state === "approved"
              ? tr("正在处理…")
              : waiting
      if (!document.hidden) timer = window.setTimeout(poll, result.delay)
    } catch (e) {
      fail(e)
    } finally {
      pending = false
    }
  }

  const expiry = (ms: number) => tr("{0} 到期", new Date(ms).toLocaleTimeString(locale()))
  async function claim(fingerprint: string) {
    panel.replaceChildren(el("p", "muted", tr("正在处理…")))
    try {
      const receipt = await service.CloudClaimPairing(id, fingerprint)
      if (closed) return
      hint.textContent = tr("只在刚才核对的电脑上输入这 8 位数字。验证码只能尝试一次。")
      code.textContent = receipt.code
      code.hidden = document.hidden
      state.textContent = waiting
      panel.replaceChildren(hint, code, el("p", "muted", expiry(receipt.expiresAt)), state)
      expires = window.setTimeout(clearCode, Math.max(receipt.expiresAt - Date.now(), 0))
      polling = true
      if (!document.hidden) timer = window.setTimeout(poll, 2500)
    } catch (e) {
      fail(e)
    }
  }

  async function resolve(file?: File) {
    const pasted = input.value.trim()
    if (!file && !pasted) return input.focus()
    scanner.cancel()
    image.value = input.value = ""
    panel.replaceChildren(el("p", "muted", file ? tr("正在本机识别配对码…") : tr("正在处理…")))
    try {
      const text = file ? await readPairImage(file) : pasted
      if (closed) return
      resolving = service.CloudResolvePairing(server, name, text)
      const offer = await resolving
      resolving = undefined
      if (closed) return cancel(offer.id)
      id = offer.id
      const fingerprint = offer.fingerprint
        .toUpperCase()
        .match(/.{1,4}/g)!
        .join(" ")
      panel.replaceChildren(
        el("strong", "", maskSecrets(offer.name || tr("未命名电脑"))),
        el("p", "muted", [offer.server, maskSecrets(offer.platform), expiry(offer.expiresAt)].join(" · ")),
        el("p", "", tr("请与电脑核对完整指纹。确认后将在本设备保存登录授权并信任该电脑。")),
        el("code", "", fingerprint),
        action(tr("指纹一致，继续配对"), () => claim(offer.fingerprint), "primary"),
      )
    } catch (e) {
      fail(e)
    }
  }

  image.onchange = () => {
    const file = image.files?.[0]
    if (file) void resolve(file)
  }
  panel.append(
    el("p", "muted", tr("请使用电脑上 DSH Remote 生成的配对码。")),
    input,
    image,
    row(
      action(tr("从图片识别"), () => image.click()),
      ...scanner.actions,
      action(tr("核对主机身份"), () => resolve(), "primary"),
    ),
    state,
  )
  document.addEventListener("visibilitychange", visibility)
  dialog.onclose = () => finish()
  dialog.append(panel, row(action(tr("取消"), () => finish())))
  dialog.showModal()
  input.focus()
  return () => finish()
}
