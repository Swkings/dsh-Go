import { tr } from "../i18n"
import { agent } from "../api"
import { el } from "../ui"
import { action, card, confirmAction, field, row } from "./common"
import { choice, configPanel, secretInput, type Refresh } from "./agentConfig"
import type { Frame } from "./agentTranscript"

const protocols = {
  openai: "OpenAI Chat Completions",
  responses: "OpenAI Responses",
  anthropic: "Anthropic Messages",
  gemini: "Google Gemini",
}

function editChannel(all: Frame[], changed: Refresh, channel?: Frame) {
  const { dialog, body, run } = configPanel(channel ? tr("编辑模型渠道") : tr("新建模型渠道"))
  const name = field(tr("渠道名称"), "text", channel?.name)
  const key = secretInput(
    dialog,
    channel && channel.hasKey !== false ? tr("API 密钥（留空则沿用）") : tr("API 密钥"),
  )
  const transport = choice(
    tr("连接方式"),
    { direct: tr("直连"), gateway: tr("本机网关 · 协议转换") },
    channel?.transport,
  )
  const models = field(tr("模型 ID，以逗号分隔，首个为默认模型"), "text", channel?.models.join(", "))
  const endpoints = el("div", "tool-list")
  const addresses = Object.entries(protocols).map(([id, label]) => {
    const value = channel?.endpoints[id]
    const toggle = field(label, "checkbox")
    toggle.checked = channel ? value !== undefined : id === "openai"
    const input = field(tr("{0} 地址", label), "url", value)
    const heading = el("label", "tool-row")
    heading.append(toggle, label)
    input.hidden = !toggle.checked
    toggle.onchange = () => {
      input.hidden = !toggle.checked
    }
    toggle.disabled = input.readOnly = !!channel?.privateSettings
    endpoints.append(heading, input)
    return { id, toggle, input }
  })
  const authHeader = choice(
    tr("认证头"),
    { auto: tr("自动选择认证头"), bearer: "Bearer", "x-api-key": "x-api-key", "x-goog-api-key": "x-goog-api-key" },
    channel?.authHeader,
  )
  const provider = field(tr("Pi 提供商 ID（可选）"), "text", channel?.piProvider)
  const advanced = el("details", "agent-details")
  const slots = Object.entries({
    default: tr("默认"),
    opus: "Opus",
    sonnet: "Sonnet",
    haiku: "Haiku",
    fast: tr("快速"),
    subagent: tr("子代理"),
  }).map(([slot, label]) => ({ slot, input: field(tr("{0}模型", label), "text", channel?.modelSlots?.[slot]) }))
  const fallback = all
    .filter(item => item.id !== channel?.id)
    .map(item => {
      const input = field(item.name, "checkbox")
      input.checked = !!channel?.fallbackIds?.includes(item.id)
      const label = el("label", "tool-row")
      label.append(input, item.name)
      return { input, label, id: item.id }
    })
  const options = el("div", "tool-list")
  options.append(authHeader, provider, el("strong", "", tr("模型分配（可选）")), ...slots.map(item => item.input))
  if (fallback.length) options.append(el("strong", "", tr("网关备用渠道")), ...fallback.map(item => item.label))
  advanced.append(el("summary", "", tr("认证、模型分配与备用渠道")), options)
  const save = action(
    tr("保存渠道"),
    () =>
      confirmAction(tr("保存到本机"), tr("确认地址可信。主机会将更改同步给使用该渠道的 Agent。"), async () => {
        const selected = addresses.filter(item => item.toggle.checked)
        if (!name.value.trim() || (!key.value && (!channel || channel.hasKey === false)) || !selected.length)
          throw new Error(tr("请填写渠道名称和密钥，并选择至少一种协议。"))
        if (
          transport.value === "direct" &&
          selected.some(({ id, input }) => id !== "gemini" && !input.value.trim())
        )
          throw new Error(tr("请填写已选协议的地址。"))
        const prior = (channel?.fallbackIds ?? []) as string[]
        const ids = fallback.filter(item => item.input.checked).map(item => item.id)
        await agent("channel-save", {
          channelId: channel?.id,
          name: name.value.trim(),
          ...(key.value ? { key: key.value } : {}),
          models: models.value
            .split(/[,，]/)
            .map(s => s.trim())
            .filter(Boolean),
          transport: transport.value,
          endpoints: Object.fromEntries(selected.map(({ id, input }) => [id, input.value.trim()])),
          authHeader: authHeader.value,
          piProvider: provider.value.trim() || null,
          modelSlots: Object.fromEntries(slots.map(({ slot, input }) => [slot, input.value.trim()])),
          fallbackIds: [...prior.filter(id => ids.includes(id)), ...ids.filter(id => !prior.includes(id))],
        })
        key.value = ""
        dialog.close()
        await changed()
      }),
    "primary",
  )
  body.append(
    name,
    key,
    transport,
    endpoints,
    el(
      "small",
      "",
      channel?.privateSettings
        ? tr("自定义请求头和环境变量将保留。更换地址请新建渠道。")
        : tr("更换地址须重新输入密钥。选择网关或 Gemini 时，空地址使用该协议的官方服务。"),
    ),
    models,
  )
  if (channel && channel.hasKey !== false)
    body.append(
      run(tr("从已保存的地址获取模型"), async () => {
        const reply = await agent("channel-models", { channelId: channel.id })
        models.value = reply.models.join(", ")
      }),
    )
  body.append(advanced, save)
}

