import { translatedLabels, tr } from "../i18n"
import { Events } from "@wailsio/runtime"
import { Mic } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { SpeechCatalog, SpeechProvider } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import type { Tool } from "../shell"
import { el } from "../ui"
import { action, card, row } from "./common"
import { openSpeechInput, speechError, usable } from "./speechInput"

const phases = translatedLabels({
  ready: "就绪",
  standby: "待机",
  waking: "正在唤醒",
  unavailable: "不可用",
  unprepared: "尚未准备",
  checking: "正在检查",
  downloading: "正在下载",
  loading: "正在加载",
  cancelling: "正在取消",
  cancelled: "已取消",
  failed: "准备失败",
})
const failure = translatedLabels({
  network: "网络错误",
  dns: "域名解析失败",
  timeout: "请求超时",
  certificate: "证书验证失败",
  integrity: "文件校验失败",
  storage: "存储空间不足或不可写",
})
function preparing(provider: SpeechProvider) {
  return ["checking", "downloading", "loading"].includes(provider.preparation.phase)
}
function status(provider: SpeechProvider) {
  const { phase, reason, download } = provider.preparation
  if (reason === "sign-in-required") return tr("需在主机登录 DeepSeek 或配置 API 密钥")
  if (download)
    return (
      failure[download.reason] || (download.status ? tr("下载失败（HTTP {0}）", download.status) : tr("下载失败"))
    )
  return phases[phase] || tr("未知状态")
}

