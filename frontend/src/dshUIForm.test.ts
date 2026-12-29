// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { setReplyCard } from "./dshUIReply"
import { parseReply, replyText } from "./dshUIReplyText"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

// Original accepted input and wire format in dsh_ui_live_test.dart.
const trip = {
  v: 2,
  type: "form",
  title: "旅行偏好",
  submitLabel: "生成行程",
  children: [
    {
      type: "segmented",
      label: "节奏",
      bind: "pace",
      value: "easy",
      options: [
        { label: "悠闲", value: "easy" },
        { label: "紧凑", value: "tight" },
      ],
    },
    { type: "stepper", label: "天数", bind: "days", value: 3, min: 1, max: 9, unit: "天" },
    { type: "toggle", label: "带小孩", bind: "kids" },
  ],
}
const fence = (node: unknown) => "~~~dsh-ui\n" + JSON.stringify(node) + "\n~~~"
const q = <T extends HTMLElement = HTMLButtonElement>(root: Element, selector: string) =>
  root.querySelector<T>(selector)!
const prepare = (root: Element) => q(root, ".dsh-ui-form-actions > button")
const sendButton = (root: Element) => q(root, ".dsh-ui-form-preview .primary")
const status = (root: Element) => q(root, ".dsh-ui-form-status").textContent
const message = (root: Element) => q(root, ".dsh-ui-form-preview > div").textContent
const plus = (root: Element) => q(root, '[data-kind="stepper"] button:last-child')
function input(node: HTMLInputElement | HTMLTextAreaElement, value: string) {
  node.value = value
  node.dispatchEvent(new Event("input"))
}

function draw(raw: unknown) {
  const send = vi.fn()
  const body = assistantMarkdown(fence(raw))
  document.body.append(body)
  const card = q(body, ".dsh-ui-card")
  setReplyCard(card, { mode: "live", send })
  return { body, card, send }
}

function historyFor(
  raw: unknown,
  send: (id: string, scope: string, text: string, key: string) => Promise<boolean>,
) {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
    undefined,
    undefined,
    send,
  )
  document.body.append(history.root)
  history.clear("session")
  history.snapshot({
    type: "snapshot",
    sessionId: "session",
    scope: "host",
    messages: [{ role: "assistant", seq: 1, text: fence(raw) }],
  })
  history.setIdle(true)
  return history
}

afterEach(async () => {
  document.body.replaceChildren()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  await applyLanguage("zh")
})

it("previews exactly the Dart message and holds the form still until the history receipt", async () => {
  let accept!: (ok: boolean) => void
  const send = vi.fn(() => new Promise<boolean>(done => (accept = done)))
  const history = historyFor(trip, send)
  const { root } = history
  q(root, "[data-kind=segmented] button:last-child").click()
  plus(root).click()
  expect(prepare(root).textContent).toBe("生成行程")
  prepare(root).click()
  const sent = "[dsh-ui reply] 旅行偏好\n提交：节奏=紧凑；天数=4 天；带小孩=否"
  expect(message(root)).toBe(sent)
  expect(send).not.toHaveBeenCalled()
  sendButton(root).click()
  sendButton(root).click()
  expect(send).toHaveBeenCalledExactlyOnceWith("session", "host", sent, expect.any(String))
  expect(status(root)).toBe("发送中")
  plus(root).click()
  expect(q(root, "output").textContent).toBe("4 天")
  accept(true)
  await vi.waitFor(() => expect(status(root)).toBe("已提交"))
  expect(prepare(root).hidden).toBe(true)
  expect(plus(root).matches(":disabled")).toBe(true)
  expect(history.messages[0].text).toBe(fence(trip))
})

