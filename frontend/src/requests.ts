import { locale, tr } from "./i18n"
import { MessageCircleQuestion, ShieldQuestion } from "lucide"
import { api, type Answer, type ChatEvent } from "./api"
import { literal, question, type QuestionDraft } from "./question"
import { button, el, errorText, icon } from "./ui"

export type PendingQuestions = {
  answer?: { readonly disabled: boolean; submit(text: string): Promise<void> }
}

// Keep the composer's answer bound to the same form, lock and opaque
// occurrence handle as the card, including after a language change.
const controls = new WeakMap<HTMLElement, { render(next?: ChatEvent): void; questions?: PendingQuestions }>()
export function relabelRequest(form: HTMLElement) {
  controls.get(form)?.render()
}
export function updateApproval(form: HTMLElement, event: ChatEvent) {
  controls.get(form)?.render(event)
}
export function pendingQuestions(cards: ReadonlyMap<string, HTMLElement>): PendingQuestions | undefined {
  for (const form of cards.values()) {
    const questions = controls.get(form)?.questions
    if (questions) return cards.size === 1 ? questions : {}
  }
}

function approvalBody(body: HTMLElement, event: ChatEvent) {
  body.replaceChildren()
  const { command, path, description } = event.approval ?? {}
  function field(label: string, value: string) {
    const pre = el("pre", "", literal(value))
    pre.style.whiteSpace = "pre-wrap"
    pre.style.overflowWrap = "anywhere"
    body.append(el("strong", "", label), pre)
  }
  if (description) field(tr("工具说明"), description)
  if (command) field(tr("执行命令"), command)
  if (path) field(tr("文件路径"), path)
  if (!command && !path) body.append(el("p", "muted", tr("主机暂未提供可核对的命令或路径。")))
  const reason = event.displayReason?.[locale()] || event.displayReason?.en || event.reason
  if (reason) body.append(el("pre", "", literal(reason)))
}

export function requestCard(
  event: ChatEvent,
  changed?: () => void,
  draft?: QuestionDraft,
  respond: (id: string, decision: string, answers: Answer[]) => Promise<unknown> = api.respond,
) {
  const form = el("form", "request-card")
  const heading = el("h3")
  const approval = event.type === "approval"
  const details = el("div", "approval-details")
  form.append(heading, details)
  const actions = el("div", "actions")
  const decline = button("")
  const accept = button("", undefined, "primary")
  const answers = (event.questions ?? []).map((item, i) => question(form, item, i, event.purpose, draft, refresh))
  function refresh() {
    accept.disabled =
      decline.disabled ||
      answers.some(answer => {
        const value = answer.read()
        return !value.selected.length && !value.custom
      })
  }
  refresh()
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  actions.append(decline, accept)
  form.append(problem, actions)
  let status: () => string = () => ""
  const render = (next?: ChatEvent) => {
    if (next) {
      if (
        !approval ||
        next.type !== "approval" ||
        next.eventId !== event.eventId ||
        next.sessionId !== event.sessionId
      )
        return
      event = next
    }
    heading.replaceChildren(
      icon(approval ? ShieldQuestion : MessageCircleQuestion),
      approval ? tr("允许执行 {0}？", literal(event.toolName || "")) : tr("需要你的回答"),
    )
    if (approval) approvalBody(details, event)
    for (const answer of answers) answer.relabel()
    decline.textContent = approval ? tr("拒绝") : tr("拒绝回答")
    accept.textContent = approval ? tr("仅允许这一次") : tr("提交回答")
    problem.textContent = status()
  }
  render()

  async function reply(decision: string, values: Answer[] = []) {
    decline.disabled = accept.disabled = true
    for (const answer of answers) answer.section.disabled = true
    status = () => tr("正在等待主机确认…")
    problem.textContent = status()
    changed?.()
    try {
      await respond(event.eventId!, decision, values)
    } catch (e) {
      const issue = errorText(e)
      const stale = issue === "dsh/request-not-pending"
      status = stale ? () => tr("请求已失效，请查看当前主机上的待处理请求。") : () => issue
      problem.textContent = status()
      decline.disabled = stale
      for (const answer of answers) answer.section.disabled = stale
      refresh()
      changed?.()
      return status()
    }
  }

  const questions: PendingQuestions | undefined = approval ? undefined : {}
  if (questions && event.questions?.length === 1 && !answers[0].explicit) {
    const id = event.questions[0].id
    questions.answer = {
      get disabled() {
        return decline.disabled
      },
      async submit(text) {
        const failure = await reply("answer", [{ id, selected: [], custom: text }])
        if (failure !== undefined) throw new Error(failure)
      },
    }
  }
  controls.set(form, { render, questions })

  // Permission always requires an explicit click. Never submit it on Enter.
  form.onsubmit = e => e.preventDefault()
  decline.onclick = () => reply(approval ? "rejected" : "decline")
  accept.onclick = () => {
    const values = answers.map(answer => answer.read())
    if (values.some(answer => !answer.selected.length && !answer.custom)) {
      status = () => tr("请回答全部问题")
      problem.textContent = status()
      return
    }
    void reply(approval ? "allowed-once" : "answer", values)
  }
  return form
}
