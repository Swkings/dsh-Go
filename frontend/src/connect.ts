import { tr } from "./i18n"
import { ArrowRight, Cloud, Laptop, Link2, LoaderCircle, MonitorSmartphone, Server, ShieldCheck } from "lucide"
import type { ToolContext } from "./shell"
import { button, el, errorText, icon, iconButton } from "./ui"

export function connectPage(ctx: ToolContext, mobile = false, mobileEngine = false) {
  const ohos = import.meta.env.MODE === "ohos"
  const page = el("section", "connect-page")
  const content = el("div", "connect-content")
  const intro = el("div", "connect-intro")
  const art = el("div", "ocean")
  art.append(el("i", "brand-mark"))
  intro.append(
    art,
    el("h2", "", tr("连接到 DSH")),
    el(
      "p",
      "",
      ohos && !mobileEngine
        ? tr("粘贴 dsh web 启动链接")
        : mobile && !mobileEngine
          ? tr("配对电脑，或连接正在运行的 DSH 主机。")
          : tr("启动本机引擎，或连接正在运行的 DSH 主机。"),
    ),
  )

  const local = button(tr("连接这台电脑"), Laptop, "primary connect-primary connect-local")
  const pair = button(tr("配对电脑"), MonitorSmartphone, mobile ? "primary connect-primary" : "manage")
  pair.onclick = () => ctx.open("pair")
  const cloud = button(tr("云端主机"), Cloud, "connect-cloud")
  cloud.onclick = () => ctx.open("cloudAccount")
  const manage = button(mobileEngine ? tr("管理手机引擎") : tr("管理本机引擎"), Server, "manage")
  manage.onclick = () => ctx.open(mobileEngine ? "mobile-engine" : "computer")

  const form = el("form")
  const label = el("label", "connect-link")
  label.append(icon(Link2))
  const url = el("input")
  url.type = "password"
  url.placeholder = tr("粘贴 dsh web 启动链接")
  url.setAttribute("aria-label", tr("启动链接"))
  url.autocomplete = "off"
  url.spellcheck = false
  url.required = true
  const connect = iconButton(tr("连接主机"), ArrowRight)
  connect.type = "submit"
  label.append(url)
  form.append(label, connect)

  const status = el("div", "connection-progress")
  status.setAttribute("role", "status")
  const privacy = el("div", "privacy")
  privacy.append(icon(ShieldCheck, 15), tr("启动链接仅用于本次连接"))
  content.append(intro)
  if (!ohos) content.append(mobile ? pair : local, el("div", "separator", tr("或使用启动链接")))
  content.append(form, privacy, status)
  if (!mobile) content.append(pair)
  if (!ohos) content.append(cloud)
  if (!mobile || mobileEngine) content.append(manage)
  page.append(content)

  async function run(action: () => Promise<void>) {
    if (local.disabled) return
    local.disabled = pair.disabled = cloud.disabled = manage.disabled = connect.disabled = url.disabled = true
    status.classList.remove("problem")
    status.replaceChildren(icon(LoaderCircle), tr("正在连接…"))
    try {
      await action()
    } catch (e) {
      status.classList.add("problem")
      status.textContent = errorText(e)
    } finally {
      local.disabled = pair.disabled = cloud.disabled = manage.disabled = connect.disabled = url.disabled = false
    }
  }
  local.onclick = () => run(ctx.connectLocal)
  form.onsubmit = e => {
    e.preventDefault()
    const launch = url.value.trim()
    url.value = ""
    if (launch) void run(() => ctx.connect(launch))
  }
  return page
}