it("sends only the selected form's displayed editable labels, never opaque values, bindings or plugin arguments", () => {
  const { card, send } = draw({
    type: "stack",
    title: "Outer\nTitle",
    data: { internal: "undisclosed" },
    children: [
      { type: "textField", label: "external", value: "outside" },
      {
        type: "form",
        title: "Inner",
        label: "Travel",
        submit: { id: "private-action", args: { extra: "hidden" } },
        children: [
          {
            type: "row",
            children: [
              {
                type: "select",
                label: "Plan",
                options: [{ label: "Basic", value: "private-id" }],
                value: "private-id",
              },
              {
                type: "chips",
                label: "Add-ons",
                multi: true,
                value: ["2", "1"],
                options: [
                  { label: "A", value: 1 },
                  { label: "B", value: 2 },
                ],
              },
            ],
          },
          { type: "rating", label: "Score", value: 4, max: 8 },
          {
            type: "slider",
            label: "Budget",
            range: true,
            min: 0,
            max: 500,
            step: 0.5,
            value: [2, 7.5],
            prefix: "¥",
            unit: "元",
          },
          { type: "textField", label: "Note", multiline: true, value: "Line\n two" },
          { type: "textField", label: "hidden", readOnly: true, value: "omit" },
          { type: "number", label: "Empty", bind: "meta.total" },
          { type: "metric", label: "private", value: { $: "data.internal" } },
        ],
      },
      trip,
    ],
  })
  prepare(card).click()
  const expected =
    "[dsh-ui reply] Outer Title\n提交：Plan=Basic；Add-ons=B、A；Score=4/8；Budget=¥2 – 7.5 元；Note=Line two；Empty=—"
  expect(message(card)).toBe(expected)
  sendButton(card).click()
  expect(send).toHaveBeenCalledExactlyOnceWith(expected)
})

it("invalidates the prior preview on edit, redraw, cancellation, host state changes and removal", () => {
  const { card, send } = draw(trip)
  prepare(card).click()
  plus(card).click()
  expect(message(card)).toBe("")
  sendButton(card).click()
  prepare(card).click()
  q(card, ".dsh-ui-form-preview button").click()
  sendButton(card).click()
  prepare(card).click()
  setReplyCard(card, { mode: "busy" })
  sendButton(card).click()
  expect(prepare(card).hidden).toBe(true)
  expect(plus(card).matches(":disabled")).toBe(false)
  setReplyCard(card, { mode: "live", send })
  expect(message(card)).toBe("")
  prepare(card).click()
  card.remove()
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
})

it("follows the displayed title and number across edits, rolling an invalid redraw back without a stale preview", () => {
  const { card, send } = draw({
    type: "stack",
    title: { $: "data.name" },
    children: [
      { type: "textField", label: "Title", bind: "name", value: "Original" },
      {
        type: "form",
        children: [
          { type: "number", label: "Cost", value: 12000, prefix: "¥", unit: "元" },
          { type: "textField", multiline: true, label: "Note", value: "First\r\nsecond" },
        ],
      },
    ],
  })
  const name = q<HTMLInputElement>(card, "input")
  prepare(card).click()
  expect(message(card)).toBe("[dsh-ui reply] Original\n提交：Cost=¥12,000 元；Note=First second")
  input(name, "x".repeat(81))
  expect(name.value).toBe("Original")
  expect(message(card)).toBe("")
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
  input(name, "Changed")
  input(q<HTMLInputElement>(card, "input[type=number]"), "10.50")
  prepare(card).click()
  expect(message(card)).toBe("[dsh-ui reply] Changed\n提交：Cost=10.50；Note=First second")
})

it("drops the preview on host suspension and never reuses the form draft in a different session", () => {
  const send = vi.fn()
  const history = historyFor(trip, send)
  const { root } = history
  plus(root).click()
  prepare(root).click()
  expect(message(root)).toContain("4 天")
  const confirm = sendButton(root)
  history.suspend()
  expect(message(root)).toBe("")
  confirm.click()
  history.clear("new")
  history.snapshot({
    type: "snapshot",
    sessionId: "new",
    scope: "other",
    messages: [{ role: "assistant", seq: 1, text: fence(trip) }],
  })
  history.setIdle(true)
  expect(q(root, "output").textContent).toBe("3 天")
  confirm.click()
  expect(send).not.toHaveBeenCalled()
})

it("restores unconfirmed controls, reusing the host key only for the identical retry", async () => {
  const send = vi.fn(async (..._args: string[]) => {
    throw new Error("unconfirmed")
  })
  const { root } = historyFor(trip, send)
  for (let i = 0; i < 3; i++) {
    if (i === 2) plus(root).click()
    prepare(root).click()
    sendButton(root).click()
    await vi.waitFor(() => expect(status(root)).toBe(tr("未能确认回复，请先核对当前对话。")))
    expect(plus(root).matches(":disabled")).toBe(false)
  }
  expect(send.mock.calls).toHaveLength(3)
  expect(send.mock.calls[0][3]).toBe(send.mock.calls[1][3])
  expect(send.mock.calls[2][3]).not.toBe(send.mock.calls[0][3])
})

