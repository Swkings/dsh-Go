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
  inputLine.value = "Check signals"
  ;(await wait(".tool-page button:enabled", "只发台词")).click()
  await wait(".tavern-bubble.mine", "Check signals")
  ;(await wait(".tavern-scripts-open:enabled")).click()
  ;(await wait('[data-source="preset"] .tavern-script-sent')).click()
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
