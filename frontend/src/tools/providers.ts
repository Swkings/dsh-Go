import { api, type ProviderProfile, type ProviderSettings } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { secretInput } from "./agentConfig"
import { row } from "./common"
import { protocols, providerDialog, providerForm } from "./providerForm"

const errors = translatedLabels({
  "provider/unavailable": "无法读取服务商配置，请检查主机版本和连接。",
  "provider/read-only": "服务商配置为只读。",
  "provider/invalid": "请检查服务地址、协议和模型 ID。",
  "provider/invalid-key": "请只输入密钥本身，使用可打印的 ASCII 字符，不加引号或变量名。",
  "provider/discovery-failed": "无法获取模型，请检查服务地址和密钥。",
  "provider/conflict": "服务商配置已变化，请刷新后核对。",
  "provider/rejected": "主机拒绝了更改",
  "provider/unverified": "主机未确认写入结果。请先刷新核对。",
  "provider/changed": "连接已更换，请重新打开「模型与权限」。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

type Panel = ReturnType<typeof providerDialog>

function identity(profile: ProviderProfile) {
  return maskSecrets([profile.name, profile.id].filter(Boolean).join(" · "))
}

function endpoint(profile: ProviderProfile) {
  const protocol = protocols[profile.api] ?? profile.api
  return el("p", "muted", maskSecrets([protocol, profile.baseURL].filter(Boolean).join(" · ")))
}

export function mountProviders(root: HTMLElement, host: string, updated: () => void) {
  const section = el("section", "tool-card provider-settings")
  const refresh = button(tr("刷新"))
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const list = el("div", "tool-list")
  section.append(row(el("h3", "", tr("自定义服务商")), refresh), status, problem, list)
  root.append(section)
  let connection: string | undefined
  let active: Panel | undefined
  let closed = false

  async function run(
    kind: "read" | "write" | "discover",
    task: (connection: string) => Promise<void>,
    form?: Panel,
  ) {
    if (closed || refresh.disabled || (form ? !form.dialog.open : active?.dialog.open)) return
    refresh.disabled = list.inert = true
    if (form) form.body.inert = true
    const progress = form ?? { status, problem }
    progress.problem.textContent = ""
    progress.status.textContent = kind === "read" ? tr("正在读取…") : tr("正在处理…")
    try {
      const current = await api.promptConnection()
      if (closed || (form && !form.dialog.open)) return
      if (connection !== undefined && connection !== current) throw new Error("provider/changed")
      connection = current
      await task(current)
    } catch (e) {
      if (closed) return
      const raw = e instanceof Error ? e.message : String(e)
      const fallback = kind === "read" ? "unavailable" : kind === "write" ? "unverified" : "discovery-failed"
      const code = errors[raw] ? raw : "provider/" + fallback
      // A failed read-back can follow a successful commit. Make a fresh
      // snapshot mandatory before offering another change.
      const retryable = [
        "provider/invalid",
        "provider/invalid-key",
        "provider/discovery-failed",
        "provider/rejected",
      ]
      if (!retryable.includes(code)) {
        form?.dialog.close()
        list.replaceChildren()
        status.textContent = ""
      }
      const error = form?.dialog.open ? form.problem : problem
      error.textContent = errors[code]
    } finally {
      progress.status.textContent = ""
      if (form) form.body.inert = false
      refresh.disabled = list.inert = false
    }
  }

  function save(form: Panel, request: (connection: string) => Promise<ProviderSettings>, message: string) {
    void run(
      "write",
      async current => {
        const next = await request(current)
        if (closed) return
        const open = form.dialog.open
        if (open) form.dialog.close()
        render(next)
        status.textContent = message
        updated()
        if (!open || !next.createdId || !next.writable) return
        const profile = next.providers.find(item => item.id === next.createdId)
        if (profile?.keyWritable) editKey(next.revision, profile, message)
      },
      form,
    )
  }

  function editKey(revision: number, profile: ProviderProfile, message = "") {
    const form = (active = providerDialog(tr("{0} · API 密钥", identity(profile)), "provider-key", host))
    const input = secretInput(form.dialog, tr("输入密钥，仅保存到当前 DSH 主机"))
    const submit = button(tr("保存密钥"), undefined, "primary")
    if (message) form.body.append(el("p", "", message))
    form.body.append(
      el("small", "", tr("密钥将保存在当前主机。请确认下方服务地址可信。")),
      endpoint(profile),
      input,
      submit,
    )
    submit.onclick = () => {
      const key = input.value.trim()
      input.value = ""
      if (!key) {
        form.problem.textContent = tr("请输入密钥")
        input.focus()
        return
      }
      save(form, c => api.setProviderKey(c, revision, profile.id, key), tr("密钥已保存。"))
    }
    form.dialog.showModal()
    input.focus()
  }

  function remove(revision: number, profile: ProviderProfile, key: boolean) {
    const title = key ? tr("移除密钥？") : tr("移除服务商")
    const form = (active = providerDialog(title, "provider-confirm", host))
    const warning = key
      ? tr("当前主机上依赖它的会话将无法继续请求模型。")
      : tr("移除服务商不会删除密钥。如需删除，请先单独移除密钥。")
    const cancel = button(tr("取消"))
    cancel.onclick = () => form.dialog.close()
    const submit = button(tr("确认移除"), undefined, "danger")
    submit.onclick = () => {
      const request = key ? api.removeProviderKey : api.removeProvider
      save(form, c => request(c, revision, profile.id), key ? tr("密钥已移除。") : tr("服务商已移除。"))
    }
    form.body.append(
      el("strong", "", identity(profile)),
      endpoint(profile),
      el("p", "", warning),
      row(cancel, submit),
    )
    form.dialog.showModal()
  }

  function render({ writable, providers, revision }: ProviderSettings) {
    list.replaceChildren()
    if (writable) {
      const add = button(tr("添加服务商"), undefined, "primary provider-add")
      add.onclick = () => {
        const form = (active = providerDialog(tr("添加服务商"), "provider-create", host))
        providerForm(
          form,
          task => void run("discover", task, form),
          draft => save(form, c => api.createProvider(c, revision, draft), tr("服务商已创建，请单独保存密钥。")),
        )
        form.dialog.showModal()
      }
      list.append(row(add, el("small", "", maskSecrets(host))))
    } else list.append(el("small", "", errors["provider/read-only"]))
    if (!providers.length) list.append(el("p", "muted", tr("没有可在此管理的自定义服务商。")))
    for (const profile of providers) {
      const line = el("div", "tool-list provider-profile")
      const heading = row(
        el("strong", "", identity(profile)),
        el("small", "", profile.configured ? tr("主机已保存密钥") : tr("尚未配置")),
      )
      line.append(heading, endpoint(profile))
      if (profile.models.length) {
        const models = el("details")
        models.append(el("summary", "", tr("模型") + " · " + profile.models.length))
        for (const model of profile.models) models.append(el("p", "muted", maskSecrets(model.id)))
        line.append(models)
      }
      const controls = row()
      if (writable && profile.keyWritable) {
        const edit = button(
          profile.configured ? tr("更新 API 密钥") : tr("添加 API 密钥"),
          undefined,
          "provider-edit-key",
        )
        edit.onclick = () => editKey(revision, profile)
        controls.append(edit)
        if (profile.configured) {
          const unset = button(tr("删除密钥"), undefined, "danger provider-remove-key")
          unset.onclick = () => remove(revision, profile, true)
          controls.append(unset)
        }
      }
      if (writable && profile.removable) {
        const drop = button(tr("移除服务商"), undefined, "danger provider-remove")
        drop.onclick = () => remove(revision, profile, false)
        controls.append(drop)
      }
      if (controls.childElementCount) line.append(controls)
      else heading.append(el("small", "", tr("只读")))
      list.append(line)
    }
  }

  function load() {
    void run("read", async current => {
      const state = await api.providers(current)
      if (!closed) render(state)
    })
  }
  refresh.onclick = load
  load()
  return () => {
    closed = true
    active?.dialog.close()
  }
}