it("locks only form fields on historical answers, mismatched titles and expired messages", () => {
  const other = { ...trip, children: [{ type: "toggle", label: "Extra", bind: "extra" }] }
  const { card } = draw({
    type: "stack",
    title: "T",
    children: [trip, other, { type: "stepper", label: "Local" }],
  })
  const reply = parseReply("[dsh-ui reply] T\n提交：天数=7 天")!
  setReplyCard(card, { mode: "answered", reply })
  const forms = card.querySelectorAll(".dsh-ui-form")
  expect(status(forms[0])).toBe("已提交")
  expect(status(forms[1])).toBe("已过期")
  expect(plus(card).matches(":disabled")).toBe(true)
  expect(q(card, "output").textContent).toBe("3 天")
  expect(card.querySelector("fieldset:last-of-type:not(:disabled)")).not.toBeNull()
  setReplyCard(card, { mode: "answered", reply: { ...reply, title: "Different" } })
  expect(status(forms[0])).toBe("已过期")
  setReplyCard(card, { mode: "expired" })
  expect(status(forms[0])).toBe("已过期")
})

it("validates required fields, patterns, date, time, numeric bounds and declared option membership", () => {
  const { card, send } = draw({
    type: "form",
    children: [
      { type: "textField", label: "Required", required: true },
      { type: "textField", label: "Email", value: "x", pattern: "email" },
      { type: "date", label: "Day", value: "2024-03-01", maxDate: "2024-02-29" },
      { type: "time", label: "Time", value: "99:99" },
      { type: "number", label: "Amount", min: 0, max: 9, value: 12 },
      { type: "segmented", label: "Bad", value: "private-unlisted", options: ["A", "B"] },
      { type: "textField", label: "Short", value: "x", minLength: 2 },
    ],
  })
  prepare(card).click()
  expect(card.querySelectorAll("[aria-invalid=true]")).toHaveLength(7)
  expect(document.activeElement).toBe(q(card, "input"))
  expect(message(card)).toBe("")
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
  const boxes = card.querySelectorAll<HTMLInputElement>("input")
  for (const [i, value] of ["done", "a@b.example", "2024-02-29", "07:30", "9", "ok"].entries())
    input(boxes[i], value)
  q(card, "[data-kind=segmented] button").click()
  prepare(card).click()
  expect(card.querySelector("[aria-invalid=true]")).toBeNull()
  expect(message(card)).toContain("Day=2024-02-29；Time=07:30；Amount=9；Bad=A；Short=ok")
})

it("blocks unknown password fields, private notes, suspected credentials and excess UTF-8 input", () => {
  for (const value of ["token=synthetic", "<dsh-note>local</dsh-note>", "中".repeat(1400)]) {
    const { card, send } = draw({
      type: "form",
      children: [{ type: "textField", label: "Note", multiline: true, maxLength: 1800 }],
    })
    input(q<HTMLTextAreaElement>(card, "textarea"), value)
    prepare(card).click()
    sendButton(card).click()
    expect(send).not.toHaveBeenCalled()
    expect(message(card)).toBe("")
    expect(card.querySelector(".dsh-ui-form-error") || status(card)).toBeTruthy()
  }
  const raw = { type: "form", children: [{ type: "textField", label: "Secret", inputType: "password" }] }
  expect(assistantMarkdown(fence(raw)).querySelector(".dsh-ui-card")).toBeNull()
})

it("does not enable sending on replay and recognizes the historical form reply", () => {
  const root = document.createElement("div")
  document.body.append(root)
  const raw = fence(trip)
  const stop = mountReplay(root, {
    v: 2,
    schema: 1,
    title: "Replay",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [
      { type: "reply", t: 0, text: raw },
      { type: "user", t: 1, text: "[dsh-ui reply] 旅行偏好\n提交：天数=3 天" },
    ],
  })
  expect(status(root)).toBe("已提交")
  expect(plus(root).matches(":disabled")).toBe(true)
  input(q<HTMLInputElement>(root, ".replay-controls input"), "1")
  expect(prepare(root).hidden).toBe(true)
  expect(status(root)).toBe("只读")
  stop()
})