export function channels(refresh: Refresh) {
  const { dialog, body, notice, run, report } = configPanel(tr("本机模型渠道"))
  const list = el("div", "tool-list")
  const status = el("p", "muted", tr("正在读取渠道…"))
  let items: Frame[] = []
  const add = action(tr("新建渠道"), () => editChannel(items, changed), "primary")
  add.disabled = true
  const changed = async () => {
    await Promise.all([read(), refresh()])
  }

  async function bind(channel: Frame, target: Frame, on: boolean, restartLive = false) {
    const result = await agent("channel-use", { channelId: channel.id, backend: target.backend, on, restartLive })
    await changed()
    if (!dialog.open) return
    if (result.restartRequired) {
      status.textContent = tr("已更新新会话使用的配置。现有会话继续使用原配置。")
      const affected = target.liveCount
      status.append(
        run(
          tr("结束旧会话"),
          async () =>
            confirmAction(
              tr("结束此 Agent 的运行中会话？"),
              tr(
                "{0} 当前有 {1} 个活跃会话，包括其他设备打开的会话。确认将终止该 Agent 的全部运行中任务。",
                target.label,
                affected,
              ),
              () => bind(channel, target, on, true),
            ),
          "danger",
        ),
      )
    } else if (result.closedLive)
      status.textContent = tr("已结束 {0} 个会话。重新打开后使用新配置。", result.closedLive)
    else if (result.hotSwitched) status.textContent = tr("已切换，当前会话的下一次请求将使用新渠道。")
    else status.textContent = tr("已更新 {0} 的渠道配置。", target.label)
  }

  function render(item: Frame, targets: Frame[]) {
    const lines = Object.entries(item.endpoints).map(
      ([id, address]) => protocols[id as keyof typeof protocols] + " · " + (address || tr("官方地址")),
    )
    const panel = card(
      item.name + " · " + (item.transport === "gateway" ? tr("网关") : tr("直连")),
      lines.join(" / "),
    )
    const selected = targets.filter(t => item.uses.includes(t.backend))
    panel.append(
      el(
        "p",
        "",
        selected.length ? tr("使用中 · {0}", selected.map(t => t.label).join("、")) : tr("尚未绑定 Agent"),
      ),
    )
    if (item.models.length) panel.append(el("small", "", item.models.join("、")))
    const controls = row(
      action(tr("编辑"), () => editChannel(items, changed, item)),
      action(
        tr("删除"),
        () =>
          confirmAction(tr("删除渠道"), tr("主机会从所有 Agent 解除 {0} 并移除其密钥。", item.name), async () => {
            await agent("channel-remove", { channelId: item.id })
            await changed()
          }),
        "danger",
      ),
    )
    if (item.hasKey !== false)
      controls.prepend(
        run(tr("测试连接"), async () => {
          status.textContent = tr("正在检查 {0} 的模型列表…", item.name)
          const result = await agent("channel-test", { channelId: item.id })
          status.textContent =
            item.name +
            " · " +
            (result.ok
              ? tr("已连接，{0} 个模型", result.modelCount)
              : result.status
                ? "HTTP " + result.status
                : tr("无法连接")) +
            " · " +
            result.latencyMs +
            " ms"
        }),
      )
    else panel.append(el("p", "problem", tr("请编辑渠道以补充密钥。")))
    const allowed = targets.filter(t => item.fits.includes(t.backend) || item.uses.includes(t.backend))
    if (allowed.length) {
      const select = choice(
        tr("目标 Agent"),
        Object.fromEntries(allowed.map(t => [t.backend, t.label + (t.installed ? "" : tr("（未安装）"))])),
      )
      const apply = row(select)
      const update = () => {
        const target = allowed.find(t => t.backend === select.value)!
        const attached = item.uses.includes(target.backend)
        const label = attached ? tr("停用") : target.active && target.mode !== "many" ? tr("切换渠道") : tr("启用")
        const toggle = action(label, () =>
          confirmAction(
            label,
            tr(
              "{0} 将{1}{2}。已通过本机网关连接的会话可能立即切换。",
              target.label,
              attached ? tr("停用") : tr("使用"),
              item.name,
            ),
            () => bind(item, target, !attached),
          ),
        )
        toggle.disabled = !attached && item.hasKey === false
        apply.replaceChildren(select, toggle)
      }
      select.onchange = update
      update()
      panel.append(apply)
    }
    panel.append(controls)
    return panel
  }

  async function read() {
    const snapshot = await agent("channels")
    if (!dialog.open) return
    items = snapshot.channels
    status.textContent = items.length
      ? tr("共 {0} 个渠道。测试连接只请求模型列表。", items.length)
      : tr("添加服务地址和密钥，然后选择使用该渠道的 Agent。")
    notice.textContent = ""
    list.replaceChildren(...items.map(item => render(item, snapshot.targets)))
    add.disabled = false
  }
  body.append(row(add, run(tr("刷新"), read)), status, list)
  void read().catch(report)
}