export const speech: Tool = {
  id: "speech",
  get label() {
    return tr("语音输入")
  },
  get group() {
    return tr("配置")
  },
  icon: Mic,
  requiresConnection: true,
  mount(root, ctx) {
    const host = el("h2", "", tr("语音输入"))
    const error = el("p", "problem")
    error.setAttribute("role", "alert")
    const live = el("p", "muted")
    const list = el("div", "tool-list")
    const refresh = action(tr("刷新"), () => load())
    const test = action(tr("测试识别"), () => {
      closePreview = openSpeechInput()
    })
    test.disabled = true
    root.append(
      row(host, refresh, test),
      el(
        "p",
        "muted",
        tr("服务与模型由当前主机管理。点击聊天输入框旁的麦克风可录音或选择文件，识别结果只写入草稿。"),
      ),
      error,
      live,
      list,
    )
    let current = 0
    let stop: (() => void) | undefined
    let closePreview: (() => void) | undefined
    let pending = false
    let poll: number | undefined
    const languages = new Map<string, string>()
    const sources = new Map<string, string>()

    async function change(work: () => Promise<void>) {
      if (pending) return
      pending = true
      list.inert = refresh.disabled = true
      error.textContent = ""
      const version = current
      try {
        await work()
        languages.clear()
      } catch (e) {
        if (current === version) error.textContent = speechError(e)
      } finally {
        // A lost response is not permission to repeat a Host write.
        if (current === version) await load(true)
        pending = false
        list.inert = refresh.disabled = false
      }
    }
    function providerCard(p: SpeechProvider, catalog: SpeechCatalog, generation: string) {
      const selected = p.id === catalog.selection.providerId
      const subtitle = [p.location === "host-local" ? tr("主机本地") : tr("云端"), status(p)]
      if (selected) subtitle.push(catalog.selection.mode === "auto" ? tr("自动选中") : tr("当前默认"))
      const box = card(p.name, subtitle.join(" · "))
      const state = p.preparation
      if (state.phase === "downloading") {
        const progress = el("progress")
        progress.setAttribute("aria-label", tr("模型下载进度"))
        if (state.totalBytes > 0) {
          progress.max = state.totalBytes
          progress.value = state.completedBytes
        }
        const amount = (n: number) => (n / 1048576).toFixed(1)
        const size =
          state.totalBytes > 0
            ? `${amount(state.completedBytes)} / ${amount(state.totalBytes)} MiB`
            : `${amount(state.completedBytes)} MiB`
        box.append(row(progress, el("span", "muted", size)))
      }
      if (preparing(p)) {
        box.append(action(tr("取消准备"), () => change(() => service.SpeechCancelPreparation(generation, p.id))))
      } else if (["unprepared", "cancelled", "failed"].includes(state.phase)) {
        const controls = row()
        const source = el("select")
        source.setAttribute("aria-label", tr("模型下载来源"))
        source.add(new Option(tr("主机默认下载源"), ""))
        for (const url of p.downloadSources ?? []) source.add(new Option(url, url))
        source.value = sources.get(p.id) ?? ""
        source.onchange = () => sources.set(p.id, source.value)
        if (source.length > 1) controls.append(source)
        controls.append(
          action(tr("准备模型"), () => change(() => service.SpeechPrepare(generation, p.id, source.value))),
        )
        box.append(el("p", "muted", tr("准备模型可能需要主机下载文件。离开页面后主机将继续准备。")), controls)
      } else if (usable(state.phase)) {
        const language = el("select")
        language.setAttribute("aria-label", tr("识别语言"))
        for (const lang of p.languages ?? [])
          language.add(new Option(lang === "auto" ? tr("自动识别语言") : lang, lang))
        const saved = languages.get(p.id) ?? catalog.selection.language
        if (p.languages?.includes(saved)) language.value = saved
        language.onchange = () => languages.set(p.id, language.value)
        const controls = row()
        if (language.length) controls.append(language)
        controls.append(
          action(
            selected ? tr("保存语言") : tr("设为默认"),
            () => change(() => service.SpeechConfigure(generation, selected ? "" : p.id, language.value)),
            selected ? "" : "primary",
          ),
        )
        if (selected && catalog.selection.mode === "auto")
          controls.append(
            action(tr("固定使用此服务"), () =>
              change(() => service.SpeechConfigure(generation, p.id, language.value)),
            ),
          )
        box.append(controls)
      }
      return box
    }

    async function load(afterWrite = false) {
      const version = ++current
      stop?.()
      clearTimeout(poll)
      if (!afterWrite) error.textContent = ""
      live.textContent = tr("正在读取语音服务…")
      try {
        const target = await service.SpeechCatalog()
        if (current !== version) return
        const { generation, bridge } = target
        host.textContent = tr("语音输入 · {0}", target.host)
        live.textContent = ""
        function draw(cat: SpeechCatalog | null) {
          const providers = cat?.providers ?? []
          list.replaceChildren()
          test.disabled =
            bridge !== "ready" &&
            !providers.some(p => p.id === cat?.selection.providerId && usable(p.preparation.phase))
          if (!cat || !providers.length) {
            const missing = card(
              tr("主机未提供识别模型"),
              tr("可在主机插件中查找并启用 voice-input 语音输入插件包。"),
            )
            missing.append(action(tr("管理插件"), () => ctx.open("plugins")))
            list.append(missing)
          } else {
            if (cat.selection.mode === "explicit")
              list.append(
                row(
                  action(tr("改为主机自动选择"), () =>
                    change(() => service.SpeechConfigure(generation, "auto", "")),
                  ),
                ),
              )
            for (const provider of providers) list.append(providerCard(provider, cat, generation))
            const seconds = Math.min(600, cat.maxDurationSeconds, (cat.maxAudioBytes - 44) / 32000)
            list.append(
              el(
                "p",
                "muted",
                tr(
                  "音频最长 {0} 秒，最大 {1} MiB。",
                  Math.floor(seconds * 10) / 10,
                  (cat.maxAudioBytes / 1048576).toFixed(1),
                ),
              ),
            )
          }
          if (bridge) {
            list.append(
              card(
                tr("DeepSeek 云端（主机代理）"),
                bridge === "ready"
                  ? tr("可在每次识别时单独选择。确认后音频由主机转发给 DeepSeek，可能产生费用。")
                  : bridge === "sign-in-required"
                    ? tr("需在主机登录 DeepSeek 或配置 API 密钥。")
                    : tr("无法读取主机代理状态。"),
              ),
            )
          }
        }
        draw(target.catalog)
        if (!target.catalog) return
        let snapshot = target.catalog
        const off = Events.On("speech:" + generation, ({ data }) => {
          if (version !== current) return
          snapshot = data
          draw(snapshot)
        })
        const follow = service.SpeechFollow(generation)
        stop = () => {
          off()
          void follow.cancel()
        }
        const ended = () => {
          if (version !== current) return
          live.textContent = tr("实时更新已中断，可手动刷新。")
          if (snapshot.providers?.some(p => preparing(p) || p.preparation.phase === "cancelling")) {
            poll = window.setTimeout(() => {
              if (!pending) void load()
            }, 2000)
          }
        }
        void follow.then(ended, ended)
      } catch (e) {
        if (version !== current) return
        live.textContent = ""
        list.replaceChildren()
        test.disabled = true
        error.textContent = speechError(e)
      }
    }
    void load()
    return () => {
      current++
      closePreview?.()
      stop?.()
      clearTimeout(poll)
    }
  },
}