const journey = {
  type: "form",
  v: 2,
  title: "Trip",
  children: [
    {
      type: "tabs",
      items: [
        {
          label: "Time",
          children: [{ type: "grid", columns: 1, children: [{ type: "stepper", label: "Days", value: 3 }] }],
        },
        {
          label: "Place",
          children: [
            {
              type: "accordion",
              items: [
                { label: "City", children: [{ type: "textField", label: "Where", required: true }] },
                {
                  label: "Context",
                  children: [{ type: "textField", label: "Extra", value: "omit", readOnly: true }],
                },
              ],
            },
          ],
        },
      ],
    },
  ],
}

it("reveals the first invalid hidden field and presents every section before sending", () => {
  const { card, send } = draw(journey)
  const field = q<HTMLInputElement>(card, 'input[aria-label="Where"]')
  const [time, place] = card.querySelectorAll<HTMLButtonElement>("[role=tab]")
  expect(field.closest("[hidden]")).not.toBeNull()
  prepare(card).click()
  expect(send).not.toHaveBeenCalled()
  expect(document.activeElement).toBe(field)
  expect(field.closest("[hidden]")).toBeNull()
  expect(place.getAttribute("aria-selected")).toBe("true")
  expect(field.closest("[aria-invalid]")).not.toBeNull()
  input(field, "Kyoto")
  time.click()
  plus(card).click()
  prepare(card).click()
  expect(q(card, "[role=tablist]").hidden).toBe(true)
  expect(card.querySelector("[role=tabpanel]")).toBeNull()
  const panels = [...card.querySelectorAll<HTMLElement>("[role=region]")]
  expect(
    panels.map(panel => document.getElementById(panel.getAttribute("aria-labelledby")!)?.textContent),
  ).toEqual(["Time", "Place", "City", "Context"])
  expect(panels.every(panel => !panel.closest("[hidden]"))).toBe(true)
  expect(document.activeElement).toBe(q(card, ".dsh-ui-form-preview > div"))
  expect(message(card)).toBe("[dsh-ui reply] Trip\n提交：Days=4；Where=Kyoto")
  expect(send).not.toHaveBeenCalled()
  q(card, ".dsh-ui-form-preview button").click()
  expect(time.getAttribute("aria-selected")).toBe("true")
  expect(field.closest("[hidden]")).not.toBeNull()
  expect(field.value).toBe("Kyoto")
  expect(document.activeElement).toBe(prepare(card))
  prepare(card).click()
  field.focus()
  input(field, "Osaka")
  expect(place.getAttribute("aria-selected")).toBe("true")
  expect(document.activeElement).toBe(field)
  expect(field.closest("[hidden]")).toBeNull()
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
  prepare(card).click()
  sendButton(card).click()
  expect(send).toHaveBeenCalledExactlyOnceWith("[dsh-ui reply] Trip\n提交：Days=4；Where=Osaka")
})

it("never opens an ancestor or bypasses a non-layout hidden field for a nested form", () => {
  const { card, send } = draw({
    v: 2,
    type: "tabs",
    items: [
      { label: "Welcome", children: [{ type: "text", text: "intro" }] },
      {
        label: "Comment",
        children: [
          {
            type: "form",
            children: [{ type: "collapsible", children: [{ type: "textField", label: "Comment", value: "yes" }] }],
          },
        ],
      },
    ],
  })
  const [start, edit] = card.querySelectorAll<HTMLButtonElement>("[role=tab]")
  prepare(card).click()
  expect(message(card)).toBe("")
  edit.click()
  prepare(card).click()
  expect(message(card)).toContain("Comment=yes")
  start.click()
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
  expect(start.getAttribute("aria-selected")).toBe("true")
  edit.click()
  const field = q<HTMLFieldSetElement>(card, "fieldset")
  field.hidden = true
  prepare(card).click()
  expect(message(card)).toBe("")
  field.hidden = false
  prepare(card).click()
  field.hidden = true
  sendButton(card).click()
  expect(send).not.toHaveBeenCalled()
})

it("uses the shared localized protocol and trusted send action in all six languages", async () => {
  for (const code of Object.keys(languages) as (keyof typeof languages)[]) {
    await applyLanguage(code)
    const { card, send } = draw(trip)
    prepare(card).click()
    const body = replyText({
      kind: "form",
      title: trip.title,
      value: "节奏=悠闲；天数=3 天；带小孩=" + tr("否"),
      other: "",
    })
    expect(message(card)).toBe(body)
    expect(parseReply(body)?.kind).toBe("form")
    expect(sendButton(card).textContent).toBe(tr("发送到当前对话"))
    sendButton(card).click()
    expect(send).toHaveBeenCalledExactlyOnceWith(body)
  }
})
