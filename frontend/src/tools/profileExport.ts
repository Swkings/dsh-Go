import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { button, el, notify } from "../ui"
import { card, row } from "./common"

export function profileExport(host: string | undefined, closed: () => boolean) {
  const panel = card(tr("导出主机设置"), tr("只导出勾选的用户偏好，不含账号、密钥、脚本和插件。"))
  const load = button(tr("读取可导出的设置"))
  const listing = el("div", "profile-export")
  const output = el("div", "profile-output")
  output.setAttribute("aria-live", "polite")
  panel.append(row(el("strong", "", host), load), listing, output)
  function failure() {
    listing.replaceChildren()
    output.replaceChildren(el("p", "problem", tr("无法导出设置，请重新读取后再试。")))
  }

  load.onclick = async () => {
    load.disabled = true
    listing.replaceChildren()
    output.replaceChildren(el("p", "muted", tr("正在处理…")))
    try {
      const source = (await service.ReadProfileExport())!
      if (closed()) return
      output.replaceChildren()
      if (!source.fields?.length) {
        output.append(el("p", "muted", tr("没有可导出的用户偏好。")))
        return
      }
      const fields = source.fields
      const save = button(tr("另存为") + " .dshgo")
      const encode = button(tr("生成配置码"))
      const inputs = fields.map(field => {
        const label = el("label", "tool-row")
        const check = el("input")
        check.type = "checkbox"
        check.onchange = () => {
          output.replaceChildren()
          update(false)
        }
        label.append(check, el("span", "", field.namespace + "." + field.field + " · " + String(field.value)))
        listing.append(label)
        return check
      })
      function update(busy: boolean) {
        load.disabled = busy
        for (const check of inputs) check.disabled = busy
        save.disabled = encode.disabled = busy || !inputs.some(check => check.checked)
      }
      async function submit(file: boolean) {
        update(true)
        const selection = {
          connection: source.connection,
          fields: fields.filter((_, i) => inputs[i].checked),
        }
        output.replaceChildren(el("p", "muted", tr("正在处理…")))
        try {
          if (file) {
            const saved = await service.SaveProfile(selection)
            if (!closed()) output.replaceChildren(el("p", "muted", saved ? tr("文件已保存") : tr("已取消")))
          } else {
            const code = await service.ProfileCode(selection)
            if (!closed()) output.replaceChildren(codeView(code))
          }
        } catch {
          if (!closed()) failure()
        } finally {
          update(false)
        }
      }
      save.onclick = () => submit(true)
      encode.onclick = () => submit(false)
      listing.append(row(save, encode))
      update(false)
    } catch {
      if (!closed()) failure()
    } finally {
      load.disabled = false
    }
  }
  return panel
}

function codeView(text: string) {
  const field = el("textarea")
  field.readOnly = true
  field.setAttribute("aria-label", tr("配置码"))
  field.value = text
  const copy = button(tr("复制"))
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(text)
      notify(tr("已复制"))
    } catch {
      field.select()
      notify(tr("无法访问剪贴板，请选中文本手动复制"))
    }
  }
  return row(field, copy)
}
