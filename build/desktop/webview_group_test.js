async function webviewGroup({ wait, step, actors, inputLine, modelURL }) {
  const leader = await wait(actors + " option", "Lighthouse")
  leader.parentElement.value = leader.value
  leader.parentElement.dispatchEvent(new Event("change"))
  ;(await wait(".tavern-library button:enabled", "新建群聊")).click()
  ;(await wait(".tavern-group input[type=text]")).value = "Signal watch"
  ;(await wait(".tavern-group select")).value = "listOrder"
  const partner = await wait('.tavern-group select[aria-label="选择角色"] option', "Pier guide")
  partner.parentElement.value = partner.value
  ;(await wait(".tavern-group button", "添加成员")).click()
  ;(await wait(".tavern-group button.primary", "新建群聊")).click()
  await wait(".tavern-library:enabled option:checked", "群聊 · Signal watch")
  ;(await wait(".tool-page button:enabled", "预设与人设")).click()
  ;(await wait(".tavern-prompts button:enabled", "导入预设")).click()
  await wait('.tavern-prompts select[aria-label="酒馆预设"] option:checked', "Watch relay")
  ;(await wait(".tavern-prompts button.primary", "保存")).click()
  await wait("body:not(:has(dialog[open])) .tavern-channel")
  ;(await wait(".tavern-channel input[type=url]")).value = modelURL + "/relay"
  ;(await wait(".tavern-channel input[placeholder=模型名称]")).value = "keeper"
  ;(await wait(".tavern-helper input[type=url]")).value = modelURL + "/relay"
  ;(await wait(".tavern-helper input[aria-label=辅助模型名称]")).value = "guide"
  if (!(await shareGroupSignal(wait, inputLine))) return false
  await step()
  const relay = await wait('[data-source="preset"] .tavern-script-entry', "Watch relay")
  relay.querySelector(".tavern-script-sent").click()
  await wait(".tavern-script-source", "MESSAGE_RECEIVED")
  if (document.hidden || document.querySelector(".tavern-script-result")) return false
  ;(await wait(".tavern-listener-keep")).click()
  const autoRelay = await wait(".tavern-listener-auto")
  if (autoRelay.checked) return false
  autoRelay.click()
  ;(await wait(".tavern-script-confirm:enabled", "允许并开启自动监听")).click()
  ;(await wait(".tavern-script-echo", "cue-1")).closest("dialog").close()
  await wait(".tavern-listener:not([hidden])", "自动监听中")
  await step()

  // Intermediate script output may feed the next speaker but must not surface as a preview or notice.
  let exposed = false
  const exposure = new MutationObserver(records => {
    for (const record of records) {
      if (record.type === "characterData" && record.target.data.includes("Lighthouse-3")) exposed = true
      if ([...record.addedNodes].some(node => node.textContent?.includes("Lighthouse-3"))) exposed = true
    }
  })
  exposure.observe(document.body, { childList: true, characterData: true, subtree: true })
  inputLine.value = "Stand by"
  ;(await wait(".tool-page button.primary:enabled", "发送")).click()
  await wait(".tavern-bubble .markdown", "Lamp lit")
  await wait(".tavern-bubble .markdown", "Dock ready")
  ;(await wait(".tavern-listener-result:not([hidden])")).click()
  const finalRelay = await wait(".tavern-script-echo", "Pier guide-4")
  exposure.disconnect()
  if (exposed || document.body.textContent.includes("Lighthouse-3") || inputLine.value) return false
  finalRelay.closest("dialog").close()
  ;(await wait(".tavern-listener-stop")).click()
  await wait(".tavern-listener[hidden]")
  await step()
  return true
}

async function shareGroupSignal(wait, inputLine) {
  async function review(line, draft) {
    if (inputLine.value !== line) return false
    ;(await wait(".tool-page button:enabled", "只发台词")).click()
    await wait(".tavern-bubble.mine", line)
    if (draft) inputLine.value = draft
    ;(await wait(".tavern-scripts-open:enabled")).click()
    // Select in reverse to distinguish catalogue order from click order.
    for (const name of ["Beacon", "Lookout"]) {
      const entry = await wait('[data-source="preset"] .tavern-script-entry', name)
      const choice = entry.querySelector(".tavern-script-select")
      if (choice.checked) return false
      choice.click()
    }
    if (document.querySelector(".tavern-script-group-resume, .tavern-listener:not([hidden])")) return false
    ;(await wait(".tavern-script-group-review:enabled")).click()
    await wait(".tavern-script-reply", line)
    const share = await wait(".tavern-listener-share-events")
    return share.disabled && share.closest("label").hidden &&
      !document.querySelector(".tavern-script-review input:checked")
  }

  inputLine.value = "Check"
  if (!(await review("Check", "Keep this draft"))) return false
  const cooperate = await wait(".tavern-listener-cooperate")
  const share = await wait(".tavern-listener-share-events")
  const keep = await wait(".tavern-listener-keep")
  const automatic = await wait(".tavern-listener-auto")
  keep.click()
  automatic.click()
  if (!automatic.checked) return false
  cooperate.click()
  if (!keep.disabled || keep.checked || automatic.checked || share.disabled || share.checked ||
      share.closest("label").hidden) return false
  share.click()
  cooperate.click()
  cooperate.click()
  if (share.checked || document.querySelector(".tavern-script-result")) return false
  share.click()
  ;(await wait(".tavern-script-confirm:enabled", "允许本次协同并共享自定义事件")).click()
  const echo = await wait(".tavern-script-echo", "Check / Check:early:late")
  const proposal = await wait(".tavern-script-input", "Check signals")
  const results = document.querySelectorAll(".tavern-script-result")
  if (results.length !== 2 || !results[0].textContent.includes("Lookout") || !results[0].contains(echo) ||
      !results[1].textContent.includes("Beacon") || !results[1].contains(proposal) ||
      inputLine.value !== "Keep this draft") return false
  results[1].querySelector(".tavern-script-apply").click()

  // No grant survives the first receipt. Leave this one for the original relay.
  if (!(await review("Check signals"))) return false
  ;(await wait(".tavern-script-review button", "取消")).click()
  return true
}
