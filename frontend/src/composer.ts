import { System } from "@wailsio/runtime"
import { takePhoto, type CameraBridge } from "./camera"
import { attachmentChoice } from "./gallery"
import { locale, tr } from "./i18n"
import { ArrowUp, FileText, FolderOpen, ImagePlus, Mic, Paperclip, Square, X } from "lucide"
import { api, type ChatSetup, type Image } from "./api"
import { addFiles, formats, maxAttachments, releasePendingFiles, type PendingFile } from "./promptFiles"
import { maskSecrets } from "./privacy"
import { normalizeQuote, quoteChip } from "./quote"
import { References } from "./references"
import { SlashPicker, type SlashChoice } from "./slash"
import { el, errorText, icon, iconButton, notify, setIconTitle } from "./ui"
import { requestID } from "./requestID"
import type { PendingQuestions } from "./requests"
import { insertComposerToken, insertSkillToken, skillPosition } from "./composerSkill"
import { ComposerEditor } from "./composerEditor"
import { enterHint, enterSends } from "./composerKeys"
import { TurnDelivery } from "./turnDelivery"

export class Draft {
  declare setup?: ChatSetup
  text = ""
  cwd = ""
  images: Image[] = []
  files: PendingFile[] = []
  originalPrompt = ""
  skills: string[] = []
  quote = ""
  delivering = false
  requestID = ""
  sending = false
  loading = false
  problem = ""
}

export class Composer {
  readonly root = el("div", "composer")
  private message = el("textarea")
  private composing = false
  private lastEscape?: number
  private stopping?: symbol
  private editor = new ComposerEditor(
    this.message,
    () => this.closeSuggestions(),
    () => this.resize(),
    () => this.composing,
  )
  private directory = el("input")
  private workspace = ""
  private recent?: string
  private previews = el("div", "previews")
  private uploading = el("small", "muted")
  private problem = el("p", "problem")
  private submit = iconButton(tr("发送"), ArrowUp)
  private cancel = iconButton(tr("停止生成"), Square)
  private attach = iconButton(tr("添加图片"), ImagePlus)
  private allowFiles = false
  private picker = this.makePicker()
  private choice?: HTMLDialogElement
  private pickerSession = ""
  private pickerScope = ""
  private allowImages: boolean
  private fileActions?: HTMLElement
  readonly references?: References
  readonly slash?: SlashPicker
  readonly delivery?: TurnDelivery
  private questions?: PendingQuestions
  private microphone = iconButton(tr("语音输入"), Mic)
  private synchronizing = false
  private closeSpeech?: () => void
  private draft = new Draft()
  private quoteSlot = el("div", "quote-slot")

