;(async () => {
  const wait = async (query, text = "") => {
    const match = () => [...document.querySelectorAll(query)].find((n) => n.textContent.includes(text))
    while (!match()) await new Promise((resolve) => setTimeout(resolve, 50))
    return match()
  }
  const step = () => fetch("/test-step", { method: "POST" })
  const tool = async (name) => {
    ;(await wait("nav button", "所有工具")).click()
    ;(await wait("dialog[open] .tool-grid button", name)).click()
  }
  const language = async (code, title) => {
    ;(await wait("[data-language]")).click()
    ;(await wait('[data-locale="' + code + '"]')).click()
    await wait("nav button", title)
  }
  await language("zh", "所有工具")
  await step()
  const registration = async () => (await fetch("/test-desktop-login", { method: "POST" })).text()
  await tool("桌面设置")
  const client = await wait(".desktop-client-version", "DSH Go (Wails)")
  if (!client.textContent.includes("Linux")) return
  const checksum = await wait(".desktop-package-sha256")
  checksum.value = "not a checksum"
  ;(await wait(".desktop-package-check:enabled")).click()
  await wait('.tool-card [role=status].problem', "sha256sum")
  if (document.activeElement !== checksum) return
  ;(await wait(".desktop-enter-sends:checked")).click()
  const startup = await wait(".desktop-autostart:enabled:not(:checked)")
  await step()
  startup.click()
  await wait(".desktop-autostart:enabled:checked")
  if ((await registration()) !== "on") return
  await step()
  await tool("桌面设置")
  await wait(".desktop-enter-sends:not(:checked)")
  ;(await wait(".desktop-autostart:enabled:checked")).click()
  await wait(".desktop-autostart:enabled:not(:checked)")
  if ((await registration()) !== "off") return
  await step()
  ;(await wait(".desktop-close-to-tray:enabled:checked")).click()
  await wait(".desktop-close-to-tray:enabled:not(:checked)")
  await tool("桌面设置")
  ;(await wait(".desktop-close-to-tray:enabled:not(:checked)")).click()
  await wait(".desktop-close-to-tray:enabled:checked")
  if ((await registration()) !== "off") return
  await step()
  await tool("Agent")
  ;(await wait(".tool-page button:enabled", "查看历史")).click()
  ;(await wait(".agent-history[open] .agent-saved button", "Saved local session")).click()
  const agentPreview = await wait(".agent-history[open]", "Preview local history")
  if (!agentPreview.textContent.includes("只读") || agentPreview.textContent.includes("excluded detail") ||
      document.querySelector(".agent-chat")) return
  await step()
  ;(await wait(".agent-history[open] button:enabled", "启动并恢复")).click()
  const agentPicker = await wait(".agent-chat .composer input[type=file]")
  const agentData = new DataTransfer()
  const chunk = new Uint8Array(2 * 1024 * 1024)
  chunk[0] = 255
  chunk[chunk.length - 1] = 42
  agentData.items.add(new File([chunk, "tail"], "webview.bin"))
  const agentCanvas = document.createElement("canvas")
  agentCanvas.width = 3200
  agentCanvas.height = 1800
  const agentContext = agentCanvas.getContext("2d")
  agentContext.fillStyle = "#4783ad"
  agentContext.fillRect(0, 0, agentCanvas.width, agentCanvas.height)
  const agentImage = await new Promise(resolve => agentCanvas.toBlob(resolve, "image/png"))
  agentCanvas.width = agentCanvas.height = 0
  agentData.items.add(new File([agentImage], "scaled.png", { type: "image/png" }))
  agentData.items.add(new File([agentImage], "extra.png", { type: "image/png" }))
  agentPicker.files = agentData.files
  agentPicker.dispatchEvent(new Event("change"))
  await wait(".agent-chat .previews .file-preview", "webview.bin")
  await wait(".agent-chat .agent-file-actions:not([hidden])", "本机会话目录")
  if (agentPreview.isConnected || document.querySelector(".agent-log .agent-message.user")) return
  await step()
  const agentText = await wait(".agent-chat .composer textarea")
  agentText.value = "Review sample"
  agentText.dispatchEvent(new Event("input"))
  await wait(".agent-chat .enter-hint", "Ctrl + Enter")
  const sendKey = (options) => agentText.dispatchEvent(
    new KeyboardEvent("keydown", {key: "Enter", bubbles: true, cancelable: true, ...options}),
  )
  if (!sendKey({}) || !sendKey({ isComposing: true })) return
  agentText.dispatchEvent(new KeyboardEvent("keydown", { key: ",", ctrlKey: true, bubbles: true, cancelable: true }))
  const enter = await wait("dialog[open] .desktop-enter-sends:not(:checked)")
  enter.click()
  enter.closest("dialog").close()
  await wait(".agent-chat .enter-hint", "Shift + Enter")
  if (agentText.value !== "Review sample" || sendKey({ repeat: true })) return
  agentText.focus()
  agentText.setSelectionRange(0, 6)
  ;(await wait(".agent-chat .expand-draft:enabled")).click()
  const editor = await wait(".agent-chat .draft-editor[open]")
  if (editor.querySelector("textarea") !== agentText || document.activeElement !== agentText ||
      agentText.selectionEnd !== 6 || !sendKey({ ctrlKey: true })) return
  agentText.setRangeText("Edited", 0, 6, "select")
  agentText.dispatchEvent(new Event("input"))
  editor.querySelector("button").click()
  if (editor.isConnected || agentText.value !== "Edited sample" || document.activeElement !== agentText ||
      agentText.selectionEnd !== 6) return
  agentText.setRangeText("Review", 0, 6)
  agentText.dispatchEvent(new Event("input"))
  ;(await wait(".agent-chat .composer button[type=submit]:enabled")).click()
  await wait(".agent-chat .composer .problem", "最多发送 1 张图片")
  if (agentText.value !== "Review sample") return
  ;(await wait('.agent-chat .composer button[aria-label="移除 extra.png"]')).click()
  await step()
  ;(await wait(".agent-chat .composer button[type=submit]:enabled")).click()
  await wait(".agent-chat .agent-log .agent-message.user .file-preview span", "webview.bin")
  await wait(".agent-chat .agent-file-actions[hidden]")
  const agentMessage = await wait(".agent-chat .agent-log .agent-message.user", "Review sample")
  if (agentText.value || agentMessage.textContent.includes(".dsh-go") || agentMessage.querySelector("a")) return
  await step()
  ;(await wait(".agent-task-list:enabled")).click()
  const agentJob = await wait("dialog[open] .agent-task-row", "Build sample")
  if (agentJob.closest("dialog").textContent.includes("Hidden job")) return
  agentJob.click()
  await wait(".agent-task-output", "Compilation progress")
  ;(await wait(".agent-task-stop:enabled")).click()
  ;(await wait("dialog[open] button.danger", "确定")).click()
  await wait(".agent-task-details", "Stopped by owner")
  await wait(".agent-task-stop[hidden]")
  await step()
  ;(await wait(".agent-task-details button", "返回列表")).click()
  ;(await wait(".agent-lane-row", "Inspect code")).click()
  await wait(".agent-task-details", "Latest child reply")
  ;(await wait(".agent-task-older:enabled")).click()
  const laneHistory = await wait(".agent-task-details", "Earlier child instruction")
  if (!laneHistory.textContent.includes("Latest child reply") || laneHistory.querySelector(".agent-task-older")) return
  laneHistory.closest("dialog").close()
  await step()
  await tool("对话回放")
  const localFile = await (await fetch("/test-replay")).blob()
  const localPicker = await wait('.tool-page input[accept=".dshgo"]')
  const transfer = new DataTransfer()
  transfer.items.add(new File([localFile], "chat.dshgo"))
  localPicker.files = transfer.files
  localPicker.dispatchEvent(new Event("change"))
  await wait(".replay-body .reply", "Replay answer")
  await wait(".replay-body .reply .dsh-ui-metric strong", "7")
  const plot = await wait(".replay-body .dsh-ui-plot svg")
  if (plot.querySelectorAll("rect").length !== 2) return
  ;(await wait(".replay-body [data-kind=bar] .dsh-ui-expand")).click()
  const detail = await wait("dialog.dsh-ui-detail[open]")
  detail.querySelector('button[aria-label="放大图表"]').click()
  if (Number(detail.querySelector(".dsh-ui-detail-graph").style.getPropertyValue("--detail-scale")) <= 1) return
  ;(await wait(".dsh-ui-detail[open] .dsh-ui-chart-tools button", "查看数据表")).click()
  const filter = await wait(".dsh-ui-detail[open] .dsh-ui-filter input")
  filter.value = "-2"
  filter.dispatchEvent(new Event("input"))
  if (detail.querySelectorAll("tbody tr").length !== 1 || !detail.querySelector("tbody").textContent.includes("-2")) return
  detail.querySelector('button[aria-label="关闭"]').click()
  const tableToggle = await wait(".replay-body .dsh-ui-chart-data summary")
  if (tableToggle.parentElement.querySelector("table")) return
  tableToggle.click()
  await wait(".dsh-ui-chart-data[open] td", "-2")
  ;(await wait(".replay-body .dsh-ui-source summary")).click()
  await wait(".dsh-ui-source[open] code", "Shipments")
  const dots = await wait(".replay-body [data-kind=scatter] svg")
  if (dots.querySelectorAll("circle").length !== 2 || !dots.querySelector("line[stroke-dasharray]")) return
  await wait(".replay-body [data-kind=radar] polygon[fill-opacity]")
  await wait(".replay-body [data-kind=gauge] svg text", "75")
  const heat = await wait(".replay-body .dsh-ui-heatmap td", "-3")
  if (!heat.style.backgroundColor) return
  ;(await wait(".replay-body [data-kind=scatter] .dsh-ui-chart-data summary")).click()
  await wait(".replay-body [data-kind=scatter] .dsh-ui-chart-data[open] td", "4")
  await wait(".replay-body [data-kind=bar] svg circle")
  const area = await wait(".replay-body [data-kind=area] svg")
  if (area.querySelectorAll("path[fill-opacity]").length !== 4) return
  await wait(".replay-body [data-kind=gantt] svg rect[transform]")
  ;(await wait(".replay-body [data-kind=waterfall] .dsh-ui-chart-data summary")).click()
  await wait(".replay-body [data-kind=waterfall] .dsh-ui-chart-data[open] td", "8")
  ;(await wait(".replay-body .dsh-ui-option", "Seven")).click()
  await wait(".replay-body .dsh-ui-verdict", "答对了")
  ;(await wait(".replay-body .dsh-ui-retry:not([hidden])")).click()
  await wait(".replay-body .dsh-ui-option:enabled", "Seven")
  ;(await wait(".replay-body .dsh-ui-checklist input")).click()
  await wait(".replay-body .dsh-ui-checklist output", "1/2")
  ;(await wait(".replay-body .dsh-ui-clear")).click()
  await wait(".replay-body .dsh-ui-checklist output", "0/2")
  await wait(".replay-body [data-kind=boxplot] svg circle")
  ;(await wait(".replay-body [data-kind=boxplot] .dsh-ui-chart-data summary")).click()
  await wait(".replay-body [data-kind=boxplot] .dsh-ui-chart-data[open] td", "3.25")
  await wait(".replay-body [data-kind=candlestick] svg rect[fill-opacity]")
  ;(await wait(".replay-body [data-kind=candlestick] .dsh-ui-chart-data summary")).click()
  await wait(".replay-body [data-kind=candlestick] .dsh-ui-chart-data[open] td", "900")
  const countdown = await wait(".replay-body .dsh-ui-timer-toggle")
  countdown.scrollIntoView({ block: "center" })
  countdown.click()
  await wait(".replay-body .dsh-ui-timer-status", "时间到")
  ;(await wait(".replay-body .dsh-ui-timer-reset")).click()
  await wait(".replay-body .dsh-ui-timer .dsh-ui-clock", "00:01")
  ;(await wait(".replay-body [data-kind=plot] .dsh-ui-plot-controls button")).click()
  const graph = await wait("dialog.dsh-ui-plot-dialog[open]")
  const curve = () => graph.querySelector(".dsh-ui-plot path[stroke]").getAttribute("d")
  const home = curve()
  graph.querySelector('button[aria-label="放大图像"]').click()
  if (home === curve()) return
  graph.querySelector('button[aria-label="恢复初始范围"]').click()
  if (home !== curve()) return
  graph.querySelector('button[aria-label="关闭"]').click()
  await wait(".replay-body .dsh-ui-metric strong", "¥10,000")
  const increment = await wait(".replay-body .dsh-ui-input[data-kind=stepper] button:last-child")
  increment.click()
  await wait(".replay-body .dsh-ui-metric strong", "¥15,000")
  const budget = increment.closest(".dsh-ui-card")
  budget.querySelector(".dsh-ui-expand").click()
  const grid = await wait("dialog.dsh-ui-detail[open] .dsh-ui-grid")
  if (grid.querySelector("td:nth-child(2)").textContent !== "3") return
  grid.closest("dialog").close()
  await wait(".replay-body .dsh-ui-dialect .dsh-ui-metric strong", "78")
  const inertNote = await wait(".replay-body .dsh-ui-dialect .dsh-ui-web", "可交互内容")
  if (inertNote.closest(".dsh-ui-card").querySelector(".dsh-ui-reply, input, a")) return
  await wait(".replay-body .dsh-ui-item-icon svg")
  const routeTab = await wait(".replay-body .dsh-ui-tab", "Route")
  routeTab.click()
  if (routeTab.getAttribute("aria-selected") !== "true") return
  const stages = await wait(".replay-body .dsh-ui-cell-grid .dsh-ui-fold", "Stages")
  stages.click()
  if ((await wait(".replay-body .dsh-ui-section-timeline li", "Checked in")).closest("[hidden]")) return
  ;(await wait(".replay-body .dsh-ui-pager button:last-child:enabled")).click()
  await wait(".replay-body .dsh-ui-carousel > section:not([hidden])", "Arrive")
  if (!document.querySelector(".replay-body .dsh-ui-pager button:last-child:disabled")) return
  await wait(".replay-body .dsh-ui-badge", "Transit")
  await wait(".replay-body .dsh-ui-pairs dd", "Harbor")
  await wait(".replay-body .dsh-ui-form-status", "已过期")
  await wait(".replay-body .dsh-ui-form .dsh-ui-input:disabled")
  await wait(".replay-body .dsh-ui-reply-chip", "已选择：Harbor")
  await wait('.replay-body .dsh-ui-choice[aria-pressed="true"]:disabled', "Harbor")
  const seek = await wait(".replay-controls input")
  seek.value = "2"
  seek.dispatchEvent(new Event("input"))
  await wait(".replay-body .dsh-ui-choice:disabled", "Pier")
  await wait(".replay-body .dsh-ui-reply-submit[hidden]")
  await wait(".replay-body .dsh-ui-form-status", "只读")
  await wait(".replay-body .dsh-ui-form-actions > button[hidden]")
  seek.value = "1"
  seek.dispatchEvent(new Event("input"))
  if (document.querySelector(".replay-body .reply")) return
  ;(await wait(".replay-controls button")).click()
  await wait(".replay-body .reply", "Replay answer")
  await step()
  ;(await wait(".tool-page button", "我的分享链接")).click()
  ;(await wait(".hosted-dialog[open]", "本机暂无分享记录")).close()
  await step()
  await tool("门廊")
  ;(await wait(".porch-current button", "添加")).click()
  await wait(".porch-sheet[open] .porch-field input")
  document.querySelector(".porch-sheet[open]").close()
  await step()
  const cover = await wait(".whale-banner img")
  await cover.decode()
  ;(await wait(".whale-banner button", "先逛 3D 小屋")).click()
  const island = await wait(".whale-scene[open]")
  const frame = await wait(".whale-scene iframe")
  if (frame.getAttribute("sandbox") !== "allow-scripts") return
  if (document.createElement("canvas").getContext("webgl2")) {
    await wait(".whale-scene iframe.ready")
    if (frame.contentDocument !== null) return
    for (const option of ["落日", "铭牌"]) {
      ;(await wait(".whale-controls button", option)).click()
      await wait('.whale-controls button[aria-pressed="true"]', option)
    }
  }
  island.close()
  while (frame.isConnected) await new Promise((resolve) => setTimeout(resolve, 50))
  await step()
  await tool("酒馆")
  await wait(".tavern-library select", "CHARX")
  await step()
  ;(await wait(".tavern-library button:enabled", "新建角色")).click()
  ;(await wait(".tavern-editor input")).value = "Lighthouse"
  ;(await wait(".tavern-editor textarea[aria-label^=开场白]")).value = "Welcome {{user}} [emotion:happy]"
  ;(await wait(".tavern-editor button.primary", "保存角色")).click()
  await wait(".tavern-library select", "Lighthouse")
  await step()
  ;(await wait(".tavern-library button:enabled", "新建对话")).click()
  const greeting = await wait(".tavern-bubble", "Welcome User")
  if (greeting.textContent.includes("[emotion:")) return
  const reviewMemory = async (setting, confirm) => {
    ;(await wait(".tavern-remember-open:enabled")).click()
    const selector = ".tavern-remember[open] .tavern-remember-toggle:enabled"
    const on = ":checked"
    const off = ":not(:checked)"
    ;(await wait(selector + (setting ? off : on))).click()
    ;(await wait(".tavern-remember[open] .tavern-remember-confirm", confirm)).click()
    ;(await wait(selector + (setting ? on : off))).closest("dialog").close()
  }
  await reviewMemory(true, "确认开启收集")
  await reviewMemory(false, "关闭并丢弃")
  const rolls = ".tavern-rolls[open] .tavern-rolls-toggle:enabled"
  ;(await wait(".tavern-rolls-open:enabled")).click()
  ;(await wait(rolls + ":not(:checked)")).click()
  await wait(".tavern-rolls-review", "最多追加 3 次模型请求")
  ;(await wait(".tavern-rolls-confirm", "确认授权掷骰")).click()
  ;(await wait(rolls + ":checked")).closest("dialog").close()
  ;(await wait(".tavern-rolls-open:enabled")).click()
  ;(await wait(rolls + ":checked")).click()
  ;(await wait(rolls + ":not(:checked)")).closest("dialog").close()
  ;(await wait(".live2d button", "Live2D 舞台")).click()
  await wait(".live2d button", "导入素材包")
  ;(await wait(".live2d button", "收起")).click()
  await step()
  const draftLine = await wait(".tool-page textarea")
  draftLine.value = "Stay here"
  draftLine.focus()
  draftLine.dispatchEvent(new KeyboardEvent("keydown", { key: ",", ctrlKey: true, bubbles: true, cancelable: true }))
  const desktopDialog = (await wait("dialog[open] .desktop-close-to-tray:enabled:checked")).closest("dialog")
  await wait("dialog[open] .desktop-autostart:enabled:not(:checked)")
  desktopDialog.close()
  if (!draftLine.isConnected || draftLine.value !== "Stay here") return
  await step()
  const draftPanel = "dialog[open] .tavern-card-drafts:enabled "
  ;(await wait(".tavern-card-drafts-open:enabled")).click()
  ;(await wait(draftPanel + "button", "新建角色草稿")).click()
  ;(await wait(draftPanel + 'input[aria-label="角色名称"]')).value = "Unselected name"
  ;(await wait(draftPanel + 'textarea[aria-label="角色设定"]')).value = "Coastal watch"
  ;(await wait(draftPanel + "button", "保存草稿并核对")).click()
  ;(await wait(draftPanel + "strong", "Unselected name")).closest("dialog").close()
  ;(await wait(".tavern-card-drafts-open:enabled")).click()
  ;(await wait(draftPanel + "button", "Unselected name")).click()
  ;(await wait(draftPanel + "label", "角色名称")).querySelector("input").click()
  ;(await wait(draftPanel + "button.primary:enabled", "应用到原卡")).click()
  ;(await wait(draftPanel + "button.danger:enabled", "应用到原卡")).click()
  await wait("#notice", "已保存角色 Lighthouse")
  if (draftLine.value !== "Stay here") return
  await step()
  ;(await wait(".tavern-branches summary")).click()
  ;(await wait(".tavern-branches button", "新分支")).click()
  ;(await wait(".tavern-editor textarea")).value = "Across the bay"
  ;(await wait(".tavern-editor button.primary", "保存")).click()
  await wait(".tavern-bubble", "Across the bay")
  ;(await wait(".tavern-search-open:enabled")).click()
  const tavernQuery = await wait(".tavern-search input[type=search]")
  tavernQuery.value = "welcome"
  tavernQuery.dispatchEvent(new Event("input"))
  ;(await wait(".tavern-search-hit", "Welcome User")).click()
  await wait(".tavern-search-whole", "Welcome User")
  if (!document.querySelector(".tavern-bubble").textContent.includes("Across the bay")) return
  ;(await wait(".tavern-search-go")).click()
  await wait(".tavern-bubble.tavern-jump", "Welcome User")
  if (draftLine.value !== "Stay here") return
  ;(await wait(".tool-page button", "预设与人设")).click()
  ;(await wait(".tavern-prompts input[type=text]")).value = "Gull"
  ;(await wait(".tavern-prompts textarea")).value = "Keeper"
  ;(await wait(".tavern-prompts button.primary", "保存")).click()
  while (document.querySelector("dialog[open]")) await new Promise((resolve) => setTimeout(resolve, 50))
  if (draftLine.value !== "Stay here") return
  await step()
  ;(await wait(".tool-page button", "预设与人设")).click()
  if (
    (await wait(".tavern-prompts input[type=text]")).value !== "Gull" ||
    (await wait(".tavern-prompts textarea")).value !== "Keeper"
  )
    return
  document.querySelector("dialog[open]").close()
  await step()
  ;(await wait(".tavern-library button:enabled", "新建群聊")).click()
  ;(await wait(".tavern-group input[type=text]")).value = "Harbor team"
  ;(await wait(".tavern-group select")).value = "manual"
  ;(await wait(".tavern-group button.primary", "新建群聊")).click()
  await wait(".tavern-library select", "群聊 · Harbor team")
  await wait(".tool-page button", "群聊设置")
  const line = await wait('textarea[aria-label="酒馆消息"]')
  line.value = "The tide is turning"
  ;(await wait(".tool-page button.primary:enabled", "发送")).click()
  await wait(".tavern-bubble", "The tide is turning")
  while (line.value) await new Promise((resolve) => setTimeout(resolve, 50))
  await step()
  ;(await wait(".tool-page button:enabled", "群聊设置")).click()
  ;(await wait(".tavern-group input[type=text]")).value = "Harbor watch"
  ;(await wait(".tavern-group button.primary", "保存")).click()
  await wait(".tavern-library select", "群聊 · Harbor watch")
  await tool("创意工坊")
  await wait(".ws-tile .ws-paper")
  await tool("酒馆")
  await wait(".tavern-library select", "群聊 · Harbor watch")
  await wait(".tavern-bubble", "The tide is turning")
  await step()
  ;(await wait(".tavern-library button:enabled", "人设库")).click()
  ;(await wait(".tavern-personas:enabled input[type=text]")).value = "Navigator"
  ;(await wait(".tavern-personas textarea")).value = "Mapping the coast"
  ;(await wait(".tavern-personas button.primary", "保存到人设库")).click()
  await wait(".tavern-personas select", "Navigator")
  ;(await wait(".tavern-personas button:enabled:not([hidden])", "设为默认")).click()
  await wait(".tavern-personas button", "取消默认")
  document.querySelector("dialog[open]").close()
  ;(await wait(".tavern-library button:enabled", "新建对话")).click()
  await wait(".tavern-bubble", "Welcome Navigator")
  await step()
  const inputLine = await wait('textarea[aria-label="酒馆消息"]')
  inputLine.value = "Log entry"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Log entry")
  ;(await wait(".tool-page button:enabled", "旁白")).click()
  ;(await wait(".tavern-editor textarea")).value = "Night falls"
  ;(await wait(".tavern-editor button.primary", "插入旁白")).click()
  await wait(".tavern-bubble", "Night falls")
  await step()
  ;(await wait(".tavern-bubble.mine .tavern-branches summary")).click()
  ;(await wait(".tavern-bubble.mine button", "从此删除")).click()
  ;(await wait("dialog[open] button.danger", "删除")).click()
  const undo = await wait(".tool-page button:not([hidden]):enabled", "撤销分支删除")
  if (document.querySelector(".tavern-log").textContent.includes("Night falls")) return
  undo.click()
  await wait(".tavern-bubble", "Night falls")
  await step()
  ;(await wait(".tavern-tree-open:enabled")).click()
  const scene = await wait(".tavern-tree-item", "Night falls")
  scene.querySelector(".tavern-tree-hide").click()
  ;(await wait(".tavern-tree-item[data-hidden=true] .tavern-tree-restore")).click()
  const restored = await wait(".tavern-tree-item[data-hidden=false]", "Night falls")
  restored.querySelector(".tavern-tree-go").click()
  await wait(".tavern-bubble.tavern-jump", "Night falls")
  await step()
  const rooms = document.querySelector(".tavern-library select[aria-label=选择酒馆对话]")
  const activeRoom = rooms.value
  document.querySelector("details.tavern-notes").open = true
  ;(await wait(".tavern-delete-chat:enabled")).click()
  ;(await wait("dialog[open] .tavern-delete-cancel")).click()
  if (!activeRoom || rooms.value !== activeRoom) return
  ;(await wait(".tavern-delete-chat:enabled")).click()
  ;(await wait("dialog[open] .tavern-delete-confirm:enabled")).click()
  await wait(".tavern-library:enabled select:not(:has(option[value='" + activeRoom + "']))", "群聊 · Harbor watch")
  await step()
  const pickHistory = async () => {
    ;(await wait(".tavern-deepseek-launch:enabled")).click()
    ;(await wait("dialog[open] .tavern-deepseek-pick:enabled")).click()
  }
  await pickHistory()
  const choose = await wait(".tavern-deepseek-list input[type=checkbox]:enabled")
  if (choose.checked) return
  choose.click()
  ;(await wait(".tavern-deepseek-import:enabled")).click()
  await wait(".tavern-bubble .markdown", "Before sunrise")
  await wait(".tavern-branches option:checked", "Before sunrise")
  await wait(".tavern-branches option:not(:checked)", "Other choice")
  await step()
  const importedRoom = rooms.value
  await pickHistory()
  ;(await wait(".tavern-deepseek-existing:enabled", "Bay history")).click()
  await wait("body:not(:has(dialog[open])) .tavern-bubble .markdown", "Before sunrise")
  if (!importedRoom || rooms.value !== importedRoom) return
  await step()
  const savedParameters = { temperature: "0", openai_max_context: "80000", openai_max_tokens: "2500" }
  ;(await wait(".tool-page button", "预设与人设")).click()
  ;(await wait(".tavern-params summary")).click()
  for (const [name, value] of Object.entries(savedParameters)) {
    const setting = await wait('.tavern-params input[name="' + name + '"]')
    setting.value = value
    setting.dispatchEvent(new Event("input"))
  }
  ;(await wait(".tavern-prompts button.primary", "保存")).click()
  await wait("body:not(:has(dialog[open])) .tavern-channel")
  ;(await wait(".tool-page button", "预设与人设")).click()
  for (const [name, value] of Object.entries(savedParameters)) {
    const effective = await wait('.tavern-params output[data-effective="' + name + '"]')
    const saved = await wait('.tavern-params input[name="' + name + '"]')
    if (effective.textContent !== value || saved.value !== value) return
  }
  document.querySelector("dialog[open]").close()
  await step()
  const modelURL = await (await fetch("/test-model")).text()
  ;(await wait(".tavern-channel input[type=url]")).value = modelURL
  ;(await wait(".tavern-channel input[placeholder=模型名称]")).value = "local"
  inputLine.value = "Forecast?"
  ;(await wait(".tool-page button.primary:enabled", "发送")).click()
  await wait(".tavern-bubble .markdown", "Clear skies")
  await step()
  ;(await wait(".tavern-usage-open:enabled")).click()
  await wait("dialog[open] .tavern-usage-model", "weather")
  await wait(".tavern-usage-total [data-metric=tokens]", "23")
  await wait(".tavern-usage-total [data-metric=cache]", "7")
  ;(await wait(".tavern-usage-all:enabled")).click()
  await wait('.tavern-usage-rank[data-chat="' + importedRoom + '"]')
  document.querySelector("dialog[open].tavern-usage").close()
  await step()
  ;(await wait(".tavern-helper input[type=url]")).value = modelURL
  ;(await wait(".tavern-helper input[aria-label=辅助模型名称]")).value = "planner"
  inputLine.value = "Unsent draft"
  ;(await wait(".tavern-director-open")).click()
  const director = ".tavern-director[open] "
  await wait(director + "strong", "planner")
  await wait(director + "p", "私密笔记")
  if ((await wait(director + "input[type=checkbox]:enabled")).checked) return
  ;(await wait(director + "button.primary:enabled", "生成建议")).click()
  await wait(director + ".tavern-beat", "The tide is rising")
  const notes = await wait(director + "details")
  if (notes.open) return
  notes.querySelector("summary").click()
  await wait(director + "details[open] p", "Private chart")
  const choices = document.querySelectorAll(director + ".tavern-suggestion")
  if (choices.length !== 3 || !choices[1].querySelector("small").textContent.includes("Rough water")) return
  await step()
  ;(await wait(director + "input[type=number]:enabled")).value = "5"
  ;(await wait(director + "input[type=checkbox]:enabled")).click()
  await wait(".tavern-director-open", "自动")
  await wait(director + "input[type=checkbox]:checked:enabled")
  document.querySelector("dialog[open].tavern-director").close()
  ;(await wait(".tavern-director-open")).click()
  const automatic = await wait(director + "input[type=checkbox]:checked:enabled")
  if ((await wait(director + "input[type=number]")).value !== "5") return
  automatic.click()
  await wait(director + "input[type=checkbox]:not(:checked):enabled")
  ;(await wait(director + ".tavern-suggestion", "Sail east")).click()
  await wait("body:not(:has(dialog[open])) .tavern-director-open")
  if (inputLine.value !== "Unsent draft\nSail east" || document.querySelector(".tavern-pending")) return
  inputLine.value = ""
  await step()
  ;(await wait(".tavern-recent-open:enabled")).click()
  await wait(".tavern-recent .tavern-search-hit", "Clear skies")
  const recent = await wait(".tavern-recent input")
  recent.value = "Harbor watch"
  recent.form.requestSubmit()
  ;(await wait(".tavern-recent .tavern-search-hit", "Harbor watch")).click()
  await wait(".tavern-bubble", "The tide is turning")
  const older = [...rooms.options].find((option) => !option.selected)
  if (!older || rooms.selectedIndex !== 0) return
  rooms.value = older.value
  rooms.dispatchEvent(new Event("change"))
  await wait(".tavern-bubble", "Welcome User")
  inputLine.value = "Back at the lighthouse"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Back at the lighthouse")
  if (rooms.selectedIndex !== 0 || rooms.value !== older.value) return
  await step()
  ;(await wait(".tavern-library button:enabled", "导入角色卡")).click()
  await wait(".tavern-library select option:checked", "Voyage")
  ;(await wait(".tavern-library button:enabled", "新建对话")).click()
  await wait(".tavern-bubble", "At anchor")
  await step()
  inputLine.value = "Check the log"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Check the log")
  ;(await wait(".tavern-scripts-open:enabled")).click()
  ;(await wait('[data-source="character"] .tavern-script-sent')).click()
  await wait(".tavern-script-reply", "Check the log")
  if (document.querySelector(".tavern-script-result")) return
  ;(await wait(".tavern-listener-keep")).click()
  ;(await wait(".tavern-listener-auto")).click()
  ;(await wait(".tavern-script-confirm:enabled", "允许并开启自动监听")).click()
  ;(await wait(".tavern-script-echo", "log 1: Check the log")).closest("dialog").close()
  await wait(".tavern-listener", "自动监听中")
  inputLine.value = "Full speed"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Full speed")
  ;(await wait(".tavern-listener-result")).click()
  await wait(".tavern-script-echo", "log 2: Full speed")
  ;(await wait(".tavern-script-body button", "返回列表")).click()
  await wait('[data-source="character"] .tavern-script-button', "Board")
  if (document.querySelector(".tavern-script-sent")) return
  const openPanel = async () => {
    ;(await wait('[data-source="character"] .tavern-script-panel-open')).click()
    await wait(".tavern-script-source", "eventOnButton")
    ;(await wait(".tavern-script-confirm:enabled")).click()
  }
  const pressMark = async (n) => {
    ;(await wait(".tavern-script-panel-button", "Mark")).click()
    ;(await wait(".tavern-script-panel-confirm:enabled")).click()
    await wait(".tavern-script-echo", "mark " + n)
  }
  await openPanel()
  await pressMark(1)
  await pressMark(2)
  ;(await wait(".tavern-script-panel-close")).click()
  ;(await wait(".tavern-scripts-open:enabled")).click()
  await openPanel()
  await pressMark(1)
  ;(await wait(".tavern-script-panel-close")).click()
  await step()
  inputLine.value = "Raise sail"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Raise sail")
  inputLine.value = "Keep this draft"
  ;(await wait(".tavern-scripts-open:enabled")).click()
  // Selection order must not let the reader run before the writer.
  for (const name of ["Signal reader", "Log writer"]) {
    ;(await wait(".tavern-script-entry", name)).querySelector(".tavern-script-select").click()
  }
  ;(await wait(".tavern-script-group-review:enabled")).click()
  await wait(".tavern-script-reply", "Raise sail")
  const sources = document.querySelectorAll(".tavern-script-source")
  if (sources.length !== 2 || !sources[0].textContent.includes("insertOrAssignVariables") ||
      !sources[1].textContent.includes("getVariables().mark") || document.querySelector(".tavern-script-result")) return
  ;(await wait(".tavern-listener-keep")).click()
  ;(await wait(".tavern-listener-auto")).click()
  ;(await wait(".tavern-script-confirm:enabled", "允许并开启自动监听")).click()
  await wait(".tavern-script-echo", "write 1: Raise sail")
  const readSignal = await wait(".tavern-script-echo", "read 1 / 1: Raise sail")
  if (inputLine.value !== "Keep this draft" || document.querySelectorAll(".tavern-script-result").length !== 2) return
  readSignal.closest("dialog").close()
  await wait(".tavern-listener:not([hidden])", "自动监听中")
  inputLine.value = "Change course"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Change course")
  if (inputLine.value) return
  inputLine.value = "Still unsent"
  ;(await wait(".tavern-listener-result:not([hidden])")).click()
  await wait(".tavern-script-echo", "write 2: Change course")
  await wait(".tavern-script-input", "Writer 2")
  const signalDraft = await wait(".tavern-script-input", "read 2 / 2: Change course")
  if (inputLine.value !== "Still unsent") return
  signalDraft.closest(".tavern-script-result").querySelector(".tavern-script-apply").click()
  if (inputLine.value !== "read 2 / 2: Change course" || document.querySelector(".tavern-pending")) return
  ;(await wait(".tavern-listener-stop")).click()
  await wait(".tavern-listener[hidden]")
  inputLine.value = ""
  ;(await wait(".tavern-library button:enabled", "新建对话")).click()
  while (document.querySelector(".tavern-bubble.mine")) await new Promise((resolve) => setTimeout(resolve, 50))
  await wait(".tavern-bubble", "At anchor")
  await step()
  ;(await wait(".tavern-scripts-open:enabled")).click()
  ;(await wait('[data-source="character"] .tavern-script-button', "Board")).click()
  await wait(".tavern-script-source", "eventOnButton")
  if (document.querySelector(".tavern-script-result")) return
  inputLine.value = "Keep until approved"
  ;(await wait(".tavern-script-confirm:enabled")).click()
  await wait(".tavern-script-echo", "At anchor")
  await wait(".tavern-script-input", "Set sail")
  if (inputLine.value !== "Keep until approved") return
  ;(await wait(".tavern-script-apply")).click()
  if (inputLine.value !== "Set sail" || document.querySelector(".tavern-pending")) return
  await step()
  const readCargo = async () => {
    ;(await wait(".tavern-state-open:enabled")).click()
    ;(await wait("dialog[open].tavern-state .tavern-state-value", "cargo")).click()
    return (await wait("dialog[open].tavern-state .tavern-state-current")).textContent
  }
  if ((await readCargo()) !== "0") return
  ;(await wait(".tavern-state-edit")).click()
  ;(await wait(".tavern-state-input")).value = "3"
  ;(await wait(".tavern-state-review")).click()
  ;(await wait(".tavern-state-confirm")).click()
  await wait(".tavern-state-value", "cargo")
  document.querySelector("dialog[open].tavern-state").close()
  if ((await readCargo()) !== "4") return
  document.querySelector("dialog[open].tavern-state").close()
  ;(await wait(".tavern-helper input[type=url]")).value = modelURL
  ;(await wait(".tavern-helper input[aria-label=辅助模型名称]")).value = "voyage-planner"
  ;(await wait(".tavern-director-open:enabled")).click()
  await wait(director + ".tavern-story b", "Departure")
  await wait(director + ".tavern-story p", "Sail together")
  await wait(director + ".tavern-events small", "自动导演已关闭")
  await step()
  const eventSummary = (counts, effects = "") => {
    const view = document.querySelector(director + ".tavern-events")
    return (
      [...view.querySelectorAll("dd")].map((n) => n.textContent).join(",") === counts &&
      [...view.querySelectorAll("li")].map((n) => n.textContent).join(",") === effects &&
      !/raw-docking-proposal|private-berth|hiddenRoute|Moon reef|Harbor signal/.test(view.closest("dialog").textContent)
    )
  }
  ;(await wait(director + "input[type=number]:enabled")).value = "4"
  ;(await wait(director + "input[type=checkbox]:enabled")).click()
  await wait(director + "input[type=checkbox]:checked:enabled")
  await wait(director + ".tavern-events small", "可执行")
  ;(await wait(director + "button.primary:enabled", "生成建议")).click()
  await wait(director + ".tavern-beat", "The tide is rising")
  if (!eventSummary("1,0,0,0")) return
  document.querySelector("dialog[open].tavern-director").close()
  await step()
  ;(await wait(".tavern-channel input[type=url]")).value = modelURL
  ;(await wait(".tavern-channel input[placeholder=模型名称]")).value = "voyage"
  if (inputLine.value !== "Set sail") return
  ;(await wait(".tool-page button.primary:enabled", "发送")).click()
  await wait(".tavern-bubble .markdown", "Land ahead")
  if ((await readCargo()) !== "7") return
  ;(await wait("dialog[open].tavern-state button", "返回列表")).click()
  ;(await wait(".tavern-runs-open")).click()
  for (const label of ["你改的", "模型改的", "卡的规则", "剧情", "导演", "卡事件"]) {
    await wait(".tavern-runs-list li strong", label)
  }
  await wait(".tavern-runs-list li p", "当前分支")
  ;(await wait(".tavern-runs-back")).click()
  await wait(".tavern-state-value", "cargo")
  document.querySelector("dialog[open].tavern-state").close()
  ;(await wait(".tavern-director-open:enabled")).click()
  await wait(director + ".tavern-story b", "Arrival")
  await wait(director + ".tavern-story", "Safe port")
  if (!eventSummary("1,1,1,1", "Mooring confirmed,Harbor badge")) return
  document.querySelector("dialog[open].tavern-director").close()
  await step()
  inputLine.value = "Enter port"
  ;(await wait(".tool-page button.primary:enabled", "发送")).click()
  await wait(".tavern-bubble .markdown", "In port")
  ;(await wait(".tavern-director-open:enabled")).click()
  await wait(director + ".tavern-events small", "可执行")
  if (!eventSummary("1,1,1,0")) return
  document.querySelector("dialog[open].tavern-director").close()
  await step()
  ;(await wait(".tavern-pack-draft-open:enabled")).click()
  const draft = "dialog[open].tavern-pack-draft"
  ;(await wait(draft + " .tavern-pack-draft-preview:enabled")).click()
  await wait(draft + " .tavern-pack-draft-save:enabled")
  const summary = await wait(draft + " .tavern-pack-draft-findings", "未选状态路径")
  if (["Moon reef", "hiddenRoute", "private-berth"].some(value => summary.textContent.includes(value))) return
  ;(await wait(draft + " .tavern-pack-draft-root")).click()
  await wait(draft + " .tavern-pack-draft-save:disabled")
  ;(await wait(draft + " .tavern-pack-draft-preview:enabled")).click()
  await wait(draft + " .tavern-pack-draft-save:enabled")
  if (summary.textContent.includes("未选状态路径")) return
  document.querySelector(draft).close()
  await step()
  const packs = "dialog[open].tavern-packs"
  const packEntry = packs + " .tavern-pack-entry:enabled"
  const packSelect = packs + " .tavern-pack-version"
  const selectPack = async (label, localID) => {
    const options = await wait(packSelect + ":enabled")
    options.selectedIndex = [...options.options].findIndex((o) => o.text === label)
    options.dispatchEvent(new Event("change"))
    await wait(packSelect + " option:checked", label)
    await wait(packs + " .tavern-pack-resource strong", localID)
  }
  inputLine.value = "Keep this draft"
  ;(await wait(".tavern-packs-open:enabled")).click()
  const manual = await wait(packEntry, "Port manual")
  if (!manual.textContent.includes("summer") || !manual.textContent.includes("2 个版本")) return
  manual.click()
  await wait(packSelect + " option:checked", "summer")
  await selectPack("spring", "lookout")
  await step()
  const bindings = "dialog[open].tavern-bindings"
  const saveBindings = async () => {
    ;(await wait(bindings + " .tavern-bindings-save:enabled")).click()
    await wait(bindings + " [role=status]", "绑定已保存。")
    await wait(bindings + " .tavern-bindings-save:disabled")
  }
  ;(await wait(packs + " .tavern-bindings-add-global:enabled")).click()
  await wait(bindings + " .tavern-binding-version option:checked", "spring")
  await wait(bindings + " .tavern-binding", "未保存，预览可查看资源数量。")
  ;(await wait(bindings + " .tavern-bindings-preview:enabled")).click()
  await wait(bindings + " h3", "当前范围预览 · 尚未保存")
  await wait(bindings + " .tavern-binding", "启用后提供 1 本世界书和 1 条正则规则。")
  if (/Unsent navigation note|Alongside pier|In port/.test(document.querySelector(bindings).textContent)) return
  await wait(".tavern-bubble .markdown", "In port")
  await step()
  await saveBindings()
  await wait(".tavern-bubble .markdown", "Alongside pier")
  if (inputLine.value !== "Keep this draft") return
  ;(await wait(bindings + " button:enabled", "返回")).click()
  await selectPack("summer", "pilot")
  ;(await wait(packs + " button:enabled", "返回列表")).click()
  ;(await wait(packs + " .tavern-bindings-global:enabled")).click()
  await wait(bindings + " .tavern-binding-version option:checked", "spring")
  await wait(bindings + " .tavern-binding", "启用后提供 1 本世界书和 1 条正则规则。")
  await wait(bindings + " .tavern-bindings-save:disabled")
  await step()
  ;(await wait(bindings + " .tavern-binding-toggle:enabled", "停用")).click()
  await saveBindings()
  await wait(bindings + " .tavern-binding", "已停用")
  await wait(".tavern-bubble .markdown", "In port")
  if (inputLine.value !== "Keep this draft") return
  inputLine.value = ""
  ;(await wait(bindings + " button:enabled", "返回")).click()
  ;(await wait(packEntry, "Port manual")).click()
  await wait(packSelect + " option:checked", "summer")
  await step()
  const actors = '.tavern-library select[aria-label="选择角色"]'
  ;(await wait(packs + " .tavern-pack-cast:enabled")).click()
  await wait(packs, "不会复制包内其他资源")
  if ((await wait(actors)).textContent.includes("Harbor pilot")) return
  ;(await wait(packs + " .tavern-pack-cast-confirm:enabled")).click()
  await wait(packs + " [role=status]", "已创建独立角色")
  await wait(actors + " option", "Harbor pilot")
  await step()
  ;(await wait(packs + " button.danger:enabled", "移除此版本")).click()
  await wait(packs + " strong", "summer")
  ;(await wait(packs + " button.danger:enabled", "确认移除")).click()
  await wait(packSelect + " option:checked", "summer（已移除）")
  if (document.querySelector(packs + " button.danger")) return
  document.querySelector(packs).close()
  await step()
  ;(await wait(".tavern-packs-open:enabled")).click()
  const visible = await wait(packEntry, "spring")
  if (visible.textContent.includes("summer") || visible.textContent.includes("2 个版本")) return
  ;(await wait(packs + ' input[type="checkbox"]:enabled')).click()
  ;(await wait(packEntry, "summer（已移除）")).click()
  await wait(packSelect + " option:checked", "summer（已移除）")
  await wait(packs + " .tavern-pack-resource strong", "pilot")
  await wait(packs + " .tavern-pack-member", "Port guide")
  ;(await wait(packs + " .tavern-pack-member-create:enabled")).click()
  await wait(packs, "不复制素材或其他成员")
  ;(await wait(packs + " .tavern-pack-member-confirm:enabled")).click()
  await wait(packs + " [role=status]", "Port guide")
  await wait(actors + " option", "Port guide")
  document.querySelector(packs).close()
  await wait(actors + " option", "Harbor pilot")
  await step()
  inputLine.value = "Keep this alias draft"
  ;(await wait(".tavern-bindings-chat:enabled")).click()
  ;(await wait(bindings + " .tavern-binding-add:enabled")).click()
  await wait(bindings + " .tavern-binding-version option:checked", "spring")
  ;(await wait(bindings + " .tavern-binding-links:enabled")).click()
  const links = bindings + " .tavern-binding-links-panel"
  const targetOption = await wait(links + " .tavern-binding-alias-target option", "全局玩法包 · Port manual")
  targetOption.selected = true
  ;(await wait(links + " .tavern-binding-alias-name")).value = "portChart"
  ;(await wait(links + " .tavern-binding-alias-apply:enabled")).click()
  await wait(links + " strong", "portChart → 全局玩法包 · Port manual")
  ;(await wait(links + " .tavern-binding-member-create:enabled")).click()
  await wait(links + " .tavern-binding-cast strong", "Pier guide")
  await wait(links, "放弃更改不会删除角色")
  if ((await wait(actors)).textContent.includes("Pier guide")) return
  ;(await wait(links + " .tavern-binding-cast-confirm:enabled")).click()
  await wait(bindings + " [role=status]", "已创建独立角色「Pier guide」")
  await wait(actors + " option", "Pier guide")
  await wait(actors + " option:checked", "Voyage")
  ;(await wait(bindings + " button:enabled", "返回编辑")).click()
  await wait(bindings + " .tavern-binding-links", "别名 1 · 角色关联 1")
  ;(await wait(bindings + " .tavern-bindings-preview:enabled")).click()
  await wait(bindings + " .tavern-binding-composition", "已确认角色 1")
  await wait(bindings + " .tavern-binding-composition", "对话玩法包")
  if (inputLine.value !== "Keep this alias draft") return
  await saveBindings()
  await wait(".tavern-bubble .markdown", "Alongside pier")
  document.querySelector(bindings).close()
  await step()
  ;(await wait(".tavern-bindings-chat:enabled")).click()
  ;(await wait(bindings + " .tavern-binding-links:enabled", "别名 1 · 角色关联 1")).click()
  ;(await wait(links + " .tavern-binding-inspect:enabled")).click()
  await wait(links + " strong", "lookout · Pier guide · 清单角色 · spring")
  ;(await wait(links + " .tavern-binding-alias-edit:enabled")).click()
  await wait(links + " .tavern-binding-alias-target option:checked", "全局玩法包 · Port manual")
  ;(await wait(links + " .tavern-binding-alias-name")).value = "harborChart"
  ;(await wait(links + " .tavern-binding-alias-apply:enabled")).click()
  await wait(links + " strong", "harborChart → 全局玩法包 · Port manual")
  ;(await wait(bindings + " button:enabled", "返回编辑")).click()
  ;(await wait(bindings + " .tavern-binding-toggle:enabled", "停用")).click()
  await saveBindings()
  await wait(".tavern-bubble .markdown", "In port")
  if (inputLine.value !== "Keep this alias draft") return
  inputLine.value = ""
  document.querySelector(bindings).close()
  await step()
  if (!(await webviewGroup({ wait, step, actors, inputLine, modelURL }))) return
  await tool("创意工坊")
  ;(await wait(".ws-tile .ws-paper")).click()
  ;(await wait(".ws-controls button.primary:not(:disabled)", "应用主题")).click()
  await wait("html[data-workshop-theme]")
  await wait(".ws-tile .ws-badge.active")
  ;(await wait(".ws-tile .ws-water")).click()
  ;(await wait(".ws-controls button.primary:not(:disabled)", "显示桌宠")).click()
  await wait(".ws-friend img[src]")
  await step()
  document.querySelector("button[data-id=chat]").click()
  const input = await wait(".connect-link input")
  input.value = await (await fetch("/test-login")).text()
  input.form.requestSubmit()
  await wait(".host-picker .online")
  const composer = await wait(".composer textarea")
  composer.value = "所有工具 {0}"
  composer.dispatchEvent(new Event("input"))
  await language("en", "All tools")
  await wait(".host-picker .online")
  if ((await wait(".composer textarea")).value !== "所有工具 {0}") return
  await language("zh", "所有工具")
  ;(await wait(".new-chat-options:not([hidden])")).click()
  const preset = await wait(".new-chat-settings[open] select[name=preset]")
  if ([...preset.options].some(option => ["dsh-go-companion-full", "dsh-go-diagnostics"].includes(option.value))) return
  preset.value = "minimal"
  preset.dispatchEvent(new Event("change"))
  ;(await wait(".new-chat-settings[open] button.primary:enabled")).click()
  ;(await wait(".new-chat-options", "minimal")).click()
  ;(await wait(".new-chat-settings[open] .setup-reset")).click()
  if ((await wait(".new-chat-options")).textContent.includes("minimal")) return
  const suggestion = await wait(".chat-suggestions:not([hidden]) button:enabled", "看看工作区")
  suggestion.click()
  if (composer.value !== "所有工具 {0}\n" + suggestion.title || document.activeElement !== composer) return
  await tool("聊天建议")
  await wait(".chat-suggestions-switch[aria-checked=false]")
  if (!suggestion.closest("fieldset").hidden) return
  document.querySelector(".tool-dialog[open]").close()
  await tool("聊天建议")
  await wait(".chat-suggestions-switch[aria-checked=true]")
  ;(await wait(".turn-process-switch[aria-checked=true]", "完成后收起过程")).click()
  await wait(".turn-process-switch[aria-checked=false]")
  document.querySelector(".tool-dialog[open]").close()
  await tool("完成后收起过程")
  await wait(".turn-process-switch[aria-checked=true]")
  document.querySelector(".tool-dialog[open]").close()
  if (suggestion.closest("fieldset").hidden || composer.value !== "所有工具 {0}\n" + suggestion.title) return
  composer.value = ""
  composer.dispatchEvent(new Event("input"))
  await step()
  await tool("语音输入")
  ;(await wait(".tool-page button", "管理插件")).click()
  const voiceBundle = "@deepseek-ai/dsh-experimental-voice-input-bundle"
  const bundle = await wait(".tool-page .tool-list:not([inert]) > .tool-card", voiceBundle)
  bundle.querySelector("button:enabled").click()
  await step()
  ;(await wait("dialog[open] button.danger:enabled", "确定")).click()
  await step()
  await wait(".tool-page [role=status]", voiceBundle + " · 已启用")
  const enabledBundle = await wait(".tool-page .tool-card", voiceBundle)
  if (enabledBundle.querySelector("button")?.textContent !== "停用") return
  await step()
  await tool("语音输入")
  await wait(".tool-list", "音频最长")
  await step()
  composer.value = "Draft before help"
  composer.dispatchEvent(new Event("input"))
  await tool("使用帮助")
  ;(await wait(".guide-card")).click()
  ;(await wait(".guide-article button:enabled", "问 AI")).click()
  const question = await wait(".guide-question[open] textarea")
  question.value = "Where do I begin?"
  question.dispatchEvent(new Event("input"))
  ;(await wait(".guide-question[open] button", "加入草稿")).click()
  while (!composer.value.includes("Where do I begin?")) await new Promise((resolve) => setTimeout(resolve, 50))
  if (!composer.value.startsWith("Draft before help") || composer.readOnly) return
  composer.value = ""
  composer.dispatchEvent(new Event("input"))
  await step()
  await tool("主机设置导入与导出")
  const settings = await wait(".tool-page textarea")
  settings.value = await (await fetch("/test-profile")).text()
  settings.dispatchEvent(new Event("input"))
  ;(await wait(".tool-page button:enabled", "预览设置")).click()
  const setting = await wait(".profile-results label", "ui-workspace.recentViewLimit")
  const count = document.querySelectorAll(".profile-results label").length
  if (count < 2 || document.querySelector(".profile-results input:checked")) return
  setting.querySelector("input").click()
  await step()
  ;(await wait(".profile-results button:enabled", "确认导入")).click()
  await wait(".profile-results", "写入后已核对")
  ;(await wait(".tool-page button:enabled", "预览设置")).click()
  await wait(".profile-results label")
  if (document.querySelectorAll(".profile-results label").length !== count - 1) return
  if (document.querySelector(".profile-results").textContent.includes("ui-workspace.recentViewLimit")) return
  await step()
  ;(await wait(".tool-page button:enabled", "读取可导出的设置")).click()
  const portable = await wait(".profile-export label", "ui-workspace.recentViewLimit · 16")
  if (document.querySelector(".profile-export input:checked")) return
  portable.querySelector("input").click()
  ;(await wait(".profile-export button:enabled", "生成配置码")).click()
  settings.value = (await wait(".profile-output textarea[readonly]")).value
  settings.dispatchEvent(new Event("input"))
  ;(await wait(".tool-page button:enabled", "预览设置")).click()
  await wait(".profile-results", "没有可导入的差异")
  await step()
  await tool("模型与权限")
  await wait(".tool-page strong", "主机默认值 · 工作区内修改")
  for (const [permission, label] of [["read-only", "只读"], ["workspace-write", "工作区内修改"]]) {
    const choices = await wait('.tool-page select[aria-label="新会话默认权限"]')
    if (choices.querySelector('option[value="auto"]')) return
    choices.value = permission
    choices.dispatchEvent(new Event("change"))
    ;(await wait(".tool-page button:enabled", "设为默认")).click()
    ;(await wait("dialog[open] button.primary:enabled", "确定")).click()
    await wait(".tool-page strong", "主机默认值 · " + label)
  }
  await step()
  ;(await wait(".provider-add:enabled")).click()
  const route = await wait(".provider-create[open]")
  const endpoint = route.querySelector("input[type=url]")
  endpoint.value = modelURL + "/v1"
  endpoint.dispatchEvent(new Event("input"))
  route.querySelector("details").open = true
  route.querySelector(".provider-discover").click()
  ;(await wait(".provider-candidates label", "harbor-ui")).querySelector("input").click()
  ;(await wait(".provider-create[open] .primary:enabled")).click()
  const providerKey = await wait(".provider-key[open] input[type=password]")
  providerKey.value = crypto.getRandomValues(new Uint32Array(4)).join("-")
  providerKey.dispatchEvent(new Event("input"))
  ;(await wait(".provider-key[open] .primary:enabled")).click()
  await wait(".provider-profile", "主机已保存密钥")
  await step()
  ;(await wait(".provider-remove-key:enabled")).click()
  ;(await wait(".provider-confirm[open] .danger:enabled")).click()
  await wait(".provider-settings [role=status]", "密钥已移除")
  ;(await wait(".provider-remove:enabled")).click()
  ;(await wait(".provider-confirm[open] .danger:enabled")).click()
  await wait(".provider-settings [role=status]", "服务商已移除")
  if (document.querySelector(".provider-profile")) return
  await step()
  await tool("MCP 服务")
  ;(await wait(".mcp-add:enabled")).click()
  const mcp = await wait(".mcp-create[open]")
  mcp.querySelector("input[type=text]").value = "HarborUI"
  mcp.querySelector("input[type=url]").value = modelURL + "/mcp"
  for (const input of mcp.querySelectorAll("input")) input.dispatchEvent(new Event("input"))
  ;(await wait(".mcp-create[open] .primary:enabled")).click()
  await wait(".mcp-settings [role=status]", "MCP 服务已添加")
  await step()
  const disabled = await wait(".mcp-runtime", "HarborUI")
  disabled.querySelector(".mcp-probe").click()
  ;(await wait(".mcp-confirm[open] .primary:enabled")).click()
  await step()
  ;(await wait(".mcp-result[open]", "harbor")).close()
  await step()
  ;(await wait(".mcp-enable:enabled")).click()
  ;(await wait(".mcp-confirm[open] .primary:enabled")).click()
  await wait(".mcp-settings [role=status]", "MCP 服务已启用")
  await wait(".mcp-runtime", "1 个工具")
  ;(await wait(".mcp-disable:enabled")).click()
  await wait(".mcp-settings [role=status]", "MCP 服务已停用")
  await wait(".mcp-runtime", "已停用")
  ;(await wait(".mcp-remove:enabled")).click()
  ;(await wait(".mcp-confirm[open] .danger:enabled")).click()
  await wait(".mcp-settings [role=status]", "MCP 服务已移除")
  if (document.querySelector(".mcp-server")) return
  await step()
  await tool("技能与预设")
  await wait(".agent-presets [data-preset=standard] h3", " · 默认")
  ;(await wait(".agent-presets [data-preset=minimal] .agent-preset-copy")).click()
  const author = await wait(".preset-author[open]")
  ;(await wait(".preset-author[open] .preset-preview:enabled")).click()
  const proposal = await wait(".preset-review pre", "dsh-preset-minimal-copy/package.json")
  if (!proposal.textContent.includes("dsh-preset-minimal-copy/cordis.patch.yml")) return
  if (!author.querySelector(".preset-send:enabled")) return
  ;(await wait(".preset-review button", "返回编辑")).click()
  if (author.querySelector(".preset-id").value !== "minimal-copy") return
  author.querySelector("header button").click()
  if (author.open) return
  ;(await wait(".agent-presets [data-preset=minimal] .agent-preset-set")).click()
  ;(await wait(".agent-preset-confirm[open] .primary")).click()
  await wait(".agent-presets [data-preset=minimal] h3", " · 默认")
  ;(await wait(".agent-presets-reset")).click()
  ;(await wait(".agent-preset-confirm[open] .primary")).click()
  await wait(".agent-presets [data-preset=standard] h3", " · 默认")
  if (document.querySelector(".agent-presets-reset")) return
  await step()
  await tool("主机运行参数")
  await wait('.tool-page button[aria-label="编辑 · 同时运行上限"]')
  const allowModels = await wait(".subagent-options input:enabled")
  if (allowModels.checked) return
  allowModels.click()
  await wait(".subagent-options", "选一个模型后生效")
  ;(await wait(".subagent-options input:checked")).click()
  await wait(".subagent-options input:enabled:not(:checked)")
  for (const setting of ["每步并行工具调用上限", "最大递归深度"]) {
    await step()
    const edit = '.tool-page button[aria-label="编辑 · ' + setting + '"]'
    const before = await wait(edit)
    before.click()
    const limit = await wait('dialog[open] input[type="number"]')
    const original = limit.value
    limit.value = original === "3" ? "4" : "3"
    limit.dispatchEvent(new Event("input"))
    ;(await wait("dialog[open] button:enabled", "保存修改")).click()
    while (before.isConnected) await new Promise((resolve) => setTimeout(resolve, 50))
    await wait(".tool-page [role=status]", "写入后已核对")
    const editLimit = await wait(edit)
    if (editLimit.parentElement.querySelector(".runtime-value").textContent !== limit.value) return
    editLimit.click()
    ;(await wait("dialog[open] button:not([hidden])", "恢复默认值")).click()
    while (editLimit.isConnected) await new Promise((resolve) => setTimeout(resolve, 50))
    if ((await wait(edit)).parentElement.querySelector(".runtime-value").textContent !== original) return
  }
  await step()
  await tool("伙伴小屋")
  const light = "dialog[open] .companion-light "
  ;(await wait(".tool-page button", "轻量对话")).click()
  const modelAPI = await wait(light + "details[open] select:enabled")
  modelAPI.value = "openai-completions"
  modelAPI.dispatchEvent(new Event("change"))
  for (const [selector, value] of [["input[type=url]", modelURL], ["input[type=text]", "cabin"]]) {
    const input = await wait(light + selector)
    input.value = value
    input.dispatchEvent(new Event("input"))
  }
  ;(await wait(light + "button:enabled", "保存设置")).click()
  await wait(light + "p.memory-text", "cabin")
  const message = await wait(light + "textarea:enabled")
  message.value = "Local message"
  message.dispatchEvent(new Event("input"))
  ;(await wait(light + "button:enabled", "发送")).click()
  const review = await wait('dialog[open][aria-label="确认发送"]', "Local message")
  if (!review.textContent.includes(modelURL)) return
  review.querySelector("button.primary").click()
  await wait(light + ".agent-log", "Cabin reply")
  await wait(light + "textarea:enabled")
  if (message.value) return
  message.closest("dialog").close()
  ;(await wait(".tool-page button", "轻量对话")).click()
  ;(await wait(light + ".agent-log", "Cabin reply")).closest("dialog").close()
  ;(await wait(".tool-page button", "伙伴对话")).click()
  const companionList = await wait("dialog[open]", "请直连支持完整伙伴预设的主机。")
  if (companionList.querySelector("button.primary")) return
  companionList.close()
  ;(await wait(".live2d button", "Live2D 舞台")).click()
  await wait(".live2d button", "导入素材包")
  ;(await wait(".live2d button", "收起")).click()
  ;(await wait(".tool-page button", "添加记忆")).click()
  ;(await wait(".memory-editor textarea")).value = "North Pier"
  ;(await wait(".memory-editor button.primary", "保存")).click()
  await wait(".memory-text", "North Pier")
  await step()
  const memoryQuery = await wait(".tool-page input[type=search]")
  memoryQuery.value = "elsewhere"
  memoryQuery.dispatchEvent(new Event("input"))
  ;(await wait(".tool-page button", "搜索")).click()
  await wait(".companion-status", "未找到相关记忆")
  ;(await wait(".tool-page button", "清除搜索")).click()
  await wait(".memory-text", "North Pier")
  ;(await wait(".tool-page button", "清空记忆")).click()
  ;(await wait("dialog[open] button.danger", "确定")).click()
  while (document.querySelector(".memory-text")) await new Promise((resolve) => setTimeout(resolve, 50))
  await wait(".tool-page button", "添加记忆")
  if (document.querySelector(".memory-text")) return
  await step()
  document.querySelector("button[data-id=workspaces]").click()
  await wait(".tool-page", "选择主机上的文件夹")
  await step()
  ;(await wait(".tool-page button", "添加文件夹")).click()
  const path = await wait("dialog input[type=text]")
  while (!path.value) await new Promise((resolve) => setTimeout(resolve, 50))
  path.value = await (await fetch("/test-workspace")).text()
  ;(await wait("dialog button.primary", "添加")).click()
  await wait(".tool-card button", "新对话")
  const project = await wait(".session-workspace:not([hidden])")
  while (!project.value) await new Promise((resolve) => setTimeout(resolve, 50))
  const chosenWorkspace = project.value
  if (!chosenWorkspace || !project.selectedOptions[0].text.includes(path.value)) return
  await step()
  ;(await wait(".tool-card button:enabled", "分组")).click()
  const groupName = await wait('dialog[open] input[aria-label="分组名称"]')
  groupName.value = "Harbor"
  groupName.dispatchEvent(new Event("input"))
  ;(await wait("dialog[open] button.primary:enabled", "新建分组")).click()
  await wait('.session-workspace optgroup[label="Harbor"] option:checked')
  ;(await wait(".tool-card button:enabled", "置顶")).click()
  await wait('.session-workspace optgroup[label="已置顶"] option:checked')
  const checkLayout = async state => {
    while ((await (await fetch("/test-workspace-layout", { method: "POST" })).text()) !== state)
      await new Promise(resolve => setTimeout(resolve, 50))
  }
  await checkLayout("pinned")
  ;(await wait(".tool-card button:enabled", "取消置顶")).click()
  await wait('.session-workspace optgroup[label="Harbor"] option:checked')
  if (project.value !== chosenWorkspace) return
  await checkLayout("grouped")
  await step()
  ;(await wait(".tool-page button", "添加文件夹")).click()
  const recentFolder = await wait("dialog[open] .tool-row button", path.value.slice(0, path.value.lastIndexOf("/")))
  recentFolder.closest("dialog").close()
  ;(await wait(".tool-card button", "新对话")).click()
  await step()
  ;(await wait(".session-row button[aria-current=true] + button")).click()
  const title = await wait(".session-form input")
  title.value = "WebView session"
  title.form.requestSubmit()
  await wait(".session-row", "WebView session")
  await step()
  document.querySelector("button[data-id=workspaces]").click()
  await wait(".tool-card button", "分组 · Harbor")
  const sessionAction = async label => {
    const session = await wait(".tool-page .tool-row button", "WebView session")
    const buttons = session.closest(".tool-row").querySelectorAll("button")
    Array.from(buttons).find(button => button.textContent === label).click()
  }
  await sessionAction("置顶")
  await wait(".session-list h3", "已置顶")
  await sessionAction("取消置顶")
  while (document.querySelector(".session-list h3")?.textContent === "已置顶")
    await new Promise((resolve) => setTimeout(resolve, 50))
  await sessionAction("归档")
  ;(await wait("dialog[open] button.danger", "确定")).click()
  ;(await wait(".tool-page summary", "已归档")).click()
  if (document.querySelector(".session-list").textContent.includes("WebView session")) return
  await step()
  ;(await wait(".tool-page details[open] button", "取消归档")).click()
  ;(await wait(".session-row button", "WebView session")).click()
  await step()
  ;(await wait(".timeline-dock:not([hidden])")).click()
  ;(await wait(".timeline-sheet[open] button:enabled", "导入任务树")).click()
  const plan = JSON.stringify({
    format: "dsh-timeline-tree",
    version: 1,
    title: "UI Plan",
    tasks: [{ id: "a", title: "Inspect window" }],
  })
  const checkpoint = new DataTransfer()
  checkpoint.items.add(new File([plan], "test.timeline.json", { type: "application/json" }))
  const choosePlan = await wait('dialog[open] input[type=file]')
  choosePlan.files = checkpoint.files
  choosePlan.dispatchEvent(new Event("change"))
  await wait(".timeline-review strong", "UI Plan")
  ;(await wait("dialog[open] button:enabled", "确认导入")).click()
  await wait(".timeline-sheet[open] .timeline-task", "Inspect window")
  document.querySelector(".timeline-sheet[open]").close()
  await step()
  await tool("技能与预设")
  const projectSession = await wait('.tool-page select[aria-label="选择会话"] option', "WebView session")
  await step()
  const projectChoices = projectSession.parentElement
  if (projectChoices.value !== projectSession.value) {
    projectChoices.value = projectSession.value
    projectChoices.dispatchEvent(new Event("change"))
  }
  ;(await wait('button[aria-label="/project-guide · 详情"]')).click()
  await step()
  const skill = await wait("dialog[open]", "Local skill fixture")
  if (skill.textContent.includes("Private skill contents.")) return
  ;(await wait("dialog[open] button:enabled", "在对话里用")).click()
  await step()
  const ask = await wait('.chat:not([hidden]) .composer textarea[aria-autocomplete="list"]')
  await step()
  while (ask.value.trim() !== "/project-guide") await new Promise((resolve) => setTimeout(resolve, 50))
  if (document.querySelector(".history").textContent.includes("/project-guide")) return
  await step()
  const typeDraft = async text => {
    while (document.hidden || ask.readOnly || !ask.hasAttribute("aria-autocomplete"))
      await new Promise(resolve => setTimeout(resolve, 50))
    ask.focus()
    ask.value = text
    ask.setSelectionRange(text.length, text.length)
    ask.dispatchEvent(new Event("input", { bubbles: true }))
  }
  await typeDraft("@webv")
  await wait(".references:not([hidden])")
  await step()
  ;(await wait(".references [role=option]", "webview.txt")).click()
  if (ask.value.trim() !== "@webview.txt") return
  await step()
  await typeDraft("/pl")
  ;(await wait(".slash:not([hidden]) [role=option] code", "/plan")).closest("button").click()
  if (ask.value.trim() !== "/plan") return
  const runPlan = async outcome => {
    const send = ask.form.querySelector("button[type=submit]")
    while (document.hidden || send.disabled) await new Promise(resolve => setTimeout(resolve, 50))
    send.click()
    // The RPC can create a provisional row before command/run. Wait for
    // the sequenced row and for the composer to finish the same submission.
    await wait(".chat:not([hidden]) .history .command[data-seq]:not(.failed)", outcome)
    while (ask.readOnly || ask.value) await new Promise(resolve => setTimeout(resolve, 50))
  }
  await runPlan("Plan mode on.")
  await typeDraft("/plan off")
  await runPlan("Plan mode off.")
  const commands = ask.closest(".chat").querySelectorAll(".history .command")
  if (commands.length !== 2 || commands[0].querySelector("code").textContent !== "/plan" ||
      commands[1].querySelector("code").textContent !== "/plan off") return
  await step()
  const files = new DataTransfer()
  const png = Uint8Array.from(
    atob(
      "iVBORw0KGgoAAAANSUhEUgAAAAQAAAAECAYAAACp8Z5+AAAAEklEQVR4nGPwTt/yHxkzkC4AAAPnJlH/osXzAAAAAElFTkSuQmCC",
    ),
    (c) => c.charCodeAt(0),
  )
  files.items.add(new File([png], "dot.png", { type: "image/png" }))
  files.items.add(new File(["attachment content"], "brief.txt", { type: "text/plain" }))
  const picker = await wait(".composer input[type=file]")
  picker.files = files.files
  picker.dispatchEvent(new Event("change"))
  await wait(".previews img")
  await wait(".file-preview", "brief.txt")
  await step()
  ask.value = "消息预览测试"
  ask.dispatchEvent(new Event("input"))
  await wait(".composer button[type=submit]:not(:disabled)")
  const activity = ask.closest(".chat").querySelector(".chat-status")
  let animatedTail = false
  const watchStatus = new MutationObserver(() => {
    const sprite = activity.querySelector(".run-tail i")
    if (!sprite?.getClientRects().length) return
    const frame = getComputedStyle(sprite, "::before")
    animatedTail ||= frame.maskImage.startsWith("url(") && parseFloat(frame.width) >= 25
  })
  watchStatus.observe(activity, { childList: true, subtree: true })
  ask.form.requestSubmit()
  await wait(".message-attachment", "brief.txt")
  await step()
  ;(await wait("button.message-attachment", "dot.png")).click()
  const image = await wait("dialog[open] .attachment-zoom img")
  await image.decode()
  if (image.naturalWidth !== 4 || image.naturalHeight !== 4) return
  image.closest("dialog").close()
  await step()
  const weather = await wait(".history .dsh-plugin-view", "东京 · 今天")
  if (!weather.getClientRects().length || !weather.querySelector(".dsh-ui-metric") || !weather.textContent.includes("14°")) return
  await step()
  ;(await wait(".artifact-card .artifact-file", "webview.txt")).click()
  const reviewFile = await wait(".artifact-review[open]")
  if (reviewFile.querySelector(".artifact-stage pre")) return
  ;(await wait(".artifact-review[open] .artifact-preview")).click()
  await wait(".artifact-review[open] .artifact-stage pre", "native file read")
  reviewFile.close()
  const footnote = await wait('.history .turn-footnote[aria-haspopup="dialog"]')
  watchStatus.disconnect()
  if (!animatedTail || activity.querySelector(".run-tail")) return
  if (!footnote.getClientRects().length || !footnote.getAttribute("aria-label").includes("本轮轨迹")) return
  footnote.click()
  const trace = await wait(".turn-trace[open]", "用时")
  if (!trace.querySelector(".turn-steps li") || trace.textContent.includes("消息预览测试")) return
  trace.close()
  await step()
  const displayed = await wait(".history .dsh-plugin-view", "东京 · 今天")
  if ((await (await fetch("/test-hide-footer", { method: "POST" })).text()) !== "ok") return
  while (document.querySelector(".history .turn-footnote")) await new Promise((resolve) => setTimeout(resolve, 50))
  const quick = await wait(".chat-quick-actions button", "核对")
  if (!quick.getClientRects().length || document.querySelectorAll(".chat-quick-actions button").length !== 1) return
  quick.click()
  if (ask.value.trim() !== "请核对草稿") return
  await step()
  if ((await (await fetch("/test-restore-footer", { method: "POST" })).text()) !== "ok") return
  await wait(".history .turn-footnote")
  if (!displayed.isConnected || quick.isConnected || ask.value.trim() !== "请核对草稿") return
  ask.value = ""
  ask.dispatchEvent(new Event("input"))
  await step()
  ;(await wait(".composer .usage-trigger:not([hidden])")).click()
  const usage = await wait(".usage-dialog[open]", "累计输入")
  await wait(".usage-dialog[open] dt", "对话轮数")
  if (!usage.textContent.includes("累计输出")) return
  usage.close()
  await step()
  ;(await wait(".app-header .session-panels-button:not([hidden])")).click()
  const tabs = await wait(".native-panel[open]", "当前对话的插件面板")
  const sessionUsage = await wait(".native-panel[open] .tool-card", "dsh-go-example-usage")
  sessionUsage.querySelector("button").click()
  const sessionPanel = (await wait(".native-panel[open] .dsh-ui-metric", "本对话")).closest("dialog")
  if (sessionPanel.querySelector(".native-panel-copy")) return
  sessionPanel.querySelector(".tool-row button").click()
  await wait(".native-panel[open] .dsh-ui-metric", "本对话")
  await wait(".native-panel[open] .dsh-ui-chart", "tokens")
  sessionPanel.close()
  tabs.close()
  await step()
  ;(await wait('button[aria-label="导出对话"]:not([hidden])')).click()
  const format = await wait(".export-dialog[open] select")
  format.value = "hosted"
  format.dispatchEvent(new Event("change"))
  const confirm = await wait(".export-dialog .actions button.primary")
  if (!confirm.disabled) return
  ;(await wait(".export-dialog .actions input")).click()
  confirm.click()
  const sharing = await wait(".hosted-dialog[open]", "加密并上传")
  if (!sharing.textContent.includes("不含附件内容") || sharing.querySelector("select").value !== "30d") return
  ;(await wait(".hosted-dialog button", "取消")).click()
  if (!confirm.disabled) return
  format.closest("dialog").close()
  await step()
  const query = await wait(".session-search input")
  query.value = "预览"
  query.dispatchEvent(new Event("input"))
  await wait(".session-summary small", "消息预览测试")
  query.value = ""
  query.dispatchEvent(new Event("input"))
  await step()
  ;(await wait(".session-row button[aria-current=true] + button")).click()
  ;(await wait("dialog[open] .session-folder-move")).click()
  ;(await wait(".session-folder-editor .folder-new")).click()
  const folderName = await wait(".session-folder-editor form input[type=text]")
  folderName.value = "WebView folder"
  folderName.dispatchEvent(new Event("input"))
  folderName.form.requestSubmit()
  await wait(".session-row.filed", "WebView session")
  ;(await wait(".session-row.filed button[aria-current=true] + button")).click()
  ;(await wait("dialog[open] .session-pin", "置顶")).click()
  await wait('.session-row.filed button[aria-label^="置顶 · "]', "WebView session")
  ;(await wait(".session-folder-manage:not([hidden])")).click()
  ;(await wait(".folder-bulk")).click()
  ;(await wait(".folder-selection .folder-checks label", "WebView session")).click()
  const unpin = await wait(".folder-selection .session-pin:enabled", "取消置顶")
  unpin.click()
  await wait('.session-row.filed button[aria-current=true]:not([aria-label^="置顶 · "])', "WebView session")
  while (unpin.closest("dialog")?.open) await new Promise((resolve) => setTimeout(resolve, 50))
  ;(await wait(".session-folder-manage:not([hidden])")).click()
  ;(await wait(".session-sort input[value=created]")).click()
  ;(await wait(".folder-bulk")).click()
  ;(await wait(".folder-selection .folder-checks label", "WebView session")).click()
  ;(await wait(".folder-selection .primary:enabled")).click()
  ;(await wait("dialog[open] .folder-remove")).click()
  await wait(".session-row:not(.filed)", "WebView session")
  ;(await wait(".folder-moved button", "撤销")).click()
  await wait(".session-row.filed", "WebView session")
  ;(await wait(".session-row.filed button[aria-current=true] + button")).click()
  ;(await wait("dialog[open] .session-archive:enabled", "归档并停止运行中的任务")).click()
  const undoArchive = await wait(".session-archive-undo button", "撤销")
  if (document.querySelector(".session-row.filed button[aria-current=true]")) return
  undoArchive.click()
  await wait(".session-row.filed button[aria-current=true]", "WebView session")
  await wait("button.message-attachment", "dot.png")
  if (document.querySelector(".session-archive-undo")) return
  document.querySelector("button[data-id=workspaces]").click()
  await wait(".tool-page .tool-row button", "WebView session")
  ;(await wait(".tool-page .tool-row button", "归档")).click()
  ;(await wait("dialog[open] button.danger", "确定")).click()
  await wait(".tool-page summary", "已归档")
  await step()
  ;(await wait(".session-archived-filter:not([hidden])")).click()
  ;(await wait(".session-row button", "WebView session")).click()
  await step()
  ;(await wait("dialog[open] button.primary", "恢复并打开")).click()
  await wait(".session-row.filed button[aria-current=true]", "WebView session")
  ;(await wait(".session-folder-toggle", "WebView folder")).click()
  await wait(".session-folder-toggle[aria-expanded=false]")
  if (document.querySelector(".session-row.filed")) return
  await wait("button.message-attachment", "dot.png")
  await step()
  ask.value = "本机未发送的文字"
  ask.dispatchEvent(new Event("input"))
  const seen = async () => (await (await fetch("/test-session-seen", { method: "POST" })).text()) === "ok"
  if (!(await seen())) return
  ;(await wait(".host-picker")).click()
  ;(await wait("dialog[open] button.danger", "断开连接")).click()
  const link = await wait(".connect-link input")
  link.value = await (await fetch("/test-login")).text()
  link.form.requestSubmit()
  ;(await wait(".session-folder-toggle[aria-expanded=false]", "WebView folder")).click()
  await wait(".session-row.filed button", "WebView session")
  ;(await wait(".session-folder-manage:not([hidden])")).click()
  if (!document.querySelector(".session-sort input[value=created]:checked")) return
  ;(await wait(".session-sort input[value=activity]")).click()
  document.querySelector("dialog.session-folder-editor[open]").close()
  if (project.hidden || project.value !== chosenWorkspace) return
  // Inspect storage before opening the restored chat could mark it seen again.
  if (!(await seen())) return
  ;(await wait(".session-row button", "WebView session")).click()
  await wait("button.message-attachment", "dot.png")
  await wait(".message-attachment", "brief.txt")
  if (document.querySelectorAll(".history .command").length !== 2) return
  while (ask.value !== "本机未发送的文字") await new Promise((resolve) => setTimeout(resolve, 50))
  if (document.querySelector(".previews img")) return
  await step()
  const sendText = async (text) => {
    ask.value = text
    ask.dispatchEvent(new Event("input"))
    await wait(".composer button[type=submit]:enabled")
    ask.form.requestSubmit()
    const message = await wait(".history .message.user", text)
    while (ask.readOnly || ask.value) await new Promise((resolve) => setTimeout(resolve, 50))
    return message
  }
  const quotedMessage = await wait(".history .message.user", "消息预览测试")
  await tool("对话字号")
  const size = await wait(".chat-size-dialog[open] input")
  size.value = "18.5"
  size.dispatchEvent(new Event("input"))
  if (getComputedStyle(await wait(".chat-size-preview")).fontSize !== "18.5px") return
  ;(await wait(".chat-size-dialog .primary:enabled")).click()
  if (getComputedStyle(quotedMessage).fontSize !== "18.5px" || ask.value !== "本机未发送的文字") return
  await tool("对话字号")
  if ((await wait(".chat-size-dialog[open] input")).value !== "18.5") return
  ;(await wait(".chat-size-dialog button", "恢复默认")).click()
  ;(await wait(".chat-size-dialog .primary:enabled")).click()
  if (getComputedStyle(quotedMessage).fontSize !== "16px") return
  quotedMessage.querySelector(".quote-message").click()
  await wait(".composer .quote-chip", "消息预览测试")
  const initial = await sendText("版本切换前")
  if (initial.querySelector(".quote-line")?.textContent !== "消息预览测试") return
  initial.querySelector(".edit-prompt").click()
  while (ask.value !== "版本切换前") await new Promise((resolve) => setTimeout(resolve, 50))
  ;(await wait(".composer .quote-chip .icon-button")).click()
  const edited = await sendText("版本切换后")
  if (edited.querySelector(".quote-line")) return
  const version = (number) => wait(".history .message.user .reply-versions", number)
  ;(await version("2/2")).querySelector("button:first-child").click()
  ;(await version("1/2")).querySelector("button:last-child").click()
  await version("2/2")
  if (document.querySelector(".history").textContent.includes("版本切换前")) return
  document.querySelector(".reply-versions button:first-child").click()
  await version("1/2")
  await wait(".session-row button[aria-current=true]", "WebView session")
  if (document.querySelector(".history").textContent.includes("版本切换后")) return
  await step()
  await tool("会话文件")
  const option = await wait(".tool-page select option", "WebView session")
  option.parentElement.value = option.value
  option.parentElement.dispatchEvent(new Event("change"))
  await wait(".file-row", "webview.txt")
  const filename = await wait('.tool-page input[role="searchbox"]')
  filename.value = "webview"
  filename.dispatchEvent(new Event("input"))
  ;(await wait(".file-row", "webview.txt")).click()
  await wait(".tool-page pre", "native file read")
  await step()
  await wait(".tool-page", "实时更新")
  await fetch("/test-file-change", { method: "POST" })
  await wait(".tool-page pre", "updated by native Host")
  await step()
  await tool("插件")
  const plugins = await wait('.tool-page select[aria-label="插件类型"]')
  plugins.value = "cordis"
  plugins.dispatchEvent(new Event("change"))
  const running = await wait(".tool-page .tool-list:not([inert]) > .tool-card", "WebView session")
  if (!running.textContent.includes("2 个版本")) return
  const pluginOwner = running.querySelector("small").textContent
  running.querySelector("button:enabled").click()
  await wait("dialog[open]", "保留全部版本")
  ;(await wait("dialog[open] button.danger:enabled", "停止")).click()
  await wait(".tool-page [role=status]", "已停止")
  await step()
  const stopped = await wait(".tool-page .tool-list:not([inert]) > .tool-card", pluginOwner)
  if (!stopped.querySelector("button:disabled") || !stopped.textContent.includes("2 个版本")) return
  stopped.querySelector(".danger:enabled").click()
  await step()
  await wait("dialog[open]", "删除全部版本")
  ;(await wait("dialog[open] button.danger:enabled", "移除")).click()
  await step()
  await wait(".tool-page [role=status]", "已移除")
  if (document.querySelector(".tool-page .tool-list").textContent.includes(pluginOwner)) return
  await step()
  plugins.value = "panels"
  plugins.dispatchEvent(new Event("change"))
  const panel = await wait(".tool-page .tool-card", "dsh-go-example-usage")
  panel.querySelector("button").click()
  const usagePanel = await wait(".native-panel[open]")
  await wait(".native-panel .dsh-ui-metric", "今日")
  await wait(".native-panel .dsh-ui-chart", "tokens")
  ;(await wait(".native-panel button:enabled", "刷新")).click()
  await wait(".native-panel .dsh-ui-metric", "缓存命中")
  if (usagePanel.querySelector(".native-panel-copy")) return
  usagePanel.close()
  await step()
  await tool("插件市场")
  ;(await wait("dialog[open] button.primary", "我已阅读，进入市场")).click()
  const marketSearch = await wait('.tool-page input[aria-label="搜索插件"]')
  marketSearch.value = "ccch1mneyyy dsh-media"
  marketSearch.dispatchEvent(new Event("input"))
  const mediaPackage = "@ccch1mneyyy/dsh-media"
  ;(await wait(".market-entry", mediaPackage)).click()
  const listing = await wait(".market-details[open]", "锁定版本")
  if (!listing.querySelector("code").textContent.startsWith(mediaPackage + "@")) return
  listing.close()
  await step()
  ;(await wait(".market-archive summary")).click()
  ;(await wait(".market-archive button:enabled")).click()
  const archiveInfo = await wait(".market-archive [role=status]", "dsh-go-example-usage@")
  if (!archiveInfo.textContent.includes("根清单未声明安装脚本。") || !archiveInfo.textContent.includes("尚未核对主机。")) return
  await step()
  ;(await wait(".tool-page button:enabled", "核对主机版本")).click()
  await wait(".tool-page [role=status]", "最近核对的主机")
  ;(await wait(".market-entry", mediaPackage)).click()
  ;(await wait(".market-details[open]", "当前主机")).close()
  await step()
  ;(await wait(".session-folder-heading .session-folder-start")).click()
  const destination = await wait(".is-new .new-chat-folder:not([hidden]) select")
  if (destination.selectedOptions[0]?.text !== "WebView folder" || project.value !== chosenWorkspace) return
  await sendText("从会话文件夹发起的第一条消息")
  await wait(".session-row.filed button[aria-current=true]")
  if (destination.value || project.value !== chosenWorkspace) return
  await step()
  project.value = ""
  project.dispatchEvent(new Event("change"))
  ;(await wait(".session-folder-heading .session-folder-start")).click()
  const directoryHint = await wait(".is-new .directory input:enabled")
  while (!directoryHint.placeholder.includes(path.value)) await new Promise(resolve => setTimeout(resolve, 50))
  if (directoryHint.value || project.value) return
  await sendText("沿用最近的工作区")
  project.value = chosenWorkspace
  project.dispatchEvent(new Event("change"))
  await wait(".session-row.filed button[aria-current=true]")
  if (project.value !== chosenWorkspace) return
  const login = await (await fetch("/test-cloud")).json()
  if (login) {
    await step()
    await tool("云端主机")
    ;(await wait(".tool-page input[type=url]")).value = login.server
    ;(await wait(".tool-page input[type=text]")).value = "Test device"
    ;(await wait(".tool-page input[type=email]")).value = "user@example.test"
    ;(await wait(".tool-page input[type=password]")).value = login.password
    ;(await wait(".tool-page button.primary", "登录")).click()
    await wait(".tool-card", "Fixture")
    await step()
    ;(await wait(".tool-card button.primary", "连接")).click()
    ;(await wait("dialog button.primary", "信任并连接")).click()
    await wait(".host-picker", "Fixture")
    await wait(".session-row", "WebView session")
    await step()
    await tool("对话备份")
    await wait(".tool-page", "此主机未提供会话备份")
    await step()
    await tool("云端主机")
    ;(await wait(".tool-card button", "退出登录")).click()
    ;(await wait("dialog button", "确定")).click()
    await wait(".connect-link input")
  }
  window.webkit.messageHandlers.external.postMessage("dsh-webview-test-passed")
})()
