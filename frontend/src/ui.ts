import { tr, translatedLabels } from "./i18n"
import { Copy, X, createElement, type IconNode } from "lucide"
import { Marked } from "marked"
import DOMPurify from "dompurify"
import { maskSecrets } from "./privacy"

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, className = "", text = "") {
  const node = document.createElement(tag)
  if (className) node.className = className
  if (text) node.textContent = text
  return node
}

export function icon(node: IconNode, size = 18) {
  return createElement(node, { width: size, height: size, "aria-hidden": "true", "stroke-width": 1.8 })
}

export function button(text: string, node?: IconNode, className = "") {
  const b = el("button", className, text)
  b.type = "button"
  if (node) b.prepend(icon(node))
  return b
}

export function iconButton(title: string, node: IconNode) {
  const b = button("", node, "icon-button")
  setIconTitle(b, title)
  return b
}

export function setIconTitle(b: HTMLButtonElement, title: string) {
  b.title = title
  b.setAttribute("aria-label", title)
}

let timer: number
export function notify(text: string) {
  const notice = document.getElementById("notice")!
  notice.textContent = maskSecrets(text)
  clearTimeout(timer)
  timer = window.setTimeout(() => (notice.textContent = ""), 4300)
}

const transportErrors = translatedLabels({
  "host-changed": "本机 Agent 主机已更换或停止，请重新检查状态。",
  "host-stop-timeout": "等待主机停止超时，无法确认主机是否已停止。",
  "host-autostart-unchanged": "系统未应用自动启动设置，请检查系统权限后重试。",
  "host-invalid-response": "本机 Agent 主机返回了无效的响应。",
  "dsh/chat-option-invalid": "请重新选择新对话选项。",
  "dsh/chat-create-failed": "主机未确认创建结果。请先检查会话列表。",
  "dsh/chat-preset-unconfirmed": "会话已创建，但主机未确认预设。请先检查新会话。",
  "dsh/chat-permission-failed": "主机未确认权限，草稿未发送。请核对后重试。",
  "dsh/chat-model-failed": "主机未确认模型，草稿未发送。请核对后重试。",
  "dsh/invalid-login": "启动链接无效。请粘贴 dsh web 输出的完整链接。",
  "ohos/bridge-unavailable": "无法连接到鸿蒙应用。请重新打开应用。",
  "ohos/invalid-response": "鸿蒙应用返回了无效的响应。",
  "ohos/unsupported": "鸿蒙版暂不支持此操作。",
  "ohos/encoding": "鸿蒙应用无法编码返回数据。",
  "ohos/invalid-arguments": "提交给鸿蒙应用的参数无效。",
})

export function errorText(error: unknown) {
  const text = error instanceof Error ? error.message : String(error)
  return transportErrors[text] ? transportErrors[text] + " (" + text + ")" : maskSecrets(text)
}

export function modal(title: string) {
  const dialog = el("dialog")
  const close = iconButton(tr("关闭"), X)
  close.onclick = () => dialog.close()
  const head = el("header")
  head.append(el("h2", "", title), close)
  dialog.setAttribute("aria-label", title)
  dialog.append(head)
  dialog.onclose = () => dialog.remove()
  document.body.append(dialog)
  return dialog
}

export function copyButton(getText: () => string) {
  const b = iconButton(tr("复制"), Copy)
  b.onclick = async () => {
    try {
      await navigator.clipboard.writeText(getText())
      notify(tr("已复制"))
    } catch {
      notify(tr("无法访问剪贴板，请选中文本手动复制"))
    }
  }
  return b
}

// Host output never gets to navigate the WebView or request network resources.
const parser = new Marked({
  renderer: {
    html({ text }) {
      return el("span", "", text).innerHTML
    },
    image({ text }) {
      return el("span", "", text || tr("[图片]")).outerHTML
    },
    link({ text, href }) {
      return el("span", "link-text", text === href ? text : text + " (" + href + ")").outerHTML
    },
  },
})

export function markdown(text: string) {
  const body = el("div", "markdown")
  body.append(
    DOMPurify.sanitize(parser.parse(text, { async: false }), {
      ALLOWED_TAGS: [
        "p",
        "br",
        "hr",
        "strong",
        "em",
        "del",
        "span",
        "code",
        "pre",
        "blockquote",
        "ol",
        "ul",
        "li",
        "table",
        "thead",
        "th",
        "tbody",
        "tr",
        "td",
        "h1",
        "h2",
        "h3",
        "h4",
        "h5",
        "h6",
      ],
      ALLOWED_ATTR: ["start", "class"],
      RETURN_DOM_FRAGMENT: true,
    }) ?? text,
  )
  for (const block of body.querySelectorAll("pre")) {
    block.prepend(copyButton(() => block.textContent || ""))
  }
  return body
}