  constructor(
    send: (draft: Draft) => Promise<void>,
    stop: () => Promise<void>,
    options: {
      edited?: (text: string) => void
      placeholder?: string
      images?: boolean
      fileActions?: HTMLElement
      session?: boolean
      command?: (draft: Draft, choice: SlashChoice, line: string) => Promise<boolean>
      call?: HTMLButtonElement
      usage?: HTMLButtonElement
      speech?: (insert: (text: string) => void) => () => void
    } = {},
  ) {
    const form = el("form")
    if (options.session) {
      this.references = new References(this.message)
      this.delivery = new TurnDelivery(this.submit, () => this.update())
      this.root.append(this.delivery.root)
    }
    const command = options.command
    if (command)
      this.slash = new SlashPicker(
        this.message,
        (id, scope) => api.commands(id, scope),
        (choice, line) => void this.perform(draft => command(draft, choice, line)),
        () =>
          !!(
            this.draft.images.length ||
            this.draft.files.length ||
            this.draft.originalPrompt ||
            this.draft.quote ||
            this.draft.skills.length
          ),
      )
    this.message.placeholder = options.placeholder ?? tr("给 DSH 发送消息…")
    this.allowImages = options.images !== false
    this.fileActions = options.fileActions
    this.attach.hidden = !this.allowImages && !this.fileActions
    this.message.setAttribute("aria-label", tr("消息"))
    this.message.rows = 2
    this.message.oninput = () => {
      this.draft.originalPrompt = ""
      this.draft.text = this.message.value
      this.draft.skills = this.draft.skills.filter(name => skillPosition(this.draft.text, name) >= 0)
      options.edited?.(this.draft.text)
      this.changed()
      this.resize()
    }
    this.message.addEventListener("compositionstart", () => {
      this.composing = true
      this.lastEscape = undefined
    })
    this.message.addEventListener("compositionend", () => (this.composing = false))
    this.message.addEventListener("blur", () => {
      this.composing = false
      this.lastEscape = undefined
    })
    this.message.onkeydown = e => {
      const lastEscape = this.lastEscape
      this.lastEscape = undefined
      if (e.defaultPrevented || this.composing || e.isComposing || e.keyCode === 229) return
      if (this.editor.active) {
        if (e.key === "Escape") {
          e.preventDefault()
          this.editor.close(true)
        }
        return
      }
      if (this.references?.keydown(e) || this.slash?.keydown(e)) return
      if (e.key === "Escape" && !this.cancel.hidden) {
        e.preventDefault()
        if (this.synchronizing || this.draft.sending || this.cancel.disabled) return
        if (e.repeat) this.lastEscape = lastEscape
        else if (lastEscape !== undefined && e.timeStamp - lastEscape <= 500) this.cancel.click()
        else this.lastEscape = e.timeStamp
        return
      }
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey || (!e.shiftKey && !e.altKey && enterSends()))) {
        e.preventDefault()
        if (!e.repeat) form.requestSubmit()
      }
    }
    this.message.onpaste = e => {
      if (!this.attach.hidden && e.clipboardData?.files.length) {
        e.preventDefault()
        void this.add(e.clipboardData.files)
      }
    }
    form.ondragover = e => e.preventDefault()
    form.ondrop = e => {
      e.preventDefault()
      if (e.dataTransfer?.files.length) void this.add(e.dataTransfer.files)
    }
    if (this.fileActions) this.acceptFiles(true)
    this.editor.bindAttachment(this.attach, () => {
      if (!options.session || !System.IsMobile()) return this.picker.click()
      this.choice = attachmentChoice(this.allowFiles, source => {
        const camera = source === "camera"
        if (camera && this.draft.images.length + this.draft.files.length >= maxAttachments) {
          this.draft.problem = tr("每条消息最多添加 9 个附件。")
          return this.update()
        }
        if (camera && window.dshCamera) return void this.add(window.dshCamera)
        this.picker.multiple = !camera
        if (camera) this.picker.setAttribute("capture", "environment")
        else this.picker.removeAttribute("capture")
        this.picker.accept = source !== "original" ? "image/*" : this.allowFiles ? "" : formats.join(",")
        this.picker.click()
      })
    })
    this.directory.placeholder = tr("默认工作目录")
    this.directory.setAttribute("aria-label", tr("主机工作目录"))
    this.directory.oninput = () => (this.draft.cwd = this.directory.value.trim())
    const folder = el("label", "directory")
    folder.append(icon(FolderOpen, 16), this.directory)

    this.cancel.hidden = true
    this.cancel.onclick = async () => {
      if (this.cancel.hidden || this.cancel.inert || this.cancel.disabled) return
      this.lastEscape = undefined
      const owner = Symbol()
      this.stopping = owner
      this.cancel.disabled = true
      try {
        await stop()
      } catch (e) {
        if (this.stopping === owner) notify(errorText(e))
      } finally {
        if (this.stopping === owner) this.releaseStop()
      }
    }
    this.submit.type = "submit"
    this.submit.classList.add("primary")
    const bar = el("div", "compose-bar")
    bar.append(this.attach)
    const openSpeechInput = options.speech
    if (openSpeechInput) {
      bar.append(this.microphone)
      this.microphone.onclick = () => {
        const draft = this.draft
        this.closeSpeech?.()
        this.closeSpeech = openSpeechInput(text => {
          if (draft !== this.draft || draft.sending) return
          this.message.setRangeText(text, this.message.selectionStart, this.message.selectionEnd, "end")
          this.message.dispatchEvent(new Event("input"))
          this.message.focus()
        })
      }
    }
    if (options.call) bar.append(options.call)
    bar.append(folder, el("span", "enter-hint", enterHint()))
    if (options.usage) bar.append(options.usage)
    bar.append(this.cancel, this.submit)
    if (this.references) form.append(this.references.root)
    if (this.slash) form.append(this.slash.root)
    if (options.session) form.append(this.quoteSlot)
    this.uploading.setAttribute("role", "status")
    form.append(this.previews)
    if (this.fileActions) form.append(this.fileActions)
    form.append(this.uploading, this.editor.root, this.picker, bar)
    this.problem.setAttribute("role", "alert")
    this.root.append(this.problem, form)

    form.onsubmit = async e => {
      e.preventDefault()
      if (this.editor.active || this.submit.disabled || this.references?.pickHighlighted()) return
      const draft = this.draft
      const text = draft.text
      if (
        this.slash &&
        !draft.skills.length &&
        !draft.originalPrompt &&
        !draft.quote &&
        text.trimStart().startsWith("/")
      ) {
        const answer = this.answer
        if ((await this.slash.submit()) || draft !== this.draft || text !== draft.text || answer !== this.answer)
          return
      }
      await this.perform(async draft => {
        // A retry of unchanged input must use the original receipt ID.
        if (!this.answer) draft.requestID ||= requestID()
        await send(draft)
        return true
      })
    }
  }

  private async perform(run: (draft: Draft) => Promise<boolean>) {
    if (this.submit.disabled) return
    this.closeSuggestions()
    const draft = this.draft
    this.retirePicker()
    draft.sending = true
    draft.problem = ""
    this.update()
    try {
      if (await run(draft)) {
        releasePendingFiles(draft.files)
        Object.assign(draft, new Draft())
      }
    } catch (e) {
      draft.problem = errorText(e)
    } finally {
      draft.sending = false
      draft.delivering = false
      if (this.draft === draft) {
        this.fill(draft, !this.directory.parentElement!.hidden)
        this.message.focus()
      }
    }
  }

  leaveEditor() {
    this.editor.close()
    this.closeSuggestions()
  }

  closeSuggestions() {
    this.lastEscape = undefined
    this.references?.close()
    this.slash?.close()
  }

  quote(passage: string) {
    if (this.draft.delivering) return false
    const quote = normalizeQuote(maskSecrets(passage))
    if (quote || !passage) {
      this.closeSuggestions()
      this.draft.originalPrompt = ""
      this.draft.quote = quote
      this.changed()
      this.renderQuote()
      this.focus()
    }
    return true
  }

  // Changes are still allowed while the Host is applying first-message
  // settings. Lock only once a command or prompt is actually dispatched.
  lockQuote(draft: Draft) {
    draft.delivering = true
    if (this.draft === draft) this.renderQuote()
  }

  private renderQuote() {
    const { quote, delivering } = this.draft
    this.quoteSlot.replaceChildren()
    if (quote) this.quoteSlot.append(quoteChip(quote, delivering, () => this.quote("")))
  }

  setRecent(label?: string) {
    this.recent = label
    this.directory.placeholder = label
      ? tr("最近工作区 · {0}", label)
      : label === ""
        ? tr("主机默认工作区")
        : tr("默认工作目录")
  }

  setWorkspace(label: string) {
    this.workspace = label
    this.directory.disabled = !!label
    this.directory.title = label
    this.directory.value = label || this.draft.cwd
  }

  fill(draft: Draft, isNew: boolean) {
    this.editor.close()
    this.closeSpeech?.()
    this.closeSpeech = undefined
    this.composing = false
    this.lastEscape = undefined
    if (draft !== this.draft) this.retirePicker()
    this.draft = draft
    this.message.value = draft.text
    this.directory.value = this.workspace || draft.cwd
    this.directory.parentElement!.hidden = !isNew
    this.update()
    this.renderQuote()
    this.renderAttachments()
    this.resize()
  }

  openVoiceInput() {
    this.microphone.click()
  }

  submitDraft() {
    this.submit.form!.requestSubmit()
  }

  bindSession(id: string, scope: string, subagent = false) {
    this.lastEscape = undefined
    const filesAllowed = !subagent
    if (this.pickerSession !== id || this.pickerScope !== scope || this.allowFiles !== filesAllowed) {
      this.releaseStop()
      this.retirePicker()
      this.pickerSession = id
      this.pickerScope = scope
      this.acceptFiles(filesAllowed)
    }
    this.references?.bind(id, scope)
    this.slash?.bind(id, scope, subagent)
  }

  private acceptFiles(allow: boolean) {
    this.allowFiles = allow
    this.picker.accept = this.allowFiles ? "" : formats.join(",")
    this.attach.replaceChildren(icon(this.allowFiles ? Paperclip : ImagePlus))
    setIconTitle(this.attach, this.allowFiles ? tr("添加图片或文件") : tr("添加图片"))
  }

  syncing(value: boolean) {
    if (value) {
      this.retirePicker()
      this.releaseStop()
      this.editor.close()
    }
    this.synchronizing = value
    this.update()
  }

  setQuestions(questions?: PendingQuestions) {
    this.questions = questions
    this.update()
  }

  get answer() {
    return this.delivery?.mode === "answer" ? this.questions?.answer : undefined
  }

  insertQuickAction(text: string) {
    const draft = this.draft
    if (this.synchronizing || this.composing || this.editor.active || draft.sending || draft.loading)
      return false
    // A snippet must not supply arguments for a pending slash command.
    if (this.slash && !draft.skills.length && this.message.value.trimStart().startsWith("/")) return false
    insertComposerToken(this.message, text)
    this.closeSuggestions()
    this.focus()
    return true
  }

  insertSkill(name: string) {
    const draft = this.draft
    if (draft.sending || draft.loading) return false
    // Explicitly picked skills travel as text, even if a command has the same name.
    if (!draft.skills.includes(name)) draft.skills.push(name)
    insertSkillToken(this.message, name)
    this.closeSuggestions()
    this.update()
    this.focus()
    return true
  }

  restoreText(text: string) {
    if (this.draft.sending || this.draft.loading) return false
    this.message.value += (this.message.value ? "\n" : "") + text
    this.message.dispatchEvent(new Event("input"))
    this.focus()
    return true
  }

  relabel() {
    this.editor.relabel()
    this.message.placeholder = tr("给 DSH 发送消息…")
    this.message.setAttribute("aria-label", tr("消息"))
    this.setRecent(this.recent)
    this.directory.setAttribute("aria-label", tr("主机工作目录"))
    this.root.querySelector(".enter-hint")!.textContent = enterHint()
    setIconTitle(this.cancel, tr("停止生成"))
    setIconTitle(this.microphone, tr("语音输入"))
    setIconTitle(this.attach, this.allowFiles ? tr("添加图片或文件") : tr("添加图片"))
    if (this.delivery) this.delivery.relabel()
    else this.running(!this.cancel.hidden)
    this.update()
    this.renderQuote()
    this.renderAttachments()
  }

  // A new turn can start before the previous stop RPC returns.
  private releaseStop() {
    this.lastEscape = undefined
    this.stopping = undefined
    this.cancel.disabled = false
  }

  running(value: boolean, turnChanged = false) {
    if (!value || turnChanged) this.releaseStop()
    this.cancel.hidden = !value
    if (this.delivery) return this.update()
    this.submit.title = value ? tr("排队发送") : tr("发送")
    this.submit.setAttribute("aria-label", this.submit.title)
  }

  focus() {
    this.message.focus()
    this.resize()
  }

  private resize() {
    if (this.editor.active) return
    this.message.style.height = "auto"
    if (this.message.scrollHeight) this.message.style.height = this.message.scrollHeight + "px"
  }

  private changed() {
    this.draft.requestID = ""
    this.draft.problem = ""
    this.update()
  }

  private update() {
    const draft = this.draft
    this.problem.textContent = draft.problem
    this.uploading.hidden = !draft.sending || !draft.files.length
    this.uploading.textContent = this.uploading.hidden ? "" : tr("正在发送附件…")
    this.message.readOnly = this.directory.readOnly = draft.sending
    this.attach.disabled = draft.loading || draft.sending
    this.microphone.disabled = draft.sending
    this.editor.expand.disabled = this.synchronizing || draft.sending
    if (this.delivery) {
      const plain =
        !draft.images.length &&
        !draft.files.length &&
        !draft.quote &&
        !draft.skills.length &&
        !draft.originalPrompt &&
        !draft.setup &&
        !draft.requestID
      this.delivery.show(!this.cancel.hidden, !!this.questions, plain && !!this.questions?.answer)
      this.delivery.select.disabled = draft.sending
      this.message.placeholder = this.answer ? tr("输入回答…") : tr("给 DSH 发送消息…")
    }
    this.cancel.inert = this.synchronizing || (draft.sending && this.delivery?.mode === "interrupt")
    this.submit.disabled =
      this.synchronizing ||
      !!this.answer?.disabled ||
      this.attach.disabled ||
      (!draft.originalPrompt && !draft.text.trim() && !draft.images.length && !draft.files.length)
  }

  private makePicker() {
    const picker = el("input")
    picker.type = "file"
    picker.multiple = picker.hidden = true
    picker.accept = this.allowFiles ? "" : formats.join(",")
    picker.onchange = () => {
      if (picker === this.picker && picker.files?.length) void this.add(picker.files, picker.accept === "image/*")
      picker.value = ""
    }
    return picker
  }

  // The native picker may return after a round trip to another conversation.
  // The input element owns both that request and any reads already in flight.
  retirePicker() {
    if (api.hasSystemVoice) {
      this.closeSpeech?.()
      this.closeSpeech = undefined
    }
    this.choice?.close()
    this.choice = undefined
    const previous = this.picker
    this.picker = this.makePicker()
    previous.replaceWith(this.picker)
    if (this.draft.loading) {
      this.draft.loading = false
      this.update()
    }
  }

  private async add(input: FileList | CameraBridge, gallery = false) {
    if (this.attach.hidden || this.attach.disabled) return
    this.closeSuggestions()
    const draft = this.draft
    const owner = this.picker
    const current = () => owner === this.picker
    draft.loading = true
    this.update()
    try {
      const images = draft.images.slice()
      const documents = draft.files.slice()
      const camera = "postMessage" in input
      let files: FileList | File[]
      if (camera) {
        const photo = await takePhoto(input, images.length + 1).catch(() => {
          if (current()) draft.problem = tr("无法拍照，请检查系统相机或使用相册。")
        })
        if (!photo || !current()) return
        files = [photo]
      } else files = input
      const problem = await addFiles(files, images, documents, !camera && this.allowFiles, this.allowImages, {
        gallery,
        current,
      })
      if (!current()) return
      draft.problem = problem
      if (images.length !== draft.images.length || documents.length !== draft.files.length) {
        draft.images = images
        draft.files = documents
        draft.requestID = ""
      }
    } finally {
      if (current()) {
        draft.loading = false
        this.renderAttachments()
        this.update()
      }
    }
  }

  private renderAttachments() {
    if (this.fileActions) this.fileActions.hidden = !this.draft.files.length
    this.previews.replaceChildren()
    const remove = (name: string, drop: () => void) => {
      const button = iconButton(tr("移除 {0}", maskSecrets(name)), X)
      button.onclick = () => {
        if (this.draft.sending || this.draft.loading) return
        drop()
        this.changed()
        this.renderAttachments()
      }
      return button
    }
    this.draft.images.forEach((image, index) => {
      const tile = el("div")
      const preview = el("img")
      preview.alt = maskSecrets(image.name)
      preview.src = "data:" + image.mediaType + ";base64," + image.data
      tile.append(
        preview,
        remove(image.name, () => this.draft.images.splice(index, 1)),
      )
      this.previews.append(tile)
    })
    this.draft.files.forEach(({ file }, index) => {
      const tile = el("div", "file-preview")
      tile.append(
        icon(FileText, 18),
        el("span", "", maskSecrets(file.name)),
        el("small", "muted", file.size.toLocaleString(locale()) + " B"),
        remove(file.name, () => releasePendingFiles(this.draft.files.splice(index, 1))),
      )
      this.previews.append(tile)
    })
  }
}
