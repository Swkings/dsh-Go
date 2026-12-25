import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import { type Entry, type Kind, raster, targetOf, titleOf } from "./workshopModel"

export interface Metadata {
  id: string
  kind: Kind
  title: { zh: string; en: string }
  description?: string
  tags?: string[]
  version: string
  minApp: string
  author: string
  source: string
  license: string
  category?: string
  previewSource?: string
  size: number
  sha256: string
}
export interface Plan {
  submissionId: string
  metadata: Metadata
  files: string[]
  preview?: string
}
export interface UploadOptions {
  uploads: boolean
  kinds: Kind[]
  licenses: string[]
  categories: Record<Kind, string[]>
  previews?: string[]
}

function labeled(text: string, input: HTMLElement) {
  const label = el("label", "", text)
  label.append(input)
  return label
}

export function publicationForm(
  entries: Entry[],
  login: string,
  caps: UploadOptions,
  categories: Record<string, string>,
  prepare: (args: Record<string, unknown>) => void,
  back: () => void,
) {
  const form = el("section", "ws-publish")
  const source = el("select")
  entries.forEach((entry, i) =>
    source.add(new Option((entry.kind === "pet" ? tr("桌宠") : tr("主题")) + " · " + titleOf(entry), String(i))),
  )
  const fields = el("div", "ws-fields")
  const warning = el("p", "problem")
  warning.setAttribute("role", "alert")
  const cancel = button(tr("返回列表"))
  cancel.onclick = back
  const next = button(tr("核对投稿内容"), undefined, "primary")
  form.append(labeled(tr("选择本机作品"), source), fields, warning, row(cancel, next))
  function update() {
    const item = entries[Number(source.value)]
    const id = field(tr("作品 ID"), "text", item.id)
    const zh = field(tr("中文标题"), "text", item.title.zh)
    const en = field(tr("英文标题"), "text", item.title.en)
    const version = field(tr("版本"), "text", "1.0.0")
    const minApp = field(tr("最低应用版本"), "text", "1.0.0")
    const author = field(tr("作者"), "text", item.author || login)
    const url = field(tr("来源"), "url", item.source || "https://github.com/" + login)
    const license = el("select")
    for (const value of caps.licenses) license.add(new Option(value, value))
    license.value = item.license || "LicenseRef-Author-Permission"
    const category = el("select")
    category.add(new Option(tr("未分类"), ""))
    for (const value of caps.categories?.[item.kind] ?? [])
      category.add(new Option(categories[value] || value, value))
    const description = field(tr("简介"), "text", item.description)
    const tags = field(tr("标签（用逗号分隔）"), "text", item.tags?.join(", "))
    const preview = field(tr("生成公开封面"), "checkbox")
    const previewSource = item.kind === "pet" ? "pet-idle" : "theme-preview"
    fields.replaceChildren(
      labeled(tr("作品 ID"), id),
      labeled(tr("作者"), author),
      labeled(tr("中文标题"), zh),
      labeled(tr("英文标题"), en),
      labeled(tr("版本"), version),
      labeled(tr("最低应用版本"), minApp),
      labeled(tr("许可证"), license),
      labeled(tr("分类"), category),
      labeled(tr("来源") + " (HTTPS)", url),
      labeled(tr("标签（用逗号分隔）"), tags),
      labeled(tr("简介"), description),
    )
    if (caps.previews?.includes(previewSource)) fields.append(labeled(tr("生成公开封面"), preview))
    function redactInputs() {
      let changed = false
      for (const field of [zh, en, author, url, tags, description]) {
        const value = maskSecrets(field.value)
        if (field.value !== value) {
          changed = true
          field.value = field === url ? "" : value
        }
      }
      warning.textContent = changed ? tr("已遮挡更多敏感内容，请重新核对。") : ""
      return changed
    }
    redactInputs()
    next.onclick = () => {
      if (redactInputs()) return
      prepare({
        ...targetOf(item),
        metadata: {
          id: id.value.trim(),
          title: { zh: zh.value.trim(), en: en.value.trim() },
          author: author.value.trim(),
          version: version.value.trim(),
          minApp: minApp.value.trim(),
          license: license.value,
          source: url.value.trim(),
          description: description.value.trim(),
          category: category.value,
          tags: tags.value
            .split(/[,，]/)
            .map(v => v.trim())
            .filter(Boolean),
          previewSource: preview.checked ? previewSource : "",
        },
      })
    }
  }
  source.onchange = update
  update()
  return form
}

export function publicationInfo(meta: Metadata) {
  const details = el("div", "ws-pub-summary")
  details.append(
    el("strong", "", maskSecrets(meta.title.zh + " / " + meta.title.en)),
    el(
      "small",
      "",
      meta.kind + " / " + meta.id + " · " + meta.version + " · " + tr("最低应用版本") + " " + meta.minApp,
    ),
  )
  for (const line of [
    meta.author + " · " + meta.license,
    meta.source,
    [meta.category, ...(meta.tags ?? [])].filter(Boolean).join(" · "),
    meta.description,
  ]) {
    if (line) details.append(el("div", "", maskSecrets(line)))
  }
  details.append(el("small", "", meta.size + " B · SHA-256 " + meta.sha256))
  return details
}

export function reviewPlan(plan: Plan, pending: boolean, onSubmit: () => void, back: () => void) {
  const area = el("section", "ws-review-plan")
  area.append(publicationInfo(plan.metadata))
  const files = el("ul")
  for (const file of plan.files) files.append(el("li", "", maskSecrets(file)))
  area.append(files)
  if (plan.metadata.previewSource) {
    area.append(el("small", "", tr("公开封面") + " · " + plan.metadata.previewSource))
    if (raster(plan.preview)) {
      const img = el("img")
      img.src = plan.preview!
      img.alt = tr("公开封面")
      area.append(img)
    }
  }
  const consent = field(tr("我确认有权公开分享这些内容。"), "checkbox")
  const submit = button(pending ? tr("核对并继续原投稿") : tr("确认投稿"), undefined, "primary")
  submit.disabled = true
  consent.onchange = () => (submit.disabled = !consent.checked)
  submit.onclick = onSubmit
  const cancel = button(tr("返回"))
  cancel.onclick = back
  area.append(
    el("p", "", tr("作品信息和清单中的文件将上传至 go.chimneys.ai，审核通过后公开。请核对授权和隐私。")),
    labeled(tr("我确认有权公开分享这些内容。"), consent),
    row(cancel, submit),
  )
  return area
}
