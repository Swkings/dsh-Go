const assert = require("node:assert/strict")
const fs = require("node:fs")
const path = require("node:path")
const { test } = require("node:test")
const addon = require(process.argv[2])
const launch = fs.readFileSync(0, "utf8")

const bindings = fs.readFileSync(
  path.join(__dirname, "../../frontend/bindings/github.com/Swkings/dsh-Go/internal/desktop/service.ts"),
  "utf8",
)
const ids = new Map(
  Array.from(bindings.matchAll(/export function (\w+)\([^\n]*\n\s*return \$Call\.ByID\((\d+)/g),
    ([, name, id]) => [name, Number(id)]),
)

function open(t, ...native) {
  return page(t, listener => addon.open(listener, ...native))
}

function page(t, create) {
  const pending = new Map()
  const events = new Map()
  let index = 0
  const channel = create(raw => {
    const reply = JSON.parse(raw)
    if (reply.event) {
      const recipient = events.get(reply.event)
      if (recipient && (!recipient.type || recipient.type === reply.data.type)) {
        recipient.resolve(reply.data)
        events.delete(reply.event)
      }
      return
    }
    assert.ok(pending.has(reply.id))
    pending.get(reply.id)(reply)
    pending.delete(reply.id)
  })
  t.after(() => channel.close())
  return {
    channel,
    event: (name, type) => new Promise(resolve => events.set(name, {type, resolve})),
    call: async (name, ...args) => {
      const id = "视图-" + ++index
      assert.ok(ids.has(name), "missing binding for " + name)
      const reply = await new Promise(resolve => {
        pending.set(id, resolve)
        assert.ok(channel.send(JSON.stringify({id, method: ids.get(name), args})))
      })
      if (reply.error) throw new Error(reply.error)
      return reply.result
    },
  }
}

async function drafts(t) {
  const {secretsFixture} = await import("../../runtime/tests/ohos/secrets-fixture.mjs")
  const {stripTypeScriptTypes} = require("node:module")
  const fixture = await secretsFixture(t, {}, (filesDir, api) => {
    const file = path.resolve(__dirname, "../../app/ohos/entry/src/main/ets/plugins/SecretVault.ets")
    const source = stripTypeScriptTypes(fs.readFileSync(file, "utf8")).replace(/^import .*$/gm, "").replace(/^export /gm, "")
    return require("node:vm").runInNewContext(source + "\nnew SecretVault(filesDir)", {
      filesDir, fs: api["@ohos.file.fs"].default, util: api["@ohos.util"].default, hilog: api["@ohos.hilog"].default,
      ...api["@kit.UniversalKeystoreKit"], ...api["@kit.CryptoArchitectureKit"], Uint8Array, ArrayBuffer,
    }, {filename: file})
  })
  const vault = fixture.vault
  const text = fs.readFileSync(path.join(__dirname, "app/entry/src/main/ets/DraftChannel.ets"), "utf8")
  const source = stripTypeScriptTypes(text)
  const {DraftChannel} = await import("data:text/javascript;base64," + Buffer.from(source).toString("base64"))
  const document = (engine = null, picker = undefined, recorder = undefined, widget = undefined) =>
    page(t, listener => new DraftChannel(vault,
      (receive, hasEngine) => addon.open(listener, receive, hasEngine), engine, picker, recorder, widget))
  return {fixture, vault, DraftChannel, document}
}

function preferences(read) {
  const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "preferences-"))
  return {
    cacheDir,
    async select(raw, current) {
      const {dir, kind} = JSON.parse(raw)
      assert.ok(current())
      assert.equal(kind, "preferences")
      assert.match(dir, /^dsh-import-\d+$/)
      const picked = read()
      if (!picked) return {name: "", error: ""}
      fs.writeFileSync(path.join(cacheDir, dir, "input"), picked, {flag: "wx"})
      return {name: "settings.json", error: ""}
    },
  }
}

const target = launch.startsWith("{") ? JSON.parse(launch) : null
if (target?.cloud) {
  require("./cloud.test.cjs")(drafts, target)
} else if (target?.ssh) {
  test("a verified SSH key survives reload and rejects a changed host before password auth", {timeout: 20000}, async t => {
    const {ssh, fingerprint} = target
    const {document, vault} = await drafts(t)
    const [host, port] = ssh.split(":")
    const rows = [{id: "old", name: "Desk", host, port: Number(port), user: "test",
      password: "ignored", fingerprint, command: "ignored"}]
    const picker = preferences(() =>
      `<map><string name="flutter.remote_ssh_hosts">${JSON.stringify(rows)}</string></map>`)
    const initial = document(null, picker)
    assert.deepEqual(await initial.call("PreviewSSHProfiles"), [
      {name: "Desk", address: ssh, user: "test", fingerprint: ""},
    ])
    assert.deepEqual(fs.readdirSync(picker.cacheDir), [])
    assert.equal(await vault.read("wails.ssh-profiles-v1", () => {}), null)
    const connect = web => web.call("ConnectSSH", target.launch, ssh, "test", "once")
    await assert.rejects(connect(initial), /ssh\/verify-host/)
    assert.equal(await initial.call("PendingSSHKey", ssh, "other"), "")
    assert.equal(await initial.call("PendingSSHKey", ssh, "test"), fingerprint)
    await initial.call("SaveSSHProfile", "verified", ssh, "test", fingerprint)
    initial.channel.close()
    const next = document()
    const record = await vault.read("wails.ssh-profiles-v1", () => {})
    assert.ok(!record.includes("once") && !record.includes("token="))
    await connect(next)
    assert.ok(Array.isArray(await next.call("Sessions")))
    await next.call("Disconnect")
    await assert.rejects(connect(next), /ssh\/unknown-or-changed-host/)
    assert.equal(await next.call("PendingSSHKey", ssh, "test"), "")
  })
} else if (target?.link) {
  const {remember} = target

  // Break just the authenticated socket. The same saved address and the
  // production Agent Host must still be available for a new handshake.
  async function interruptiblePair(t, link) {
    const net = require("node:net")
    const url = new URL(link)
    const address = /^127\.0\.0\.1:(\d+)(?:,|$)/.exec(url.searchParams.get("a"))
    assert.ok(address, "expected a loopback gateway")
    let socket
    const proxy = net.createServer(client => {
      socket = client
      const upstream = net.createConnection(Number(address[1]), "127.0.0.1")
      const close = () => { client.destroy(); upstream.destroy() }
      client.on("close", close).on("error", close)
      upstream.on("close", close).on("error", close)
      client.pipe(upstream).pipe(client)
    })
    await new Promise((resolve, reject) => {
      proxy.once("error", reject)
      proxy.listen(0, "127.0.0.1", resolve)
    })
    t.after(() => { socket?.destroy(); proxy.close() })
    url.searchParams.set("a", "127.0.0.1:" + proxy.address().port)
    return {link: url.toString(), cut: () => socket.destroy()}
  }

  test("loopback Noise pairing reaches DSH and scopes Agent and Hive to one document", {timeout: 30000}, async t => {
    const {document, fixture, vault} = await drafts(t)
    const route = remember ? await interruptiblePair(t, target.link) : target
    const {link} = route
    const peer = new URL(link).searchParams.get("k")
    const fp = require("node:crypto").createHash("sha256").update(Buffer.from(peer, "base64url")).digest("hex")
    const picker = preferences(() => JSON.stringify({"flutter.paired_computers": JSON.stringify([
      {name: "Desk", key: peer, addresses: ["ignored"], relayToken: "ignored"},
    ])}))
    const web = document(null, picker)
    assert.deepEqual(await web.call("PreviewLegacyComputers"), [{name: "Desk", fingerprint: fp}])
    assert.deepEqual(fs.readdirSync(picker.cacheDir), [])
    assert.equal(fs.existsSync(fixture.vaultPath), false)
    const match = pin => web.call("ConnectLegacyPair", link, "ArkWeb", "", remember, pin)
    await assert.rejects(match(fp.slice(0, -1) + "x"), /gateway\/computer-changed/)
    // A storage failure must not consume a single-use code. Guests still work
    // without consulting the native vault.
    fixture.change({keyQueryError: 12000005})
    await assert.rejects(web.call("ConnectPair", link, "ArkWeb", "", true), /vault\/unavailable/)
    if (remember) fixture.change({keyQueryError: undefined})
    const connected = remember ? await match(fp) : await web.call("ConnectPair", link, "ArkWeb", "", false)
    assert.equal(connected.dsh, true)
    assert.deepEqual(Object.keys(connected).sort(), remember ? ["dsh", "name", "pairTarget"] : ["dsh", "name"])
    assert.ok(Array.isArray(await web.call("Sessions")))
    const scope = (await web.call("LoadDrafts")).scope
    assert.equal(Boolean(scope), remember)
    const {id} = await web.call("Agent", "paired-info", {})
    const remote = (op, args) => web.call("Agent", "paired", {id, op, args})
    await assert.rejects(remote("host-update", {}), /gateway\/unsupported-operation/)
    const inventory = await remote("list", {mode: "fast"})
    assert.ok(Array.isArray(inventory.backends))
    const hive = web.event("agent")
    await remote("hive-watch", {watch: "observer"})
    const event = await hive
    assert.ok(event.paired === id && event.data.op === "hive" && event.data.watch === "observer")
    await remote("hive-stop", {watch: "observer"})
    await assert.rejects(web.call("WatchPair"), /ohos\/unsupported/)
    await assert.rejects(web.call("ReconnectPair", id, true), /ohos\/unsupported/)
    await assert.rejects(web.call("ReconnectPair", id), /gateway\/pair-changed/)
    if (remember) {
      assert.equal(connected.pairTarget, id)
      const ended = web.call("WatchPair", id)
      route.cut()
      await ended
      const again = await web.call("ReconnectPair", id)
      assert.ok(again.dsh && again.pairTarget && again.pairTarget !== id)
      await assert.rejects(web.call("ReconnectPair", id), /gateway\/pair-changed/)
      await assert.rejects(remote("permission", {}), /gateway\/pair-changed/)
      assert.ok(Array.isArray(await web.call("Sessions")))
      const switched = web.call("WatchPair", again.pairTarget)
      await web.call("Disconnect")
      await switched
    } else {
      await web.call("WatchPair", id)
      await web.call("Disconnect")
    }
    await assert.rejects(remote("list", {}), /gateway\/pair-required/)
    const next = document()
    if (!remember) {
      await web.call("ConnectPair", "", "ArkWeb", "", false)
      await assert.rejects(remote("permission", {}), /gateway\/pair-changed/)
      web.channel.close()
      fixture.change({keyQueryError: undefined})
      assert.equal(fs.existsSync(fixture.vaultPath), false)
      assert.deepEqual(await next.call("SavedComputers"), [])
      await assert.rejects(next.call("ConnectPair", "", "ArkWeb", "", false), /gateway\/not-paired/)
      return
    }
    web.channel.close()
    const saved = await next.call("SavedComputers")
    assert.equal(saved.length, 1)
    assert.deepEqual(Object.keys(saved[0]).sort(), ["id", "name"])
    const key = saved[0].id
    const prefs = await next.call("ReadComputerSettings", key)
    assert.deepEqual(Object.keys(prefs).sort(), ["hasToken", "name", "relay", "revision"])
    assert.equal(prefs.hasToken, false)
    await next.call("SaveComputerSettings", key, prefs.revision, "Office", "", "", false)
    assert.deepEqual(await next.call("SavedComputers"), [{id: key, name: "Office"}])
    await assert.rejects(next.call("SaveComputerSettings", key, prefs.revision, "Stale", "", "", false),
      /gateway\/settings-changed/)
    const record = await vault.read("wails.computers-v1", () => {})
    assert.ok(record && !record.includes(new URL(link).searchParams.get("s")))
    assert.ok(!fs.readFileSync(fixture.vaultPath).includes(Buffer.from("DeviceKey")))
    const restored = await next.call("ConnectSaved", key, false)
    assert.ok(restored.dsh && restored.pairTarget && restored.pairTarget !== id)
    assert.ok(Array.isArray(await next.call("Sessions")))
    await assert.rejects(next.call("Agent", "paired", {id, op: "permission"}), /gateway\/pair-changed/)
    await assert.rejects(next.call("ForgetComputer", key), /gateway\/in-use/)
    await next.call("Disconnect")
    await next.call("ForgetComputer", key)
    assert.equal(await vault.read("wails.computers-v1", () => {}), null)
    await assert.rejects(next.call("ConnectSaved", key, false), /gateway\/not-paired/)
  })
} else if (!launch) {
  test("cancelled or invalid computer and SSH preferences leave no vault or private copy", async t => {
    const {document, fixture} = await drafts(t)
    let picked = ""
    const picker = preferences(() => picked)
    const web = document(null, picker)
    assert.equal(await web.call("PreviewLegacyComputers"), null)
    assert.equal(await web.call("PreviewSSHProfiles"), null)
    picked = "{}"
    await assert.rejects(web.call("PreviewLegacyComputers"), /gateway\/invalid-computers-file/)
    await assert.rejects(web.call("PreviewSSHProfiles"), /ssh\/invalid-hosts-file/)
    assert.deepEqual(fs.readdirSync(picker.cacheDir), [])
    assert.equal(fs.existsSync(fixture.vaultPath), false)
  })

  test("Tavern keeps one reviewed script instance until its panel closes", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "cache-"))
    const page = document(null, {
      filesDir: fs.mkdtempSync(path.join(process.env.HOME, "files-")), cacheDir,
      async select(raw) {
        const {dir, kind} = JSON.parse(raw)
        assert.equal(kind, "card")
        const input = {name: "Logbook", first_mes: "Here", extensions: {TavernHelper_scripts: [{
          id: "count", enabled: true, name: "Count", button: {buttons: [{name: "Add"}]},
          content: "let n = 0; eventOnButton('Add', () => triggerSlash('/echo ' + ++n))",
        }]}}
        fs.writeFileSync(path.join(cacheDir, dir, "input"), JSON.stringify(input), {flag: "wx"})
        return {name: "Logbook.json", error: ""}
      },
    })
    const {id} = await page.call("TavernImportCard")
    const chat = await page.call("TavernNewChat", id, "Sailor")
    const [script] = (await page.call("TavernChatScripts", id, chat.id)).scripts
    const panel = await page.call("TavernStartScriptPanel", id, chat.id, script.digest, "panel-one")
    assert.deepEqual(panel.buttons.map(b => b.name), ["Add"])
    const press = receipt => page.call("TavernPressScriptPanel", panel.panelId, receipt, "Add")
    const first = await press(panel.receipt)
    assert.deepEqual(first.result.echoes, ["1"])
    await assert.rejects(press(panel.receipt), /tavern\/script-stale/)
    const second = await press(first.receipt)
    assert.deepEqual(second.result.echoes, ["2"])
    await page.call("TavernCloseScriptPanel", panel.panelId)
    await assert.rejects(press(second.receipt), /tavern\/script-stale/)
  })

  test("Tavern resumes ordered listeners across manual sends and streamed replies", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "cache-"))
    const picker = {
      filesDir: fs.mkdtempSync(path.join(process.env.HOME, "files-")), cacheDir,
      async select(raw) {
        const {dir, kind} = JSON.parse(raw)
        assert.equal(kind, "card")
        const scripts = [
          {id: "count", name: "Count", enabled: true, content:
            "let n=0; const record=async () => { await insertOrAssignVariables({round: ++n}); " +
            "await triggerSlash('/echo ' + n + ' ' + getChatMessages(-1)[0].message) }; " +
            "eventOn('MESSAGE_SENT', record); eventOn('MESSAGE_RECEIVED', record)"},
          {id: "fail", name: "Fail", enabled: true, content:
            "eventOn('MESSAGE_SENT', () => { throw Error('private guest failure') })"},
          {id: "manual", name: "Manual", enabled: true, content:
            "let n=0; eventOn('MESSAGE_SENT', () => triggerSlash('/echo ' + ++n + ' of ' + getVariables().round))"},
        ]
        const card = {name: "Courier", extensions: {TavernHelper_scripts: scripts}}
        fs.writeFileSync(path.join(cacheDir, dir, "input"), JSON.stringify(card), {flag: "wx"})
        return {name: "Courier.json", error: ""}
      },
    }
    const {call, event} = document(null, picker)
    const card = await call("TavernImportCard")
    const chat = await call("TavernNewChat", card.id, "Guest")
    const address = [card.id, chat.id]
    const line = await call("TavernSendOnly", ...address, "dock")
    const digests = (await call("TavernChatScripts", ...address)).scripts.map(s => s.digest)
    const listen = (keys, reply, sent, resume) =>
      call("TavernListenScripts", ...address, keys, "page", reply, sent, resume)
    const other = document(null, picker)
    await assert.rejects(other.call("TavernListenScripts", ...address, digests, "page", "", line.scriptSent, false),
      /tavern\/script-stale/)
    await assert.rejects(listen(digests, line.scriptSent, "", false), /tavern\/script-stale/)
    const first = await listen(digests, "", line.scriptSent, false)
    assert.deepEqual(first.results.map(r => r.digest), digests)
    assert.deepEqual(first.results.map(r => r.retained), [true, false, true])
    assert.deepEqual(first.results[0].result.echoes, ["1 dock"])
    assert.equal(first.results[1].error, "tavern/script-failed")
    assert.deepEqual(first.results[2].result.echoes, ["1 of 1"])
    assert.equal(first.chat.id, chat.id)
    assert.equal(first.chat.scriptSent, undefined)
    await assert.rejects(listen(digests, "", line.scriptSent, false), /tavern\/script-stale/)

    const server = require("node:http").createServer(async (req, res) => {
      assert.equal(req.url, "/v1/chat/completions")
      let body = ""
      for await (const chunk of req) body += chunk
      const request = JSON.parse(body)
      assert.ok(request.stream && request.messages.some(m => m.content === "sail"))
      res.writeHead(200, {"content-type": "text/event-stream"})
      res.end('data: {"choices":[{"delta":{"content":"出发"}}]}\n\ndata: [DONE]\n\n')
    })
    t.after(() => { server.close(); server.closeAllConnections() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    const channel = {endpoint: "http://127.0.0.1:" + server.address().port + "/v1", model: "local"}
    const delta = event("tavern:passage")
    const answer = await call("TavernSend", ...address, "sail", "passage", channel, {})
    assert.equal(await delta, "出发")
    const renewed = (await call("TavernChatScripts", ...address)).scripts.map(s => s.digest)
    assert.deepEqual(answer.scriptContinuations, [renewed[0], renewed[2]])
    await assert.rejects(listen([renewed[0]], answer.scriptReply, "", true), /tavern\/script-stale/)
    const reply = await listen(answer.scriptContinuations, answer.scriptReply, "", true)
    assert.deepEqual(reply.results[0].result.echoes, ["2 出发"])
    assert.equal(reply.results[1].skipped, true)
    assert.equal(reply.results[1].retained, true)
    const last = await call("TavernSendOnly", ...address, "return")
    const final = await listen(last.scriptContinuations, "", last.scriptSent, true)
    assert.deepEqual(final.results.map(r => r.result.echoes), [["3 return"], ["2 of 3"]])
    const pending = await call("TavernSendOnly", ...address, "stop")
    await call("TavernCloseScriptListener", "page")
    await assert.rejects(listen(pending.scriptContinuations, "", pending.scriptSent, true), /tavern\/script-stale/)
  })

  test("Tavern reopens the private library and exports original files after a streamed turn", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "cache-"))
    const filesDir = fs.mkdtempSync(path.join(process.env.HOME, "files-"))
    const inputs = {
      card: ["Bird.json", JSON.stringify({
        spec: "chara_card_v3", spec_version: "3.0", data: {
          name: "Bird", first_mes: "Hello", extensions: {
            TavernHelper_scripts: [{
              id: "signal", enabled: true, name: "Signal",
              content: "const echo = () => triggerSlash('/echo ' + getChatMessages(-1)[0].message); " +
                "eventOn('MESSAGE_RECEIVED', echo); eventOn('MESSAGE_SENT', echo)",
            }],
          },
        },
      })],
      chat: ["voyage.jsonl", '\ufeff{"user_name":"Traveler"}\n{"mes":"boarding"}\n'],
      book: ["Ocean.json", '{"name":"Ocean","entries":{"1":{"key":["sail"],"content":"ocean"}}}'],
      preset: ["Harbor.dsh-preset.json", '{"prompts":[{"identifier":"main","content":"prompt"}]}'],
    }
    const outputs = new Map()
    const picker = {
      filesDir, cacheDir,
      async select(raw, current) {
        assert.ok(current())
        const {dir, kind} = JSON.parse(raw)
        assert.match(dir, /^dsh-import-\d+$/)
        assert.deepEqual(fs.readdirSync(path.join(cacheDir, dir)), [])
        const [name, data] = inputs[kind]
        fs.writeFileSync(path.join(cacheDir, dir, "input"), data, {flag: "wx"})
        return {name, error: ""}
      },
      async save(name, current) {
        assert.ok(current())
        outputs.set(name, fs.readFileSync(path.join(cacheDir, "dsh-document-export", name), "utf8"))
        return "saved"
      },
    }
    const initial = document(null, picker)
    await assert.rejects(initial.call("TavernPreviewMigration", false), /ohos\/unsupported/)
    const {id} = await initial.call("TavernImportCard")
    const manual = await initial.call("TavernNewChat", id, "Sailor")
    const sent = await initial.call("TavernSendOnly", id, manual.id, "manual line")
    assert.ok(sent.scriptSent)
    assert.equal(sent.scriptReply, undefined)
    const [candidate] = (await initial.call("TavernChatScripts", id, manual.id)).scripts
    assert.equal(candidate.sentAvailable, true)
    const dispatch = method => initial.call(method, id, manual.id, candidate.digest, sent.scriptSent)
    await assert.rejects(dispatch("TavernRunReplyScript"), /tavern\/script-stale/)
    assert.deepEqual((await dispatch("TavernRunSentScript")).echoes, ["manual line"])
    await assert.rejects(dispatch("TavernRunSentScript"), /tavern\/script-stale/)
    const chat = await initial.call("TavernImportChat", id)
    const book = await initial.call("TavernImportBook")
    await initial.call("TavernUseBook", id, chat.id, book, true)
    assert.equal((await initial.call("TavernImportPreset")).name, "Harbor")
    assert.deepEqual(fs.readdirSync(cacheDir), [])

    const overrides = {temperature: 0, top_p: 0.75, openai_max_context: 12000, openai_max_tokens: 555}
    const prompt = await initial.call("TavernPrompts", id, chat.id)
    const updated = await initial.call("TavernSetPrompts", id, chat.id, {...prompt.choice, overrides})
    assert.deepEqual(updated.choice.overrides, overrides)
    assert.equal(updated.effective.temperature, 0)
    await assert.rejects(initial.call("TavernSetPrompts", id, chat.id, {
      ...prompt.choice, overrides: {openai_max_tokens: 0},
    }), /tavern\/invalid-parameters/)

    const server = require("node:http").createServer(async (req, res) => {
      assert.equal(req.url, "/v1/chat/completions")
      let body = ""
      for await (const chunk of req) body += chunk
      const request = JSON.parse(body)
      if (request.tools) {
        assert.equal(request.tool_choice.function.name, "direct")
        assert.equal(JSON.parse(request.messages[1].content).recent.at(-1).text, "出发")
        const output = {
          notes: "harbor plan", beat: "land ahead", prefetch: [], events: [],
          suggestions: ["dock", "moor", "sail"].map(text => ({text, risk: ""})),
        }
        const direct = {name: "direct", arguments: JSON.stringify(output)}
        const message = {tool_calls: [{id: "plan", type: "function", function: direct}]}
        res.writeHead(200, {"content-type": "application/json"})
        res.end(JSON.stringify({choices: [{message, finish_reason: "tool_calls"}]}))
        return
      }
      assert.equal(request.temperature, 0)
      assert.equal(request.top_p, 0.75)
      assert.equal(request.max_tokens, 555)
      assert.equal("openai_max_context" in request, false)
      assert.ok(request.stream && request.messages.some(item => item.content === "boarding"))
      res.writeHead(200, {"content-type": "text/event-stream"})
      res.end('data: {"choices":[{"delta":{"content":"出发"},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n')
    })
    t.after(() => { server.close(); server.closeAllConnections() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    const delta = initial.event("tavern:trip")
    const channel = {
      endpoint: "http://127.0.0.1:" + server.address().port + "/v1", model: "local", key: crypto.randomUUID(),
    }
    const answer = await initial.call("TavernSend", id, chat.id, "sail", "trip", channel, {})
    assert.equal(await delta, "出发")
    assert.ok(answer.scriptReply)
    const {scripts} = await initial.call("TavernChatScripts", id, chat.id)
    assert.equal(scripts[0].replyAvailable, true)
    const receive = () => initial.call("TavernRunReplyScript", id, chat.id, scripts[0].digest, answer.scriptReply)
    assert.deepEqual((await receive()).echoes, ["出发"])
    await assert.rejects(receive(), /tavern\/script-stale/)
    const directorSettings = await initial.call("TavernDirector", id, chat.id)
    assert.equal(directorSettings.enabled, false)
    assert.equal(directorSettings.memoryEnabled, false)
    assert.equal(directorSettings.memoryCount, 0)
    assert.equal(directorSettings.packPromptsAvailable, false)
    assert.equal(directorSettings.packPromptsEnabled, false)
    assert.equal(directorSettings.packStateEventsAvailable, false)
    assert.equal(directorSettings.packStateEventsEnabled, false)
    await assert.rejects(initial.call("TavernSetDirectorPackStateEvents", id, chat.id, true, ""), /tavern\/director-pack-state-unavailable/)
    await assert.rejects(initial.call("TavernSetDirectorPackPrompts", id, chat.id, true, ""), /tavern\/director-pack-prompts-unavailable/)
    await assert.rejects(initial.call("TavernSetDirectorMemory", id, chat.id, true), /tavern\/director-memory-unavailable/)
    await assert.rejects(initial.call("TavernSetDirector", id, chat.id, true, 0), /tavern\/director-cadence/)
    assert.equal((await initial.call("TavernSetDirector", id, chat.id, true, 3)).enabled, true)
    const plan = await initial.call("TavernRunDirector", id, chat.id, channel)
    assert.equal(plan.output.beat, "land ahead")
    initial.channel.close()

    const {call} = document(null, picker)
    assert.equal((await call("TavernShelf"))[0].card.id, id)
    const reopened = await call("TavernChat", id, chat.id)
    assert.equal(reopened.messages.at(-1).content, "出发")
    assert.equal(reopened.scriptReply, undefined)
    const director = await call("TavernDirector", id, chat.id)
    assert.equal(director.every, 3)
    assert.equal(director.output.suggestions[1].text, "moor")
    assert.equal((await call("TavernSearch", id, chat.id, "出发")).length, 1)
    assert.equal((await call("TavernBooks", id, chat.id))[0].active, true)
    assert.deepEqual((await call("TavernBookAuthorDrafts")) ?? [], [])
    assert.deepEqual(await call("TavernPackDraftMedia", id, "", 0), [])
    await assert.rejects(call("TavernPackDraftMedia", id, "missing", 1), /tavern\/pack-draft-stale/)
    await assert.rejects(call("TavernConfirmMigrationWithHistory", "missing", false, true), /tavern\/migration-changed/)
    await assert.rejects(call("TavernSaveAuthorBook", "no-draft", 1, "missing"), /tavern\/pack-draft-stale/)
    await assert.rejects(call("TavernSaveAuthorCard", id, "no-draft", 1), /tavern\/pack-draft-stale/)
    await assert.rejects(call("TavernSaveCardAuthorBook", id, "no-draft", 1, "missing"), /tavern\/pack-draft-stale/)
    const settings = await call("TavernPrompts", id, chat.id)
    assert.equal(settings.presets[0].name, "Harbor")
    assert.deepEqual(settings.choice.overrides, overrides)
    const cleared = await call("TavernSetPrompts", id, chat.id, {...settings.choice, overrides: {}})
    assert.deepEqual(cleared.effective, {})
    assert.ok(await call("TavernExportCard", id, true))
    assert.ok(await call("TavernExportChat", id, chat.id, true))
    assert.ok(await call("TavernExportBook", id, book))
    assert.equal(outputs.get("character.json"), inputs.card[1])
    assert.equal(outputs.get("chat.jsonl"), inputs.chat[1])
    assert.equal(outputs.get("lorebook.json"), inputs.book[1])
  })

  test("Tavern keeps persona snapshots and draft boundaries but scopes undo to the current library", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const picker = {filesDir: fs.mkdtempSync(path.join(process.env.HOME, "stage-"))}
    const first = document(null, picker)
    const {call} = first
    const card = await call("TavernCreateCard", "Keeper", "", "Welcome {{user}}")
    const persona = await call("TavernSavePersona", {name: "Sky", description: "Pilot"})
    await call("TavernSetDefaultPersona", persona.id)
    assert.equal((await call("TavernPersonas")).defaultPersonaId, persona.id)
    const chat = await call("TavernNewChat", card.id, "")
    assert.equal(chat.messages[0].content, "Welcome Sky")
    const ids = [card.id, chat.id]
    await call("TavernDeletePersona", persona.id)
    assert.equal((await call("TavernPersonas")).defaultPersonaId, "")
    const line = await call("TavernSendOnly", ...ids, "Dock")
    assert.equal(line.branches.at(-1).speaker, "Sky")
    const scene = await call("TavernNarrate", ...ids, "Wind rises", null)
    assert.equal(scene.branches.at(-1).narrator, true)
    const removed = await call("TavernDeleteFrom", ...ids, line.branches.at(-1).node)
    assert.equal(removed.chat.messages.length, 1)
    assert.equal((await call("TavernChat", ...ids)).undoToken, removed.token)
    const restored = await call("TavernUndoDeleteFrom", ...ids, removed.token)
    assert.equal(restored.messages.at(-1).content, "Wind rises")
    const shortened = await call("TavernDeleteMessage", ...ids, restored.branches.at(-1).node)
    assert.equal(shortened.messages.at(-1).content, "Dock")
    first.channel.close()

    const next = document(null, picker)
    assert.equal((await next.call("TavernChat", ...ids)).user, "Sky")
    await assert.rejects(next.call("TavernUndoDeleteFrom", ...ids, removed.token), /tavern\/deletion-unavailable/)
    const server = require("node:http").createServer((req, res) => {
      req.resume()
      res.writeHead(200, {"content-type": "text/event-stream"})
      res.end('data: {"choices":[{"delta":{"content":"ahead"}}]}\n\ndata: [DONE]\n\n')
    })
    t.after(() => { server.close(); server.closeAllConnections() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    const main = {endpoint: "http://127.0.0.1:" + server.address().port, model: "pilot"}
    const continued = await next.call("TavernContinueReply", ...ids, chat.branches[0].node, "more", main, {})
    assert.match(continued.messages[0].content, /^Welcome Sky\s*ahead$/)
    assert.equal(continued.continuations.length, 1)
    assert.equal(await next.call("TavernImpersonate", ...ids, "proposal", main), "ahead")
    assert.deepEqual((await next.call("TavernChat", ...ids)).messages, continued.messages)
  })

  test("Tavern drafts keep a revision separate from the character between pages", async t => {
    const {document} = await drafts(t)
    const picker = {filesDir: fs.mkdtempSync(path.join(process.env.HOME, "author-"))}
    const first = document(null, picker)
    const card = await first.call("TavernCreateCard", "Keeper", "", "Welcome")
    const base = await first.call("TavernOpenCardDraft", card.id, "")
    const saved = await first.call("TavernSaveCardDraft", "", 0, base.source,
      {...card, name: "Proposed", description: "private"})
    first.channel.close()

    const {call} = document(null, picker)
    assert.equal((await call("TavernCardDrafts", card.id))[0].id, saved.id)
    assert.equal((await call("TavernShelf"))[0].card.name, "Keeper")
    await call("TavernUpdateCard", {...card, scenario: "Coast"})
    const stale = await call("TavernOpenCardDraft", card.id, saved.id)
    const next = await call("TavernRebaseCardDraft", card.id, saved.id, saved.revision, stale.currentSource)
    const applied = await call("TavernApplyCardDraft", card.id, saved.id, next.revision, ["name"], false)
    assert.equal(applied.name, "Proposed")
    assert.equal(applied.description, "")
    assert.equal(applied.scenario, "Coast")
    await assert.rejects(call("TavernDeleteCardDraft", card.id, saved.id, saved.revision), /tavern\/card-draft-stale/)
    await call("TavernDeleteCardDraft", card.id, saved.id, next.revision)
    assert.deepEqual(await call("TavernCardDrafts", card.id), [])
  })

  test("Tavern reopens hidden alternatives and removes only the selected chat or character", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const picker = {filesDir: fs.mkdtempSync(path.join(process.env.HOME, "branches-"))}
    const first = document(null, picker)
    const {call} = first
    const owner = await call("TavernCreateCard", "Keeper", "", "Harbor")
    await assert.rejects(call("TavernPackCardSources", owner.id, ""), /tavern\/pack-card-empty/)
    const outdatedCard = {cardId: owner.id, sourceId: "outdated"}
    await assert.rejects(call("TavernPreviewPackCard", outdatedCard), /tavern\/pack-card-stale/)
    await assert.rejects(call("TavernExportPackCard", outdatedCard, "outdated"), /tavern\/pack-card-stale/)
    const other = await call("TavernCreateCard", "Keeper", "", "Island")
    const saved = await call("TavernNewChat", other.id, "Sky")
    const room = await call("TavernNewChat", owner.id, "Sky")
    const ids = [owner.id, room.id]
    const original = room.branches[0].node
    await call("TavernChange", ...ids, original, "branch", "At sea")
    const hidden = await call("TavernSetHidden", ...ids, original, true)
    assert.deepEqual(hidden.messages.map(m => m.content), ["At sea"])
    first.channel.close()

    const next = document(null, picker)
    assert.deepEqual(await next.call("TavernRecent", "Harbor"), [])
    assert.deepEqual((await next.call("TavernRecent", "SEA")).map(c => [c.cardId, c.chatId, c.preview]),
      [[owner.id, room.id, "At sea"]])
    const tree = await next.call("TavernTree", ...ids)
    assert.deepEqual(tree.map(n => [n.parent, n.preview, n.current, n.hidden]), [
      [0, "Harbor", false, true], [0, "At sea", true, false],
    ])
    await next.call("TavernSetHidden", ...ids, original, false)
    const opened = await next.call("TavernChange", ...ids, original, "select", "")
    assert.equal(opened.messages[0].content, "Harbor")
    await next.call("TavernDeleteChat", ...ids)
    const shelf = await next.call("TavernShelf")
    assert.deepEqual(shelf.find(c => c.card.id === owner.id).chats, [])
    await assert.rejects(next.call("TavernDeleteChat", ...ids), /tavern\/chat-not-found/)
    await next.call("TavernDeleteCharacter", owner.id)
    next.channel.close()

    const final = document(null, picker)
    assert.deepEqual((await final.call("TavernShelf")).map(c => c.card.id), [other.id])
    assert.equal((await final.call("TavernChat", other.id, saved.id)).messages[0].content, "Island")
  })

  test("Tavern group turns use the ordered model roles and keep each speaker after reopening", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const picker = {filesDir: fs.mkdtempSync(path.join(process.env.HOME, "group-"))}
    const initial = document(null, picker)
    const {call} = initial
    const host = await call("TavernCreateCard", "Twin", "Captain", "On deck")
    const actor = await call("TavernCreateCard", "Twin", "Pilot", "Ready")
    assert.notEqual(host.id, actor.id)
    const captain = {characterId: host.id, talkativeness: 0.25, muted: false, modelRole: "main"}
    const pilot = {characterId: actor.id, talkativeness: 0.75, muted: false, modelRole: "helper"}
    const group = {
      title: "Crew", activation: "manual", members: [pilot, captain],
      maxSpeakersPerTurn: 2, allowSelfResponses: false,
    }
    const chat = await call("TavernNewGroup", host.id, "Traveler", group, true)
    assert.deepEqual(chat.branches.map(row => row.speakerId), [actor.id, host.id])
    const updated = {...group, title: "Voyage", activation: "listOrder", members: [captain, pilot]}
    assert.deepEqual((await call("TavernSetGroup", host.id, chat.id, updated)).group, updated)

    const requests = []
    const server = require("node:http").createServer(async (req, res) => {
      let body = ""
      for await (const chunk of req) body += chunk
      const {model, messages, stream} = JSON.parse(body)
      requests.push({model, messages, stream})
      const content = ["出发", "向东", "向南"][requests.length - 1]
      res.writeHead(200, {"content-type": "text/event-stream"})
      const usage = {prompt_tokens: requests.length * 10, prompt_cache_hit_tokens: 2, completion_tokens: requests.length}
      res.write("data: " + JSON.stringify({choices: [{delta: {content}}]}) + "\n\n")
      res.end("data: " + JSON.stringify({choices: [], model, usage}) + "\n\ndata: [DONE]\n\n")
    })
    t.after(() => { server.close(); server.closeAllConnections() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    const endpoint = "http://127.0.0.1:" + server.address().port + "/v1"
    const main = {endpoint, model: "captain"}
    const helper = {endpoint, model: "pilot"}
    await assert.rejects(call("TavernSend", host.id, chat.id, "sail", "solo", main, {}), /tavern\/group-requires-send/)
    const progress = initial.event("tavern:crew")
    const turn = await call("TavernGroupSend", host.id, chat.id, "sail", "", "crew", main, helper)
    assert.deepEqual(await progress, {
      characterId: host.id, name: "Twin", delta: "", completed: 0, total: 2, userSaved: true,
    })
    assert.deepEqual(turn.messages.slice(-3).map(item => item.content), ["sail", "出发", "向东"])
    assert.deepEqual(turn.branches.slice(-2).map(item => item.speakerId), [host.id, actor.id])
    assert.ok(requests[1].messages.some(item => item.content.includes("出发")))
    const target = turn.branches.at(-1).node
    const delta = initial.event("tavern:retry")
    await call("TavernGroupRegenerate", host.id, chat.id, target, "retry", main, helper)
    assert.equal(await delta, "向南")
    assert.deepEqual(requests.map(item => item.model), ["captain", "pilot", "pilot"])
    assert.ok(requests.every(item => item.stream))
    initial.channel.close()

    const next = document(null, picker)
    const saved = await next.call("TavernChat", host.id, chat.id)
    assert.deepEqual(saved.group, updated)
    assert.equal(saved.messages.at(-1).content, "向南")
    assert.equal(saved.branches.at(-1).speakerId, actor.id)
    assert.equal(saved.branches.at(-1).choices.length, 2)
    const usageByActor = async () => (await next.call("TavernPathUsage", host.id, chat.id))
      .map(r => [r.model, r.promptTokens, r.cacheHitTokens, r.completionTokens, r.replyCount])
    assert.deepEqual(await usageByActor(), [["captain", 10, 2, 1, 1], ["pilot", 30, 2, 3, 1]])
    const original = await next.call("TavernChange", host.id, chat.id, target, "select", "")
    assert.equal(original.messages.at(-1).content, "向东")
    assert.deepEqual(await usageByActor(), [["captain", 10, 2, 1, 1], ["pilot", 20, 2, 2, 1]])
    assert.equal(original.branches.at(-1).speakerId, actor.id)
  })

  test("only host activity reaches the form and a reviewed export uses the native picker", {timeout: 10000}, async t => {
    const {createCompanionRoutes} = await import("../../runtime/bridge/dsh-go-bridge/lib/companion/routes.js")
    const routes = createCompanionRoutes({send(res, status, data) {
      res.writeHead(status, {"content-type": "application/json"})
      res.end(JSON.stringify(data))
    }})
    const credential = crypto.randomUUID()
    const server = require("node:http").createServer(async (req, res) => {
      if (req.url === "/?token=" + credential) {
        res.writeHead(303, {"set-cookie": "dsh-auth-test=" + credential, location: "/"})
        res.end()
        return
      }
      if (req.headers.cookie !== "dsh-auth-test=" + credential || !await routes.handle(req, res, req.url)) {
        res.writeHead(404)
        res.end()
      }
    })
    t.after(() => { server.close(); server.closeAllConnections(); routes.dispose() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "companion-"))
    let exported
    const picker = {cacheDir, async save(name, current) {
      assert.ok(current())
      assert.equal(name, "DSH Go Companion.json")
      exported = JSON.parse(fs.readFileSync(path.join(cacheDir, "dsh-document-export", name)))
      return "saved"
    }}
    const updates = []
    const {call} = document(null, picker, undefined, {async update(value) {
      updates.push(JSON.parse(value))
      return updates.length !== 2
    }})
    await call("Connect", "http://127.0.0.1:" + server.address().port + "/?token=" + credential)
    const initial = await call("Companion", "state", null)
    assert.deepEqual(updates, [{activity: "idle", remainingMs: 0}])
    const {connection, storeId, revision} = initial
    await call("Companion", "interact", {connection, storeId, expectedRevision: revision, type: "snack"})
    const active = await call("Companion", "state", null)
    assert.equal(active.widgetError, "companion/widget-failed")
    assert.equal(active.state.activity, "snack")
    assert.deepEqual(updates[1], {activity: "snack", remainingMs: active.state.activityUntil - active.asOf})
    await assert.rejects(call("ExportCompanion", connection, storeId, revision), /companion\/conflict/)
    assert.equal(exported, undefined)
    assert.ok(await call("ExportCompanion", connection, storeId, active.revision))
    assert.equal(exported.storeId, storeId)
    assert.equal(updates.length, 2)
  })

  test("system shares use the private draft callback and never send text to the host", {timeout: 5000}, async t => {
    const {DraftChannel, vault} = await drafts(t)
    const source = fs.readFileSync(path.join(__dirname, "app/entry/src/main/ets/DocumentShare.ets"), "utf8")
    const data = require("node:module").stripTypeScriptTypes(source)
    const {DocumentShare} = await import("data:text/javascript;base64," + Buffer.from(data).toString("base64"))
    const {call, event} = page(t, listener => new DraftChannel(vault,
      (receive, engine) => addon.open(listener, receive, engine), null, undefined, undefined, undefined,
      new DocumentShare(listener)))
    DocumentShare.foreground(true)
    const incoming = event("mobile:replay")
    let read = 0
    const content = "https://example.invalid/"
    DocumentShare.receive({}, {launchReasonMessage: "ReasonMessage_SystemShare"}, async () => {
      read++
      return [{utd: "general.hyperlink", title: "Title", content}]
    }, () => crypto.randomUUID())
    assert.equal(await incoming, undefined)
    const id = await call("PendingReplay")
    await assert.rejects(call("ResolveReplay", id, true), /dsh\/disconnected/)
    assert.equal(read, 0)
    let requests = 0
    const credential = crypto.randomUUID()
    const server = require("node:http").createServer((req, res) => {
      requests++
      assert.ok(req.url === "/?token=" + credential)
      res.writeHead(303, {"set-cookie": "dsh-auth-test=" + credential, location: "/"})
      res.end()
    })
    t.after(() => { server.close(); server.closeAllConnections() })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    await call("Connect", "http://127.0.0.1:" + server.address().port + "/?token=" + credential)
    assert.deepEqual(await call("ResolveReplay", id, true), {text: "Title\n" + content})
    assert.equal(await call("PendingReplay"), "")
    await assert.rejects(call("ResolveReplay", id, true), /share\/stale/)
    assert.equal(read, 1)
    assert.equal(requests, 1)
  })

  test("ArkWeb bindings admit only client methods and stop at close", {timeout: 5000}, async t => {
    assert.throws(() => addon.open(null), /ohos\/listener/)
    assert.throws(() => addon.open(() => {}, null), /ohos\/listener/)
    assert.throws(() => addon.open(() => {}, () => {}, "true"), /ohos\/listener/)
    const {call, channel} = open(t)
    assert.equal(await call("HasMobileEngine"), false)
    assert.equal((await call("MobileEngine", "status")).phase, "unavailable")
    for (const invalid of [null, "{}", "bad json", '{"id":1}']) assert.equal(channel.send(invalid), false)
    await Promise.all([
      assert.rejects(call("Sessions"), /dsh\/disconnected/),
      assert.rejects(call("SpeechCatalog"), /dsh\/disconnected/),
      assert.rejects(call("SpeechCreate", "1"), /ohos\/unsupported/),
      assert.rejects(call("SpeechSend", "1", "id", "scope", "text"), /ohos\/unsupported/),
      assert.rejects(call("SpeechCreate", "stale", "workspace"), /speech\/target-changed/),
      assert.rejects(call("SpeechSend", "1", "", "", "", ""), /speech\/target-changed/),
      assert.rejects(call("SpeechCallControl", "1", "foreground:" + "a".repeat(32)), /ohos\/unsupported/),
      assert.rejects(call("Connect", {}), /ohos\/invalid-arguments/),
      assert.rejects(call("Engine", "start"), /ohos\/unsupported/),
      assert.rejects(call("Credential", "", ""), /ohos\/unsupported/),
      assert.rejects(call("Gateway", {action: "pair"}), /ohos\/unsupported/),
      assert.rejects(call("PreviewSSHProfiles", "path"), /ohos\/unsupported/),
      assert.rejects(call("ConnectLegacyPair", "", "", "", false), /ohos\/unsupported/),
      assert.rejects(call("PreviewLegacyComputers", "path"), /ohos\/unsupported/),
      assert.rejects(call("PreviewLegacyDraft", "", ""), /dsh\/disconnected/),
      assert.rejects(call("PreviewLegacyReplyVersions", ""), /dsh\/disconnected/),
      assert.rejects(call("ApplyLegacyReplyVersions", "", ""), /dsh\/disconnected/),
      assert.rejects(call("PreviewLegacyWorkspaceOrganization", ""), /dsh\/disconnected/),
      assert.rejects(call("ApplyLegacyWorkspaceOrganization", "", ""), /dsh\/disconnected/),
      assert.rejects(call("PreviewLegacyUnread", ""), /dsh\/disconnected/),
      assert.rejects(call("ApplyLegacyUnread", "", ""), /dsh\/disconnected/),
      assert.rejects(call("PreviewLegacySessionFolders", ""), /dsh\/disconnected/),
      assert.rejects(call("ApplyLegacySessionFolders", "", "", false), /dsh\/disconnected/),
      assert.rejects(call("ConnectManagedSSH", "", "", ""), /ohos\/unsupported/),
      assert.rejects(call("Agent", "list", {}), /ohos\/unsupported/),
      assert.rejects(call("Agent", "host-repair", {}), /ohos\/unsupported/),
      assert.rejects(call("Agent", "paired-info", {}), /gateway\/pair-required/),
      assert.rejects(call("Agent", "paired", {}), /gateway\/pair-required/),
      assert.rejects(call("Agent", ["paired"], {}), /ohos\/unsupported/),
      assert.rejects(call("ReadComputerSettings"), /ohos\/unsupported/),
      assert.rejects(call("SaveComputerSettings", "missing"), /ohos\/unsupported/),
      assert.rejects(call("SavedComputers"), /vault\/unavailable/),
      assert.rejects(call("SSHProfiles"), /vault\/unavailable/),
    ])
    assert.equal(await call("Disconnect"), null)
    channel.close()
    assert.equal(channel.send('{"id":"late","method":1}'), false)
  })
  test("native engine commands use one private receipt per request", {timeout: 5000}, async t => {
    const {call, channel} = open(t, raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "status")
      const result = JSON.stringify({id, state: {phase: "ready", token: "example", port: 1234}})
      assert.equal(channel.complete(result), true)
      assert.equal(channel.complete(result), false)
    })
    assert.equal(await call("HasMobileEngine"), true)
    await assert.rejects(call("MobileEngine", "credentials"), /mobile\/invalid-action/)
    await assert.rejects(call("MobileEngine", "direct"), /mobile\/invalid-action/)
    const state = await call("MobileEngine", "status")
    assert.ok(state.phase === "ready" && !("token" in state) && !("port" in state))
    channel.close()
    assert.equal(channel.complete("{}"), false)
  })

  test("a private vault does not enable the local engine or permit other records", {timeout: 10000}, async t => {
    const {fixture, vault, DraftChannel, document} = await drafts(t)
    const {call} = document()
    assert.equal(await call("HasMobileEngine"), false)
    assert.equal((await call("MobileEngine", "status")).phase, "unavailable")
    for (const action of ["draft.read", "draft.write", "draft.delete", "light.read", "light.write", "notes.read", "notes.write", "notes.delete", "pair.read", "ssh.read", "ssh.delete", "alertKey.read", "alert.permission"]) {
      await assert.rejects(call("MobileEngine", action))
    }
    let receive, done
    const driver = new DraftChannel(vault, (handler, hasEngine) => {
      receive = handler
      assert.equal(hasEngine, false)
      return {complete(raw) { done(JSON.parse(raw).state); return true }, close() {}}
    }, null)
    t.after(() => driver.close())
    const send = action => new Promise(resolve => {
      done = resolve
      receive(JSON.stringify({id: "test", action, key: "other", value: "草稿"}))
    })
    assert.equal((await send("draft.read")).value, null)
    assert.equal(fixture.keys.size, 0)
    assert.equal((await send("draft.recover")).ok, false)
    assert.equal((await send("other.read")).ok, false)
    assert.equal((await send("ssh.write.other")).ok, false)
    assert.equal((await send("pair.recover")).ok, false)
    assert.equal((await send("draft.write")).ok, true)
    assert.equal((await send("draft.read")).value, "草稿")
    assert.deepEqual(Object.fromEntries(await vault.readAll(() => {})), {"wails.chat-drafts-v1": "草稿"})
    assert.equal((await send("draft.delete")).ok, true)
    assert.equal((await send("draft.read")).value, null)
  })
  test("local companion drafts survive document replacement without a Host", {timeout: 10000}, async t => {
    const {document, fixture, vault} = await drafts(t)
    const first = document()
    const start = await first.call("Companion", "lightLoad", null)
    assert.equal(start.hasKey, false)
    assert.deepEqual(start.lines, [])
    const draft = "Offline companion draft"
    const saved = await first.call("Companion", "lightDraft", {revision: start.revision, draft})
    first.channel.close()
    const next = document()
    const state = await next.call("Companion", "lightLoad", null)
    assert.equal(state.revision, saved.revision)
    assert.equal(state.draft, draft)
    assert.equal(Object.hasOwn(state, "apiKey"), false)
    assert.ok(!fs.readFileSync(fixture.vaultPath).includes(Buffer.from(draft)))
    assert.deepEqual([...(await vault.readAll(() => {})).keys()], ["wails.companion-light-v1"])
    await assert.rejects(next.call("Companion", "lightClear", {revision: start.revision}), /companion-light\/changed/)
    const clear = await next.call("Companion", "lightClear", {revision: saved.revision})
    assert.equal(clear.draft, "")
  })
  test("SSH records are isolated, metadata only, with no desktop auth or silent key replacement", {timeout: 10000}, async t => {
    const {document, fixture, vault} = await drafts(t)
    const web = document()
    const addr = "127.0.0.1:22", user = "test"
    await assert.rejects(web.call("ConnectSSH", "http://127.0.0.1/?token=test", addr, user, ""), /ssh\/password-required/)
    await assert.rejects(web.call("SaveSSHProfile", "local", addr, user, "unseen"), /ssh\/unknown-or-changed-host/)
    await web.call("SaveSSHProfile", "office", addr, user, "")
    web.channel.close()
    const next = document()
    assert.deepEqual(await next.call("SSHProfiles"), [{name: "office", address: addr, user, fingerprint: ""}])
    assert.deepEqual(await next.call("SavedComputers"), [])
    assert.ok(!fs.readFileSync(fixture.vaultPath).includes(Buffer.from(addr)))
    assert.deepEqual([...(await vault.readAll(() => {})).keys()], ["wails.ssh-profiles-v1"])
    fixture.change({keyQueryError: 12000005})
    await assert.rejects(next.call("ForgetSSHProfile", addr, user), /vault\/unavailable/)
    fixture.change({keyQueryError: undefined})
    assert.equal((await next.call("SSHProfiles")).length, 1)
    await next.call("ForgetSSHProfile", addr, user)
    assert.equal(await vault.read("wails.ssh-profiles-v1", () => {}), null)
  })
  test("closing while a profile is being encrypted never commits an unacknowledged write", {timeout: 10000}, async t => {
    const {document, fixture} = await drafts(t)
    const web = document()
    const entered = Promise.withResolvers(), release = Promise.withResolvers()
    fixture.change({beforeFinish: async ({encrypt}) => {
      if (encrypt) { entered.resolve(); await release.promise }
    }})
    void web.call("SaveSSHProfile", "office", "127.0.0.1:22", "test", "")
    await entered.promise
    web.channel.close()
    release.resolve()
    assert.equal((await document().call("SSHProfiles") ?? []).length, 0)
    assert.equal(fs.existsSync(fixture.vaultPath), false)
  })
} else {
  require("./alerts.test.cjs")(page, drafts, addon, launch)

  test("voice calls bind creation and delivery to the current Host and chat", {timeout: 20000}, async t => {
    const {call, event} = open(t)
    await call("Connect", launch)
    const previous = (await call("SpeechCatalog")).generation
    await call("Disconnect")
    await call("Connect", launch)
    const {generation} = await call("SpeechCatalog")
    assert.notEqual(generation, previous)
    await assert.rejects(call("SpeechCreate", previous, ""), /speech\/target-changed/)
    const id = await call("SpeechCreate", generation, "")
    assert.ok((await call("Sessions")).some(session => session.sessionId === id))
    const watch = async () => {
      const ready = event("chat", "snapshot")
      await call("Watch", id, -1, generation)
      const snapshot = await ready
      assert.equal(snapshot.sessionId, id)
      assert.ok(snapshot.scope)
      return snapshot.scope
    }
    const old = await watch(), scope = await watch()
    assert.notEqual(scope, old)
    const reject = (owner, target) =>
      assert.rejects(call("SpeechSend", owner, id, target, "discard", crypto.randomUUID()), /speech\/target-changed/)
    const receipt = event("chat", "append")
    await reject(previous, scope)
    await reject(generation, old)
    const request = crypto.randomUUID()
    assert.equal(await call("SpeechSend", generation, id, scope, "voice turn", request), null)
    const {message} = await receipt
    assert.equal(message.role, "user")
    assert.equal(message.text, "voice turn")
    assert.equal(message.requestId, request)
    await call("Cancel", id)
    await call("Unwatch", generation)
    await reject(generation, scope)
  })

  test("only explicit transcription consumes a private recording from the current host", {timeout: 10000}, async t => {
    const {document} = await drafts(t)
    const events = []
    const record = {
      async execute(action, raw) {
        events.push({action, ...JSON.parse(raw)})
        if (action === "record.take") return {error: "speech/invalid-audio", length: 0}
        return {error: "", length: action === "record.stop" ? 9644 : 0, audio: "private"}
      },
      close() {},
    }
    const {call} = document(null, undefined, record)
    await call("Connect", launch)
    const {generation} = await call("SpeechCatalog")
    const id = crypto.randomUUID()
    const control = (action, seconds = 0) => call("SpeechRecording", generation, id, action, seconds)
    assert.equal(await control("start", 12), 0)
    assert.equal(await control("stop"), 9644)
    await assert.rejects(control("take"), /speech\/rejected/)
    const key = generation + ":" + id
    assert.deepEqual(events, [
      {action: "record.start", id: key, seconds: 12},
      {action: "record.stop", id: key, seconds: 0},
    ])
    const transcribe = () => call("SpeechTranscribeRecording", generation, "test", "host-local", "auto", id)
    await assert.rejects(transcribe(), /speech\/invalid-audio/)
    assert.equal(events.at(-1).action, "record.take")
    await call("Connect", launch)
    await assert.rejects(transcribe(), /speech\/target-changed/)
    assert.deepEqual(events.slice(3), [{action: "record.cancel", id: key, seconds: 0}])
    await control("cancel")
    assert.deepEqual(events.at(-1), {action: "record.cancel", id: key, seconds: 0})
  })

  test("direct and local draft scopes survive new documents without leaking through native receipts", {timeout: 20000}, async t => {
    const {document, fixture} = await drafts(t)
    const remote = document()
    await remote.call("Connect", launch)
    const before = await remote.call("LoadDrafts")
    assert.equal(before.texts.length, 0)
    const selected = "private-conversation"
    await remote.call("SaveLastSession", before.scope, selected)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from(selected)), false)
    const empty = await remote.call("LoadSessionSeen")
    assert.deepEqual(empty, {scope: before.scope, baseline: null, seen: {}})
    const bookmark = {...empty, baseline: 12, seen: {first: 22}}
    await remote.call("SaveSessionSeen", bookmark)
    const project = {scope: before.scope, workspaceId: "private-workspace"}
    await remote.call("SaveWorkspaceSelection", project)
    const folders = {scope: before.scope, sort: "created", folders: [
      {id: "one", name: "private-folder", tint: 0, emoji: "📚", collapsed: true, sessionIds: ["first"]},
    ]}
    await remote.call("SaveSessionFolders", folders)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from(folders.folders[0].name)), false)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from(project.workspaceId)), false)
    const generation = await remote.call("PromptConnection")
    assert.deepEqual(await remote.call("ReplyVersions", generation), {forks: [], recent: []})
    await assert.rejects(remote.call("ReplyVersions", generation + "-stale"), /dsh\/disconnected/)
    const changes = [{id: "", text: "输入中的草稿🙂".repeat(5000)}]
    await remote.call("SaveDrafts", before.scope, changes)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from("草稿")), false)
    remote.channel.close()

    let picked = ""
    const prefs = preferences(() => picked)
    const {cacheDir} = prefs
    const local = document(raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "credentials")
      const url = new URL(launch)
      const state = {phase: "ready", port: Number(url.port), token: url.searchParams.get("token")}
      assert.equal(local.channel.complete(JSON.stringify({id, state})), true)
    }, prefs)
    assert.equal(await local.call("HasMobileEngine"), true)
    await local.call("ConnectMobile")
    const mobile = await local.call("LoadDrafts")
    assert.deepEqual(mobile.texts, [])
    assert.equal(mobile.lastSessionId, undefined)
    assert.deepEqual(await local.call("LoadSessionSeen"), {scope: mobile.scope, baseline: null, seen: {}})
    assert.deepEqual(await local.call("LoadWorkspaceSelection"), {scope: mobile.scope, workspaceId: "", canImport: true})
    assert.deepEqual(await local.call("LoadSessionFolders"), {scope: mobile.scope, folders: [], sort: "activity", canImport: true})
    const draftText = () => local.call("PreviewLegacyDraft", mobile.scope, "")
    assert.equal(await draftText(), "")
    picked = JSON.stringify({"flutter.chat_drafts_v1": JSON.stringify({
      new: {t: "Unsent", at: 1}, other: {t: "Excluded", at: 2},
    })})
    assert.equal(await draftText(), "Unsent")
    assert.deepEqual((await local.call("LoadDrafts")).texts, [])
    assert.deepEqual(fs.readdirSync(cacheDir), [])
    picked = ""
    const versions = () => local.call("PreviewLegacyReplyVersions", mobile.scope)
    assert.equal(await versions(), null)
    picked = JSON.stringify({"flutter.reply.versions.computer.this": JSON.stringify({forks: []})})
    await assert.rejects(versions(), /reply-import\/invalid-file/)
    assert.deepEqual(fs.readdirSync(cacheDir), [])
    await assert.rejects(local.call("ApplyLegacyReplyVersions", mobile.scope, "stale"), /drawer\/expired/)
    picked = ""
    const layout = () => local.call("PreviewLegacyWorkspaceOrganization", mobile.scope)
    assert.equal(await layout(), null)
    const {workspace} = await local.call("Tool", "workspace/create", {request: {path: cacheDir}})
    const {workspaceId} = workspace
    const organization = {pinned: [workspaceId], groups: {[workspaceId]: "private-group"}}
    picked = JSON.stringify({"flutter.workspaces.local.local": JSON.stringify({...organization, recent: ["/old"]})})
    const summary = await layout()
    assert.deepEqual(summary, {previewId: summary.previewId, pinned: 1, grouped: 1, skipped: 0})
    assert.deepEqual(fs.readdirSync(cacheDir), [])
    assert.equal((await local.call("LoadWorkspaceSelection")).organization, undefined)
    assert.deepEqual(await local.call("ApplyLegacyWorkspaceOrganization", mobile.scope, summary.previewId), organization)
    assert.deepEqual((await local.call("LoadWorkspaceSelection")).organization, organization)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from("private-group")), false)
    await local.call("Tool", "workspace/delete", {request: {workspaceId}})
    picked = ""
    const unread = () => local.call("PreviewLegacyUnread", mobile.scope)
    assert.equal(await unread(), null)
    picked = JSON.stringify({"flutter.drawer.seen.computer.this": JSON.stringify({baseline: 10, seen: {}})})
    await assert.rejects(unread(), /unread-import\/invalid-file/)
    picked = JSON.stringify({"flutter.drawer.seen.local.local": JSON.stringify({baseline: 10, seen: {}})})
    assert.deepEqual(await unread(), {previewId: "", unread: 0})
    assert.deepEqual(fs.readdirSync(cacheDir), [])
    await assert.rejects(local.call("ApplyLegacyUnread", mobile.scope, "stale"), /drawer\/expired/)
    picked = ""
    const preview = () => local.call("PreviewLegacySessionFolders", mobile.scope)
    assert.equal(await preview(), null)
    picked = "{}"
    await assert.rejects(preview(), /drawer\/invalid-file/)
    const id = await local.call("CreateWithPreset", await local.call("PromptConnection"), process.env.HOME, "", "minimal")
    picked = JSON.stringify({"flutter.drawer.view.local.local": JSON.stringify({
      sort: "created", folders: [{id: "old", name: "private-list", sessions: [id, "unknown"]}],
    }), other: "ignored-value"})
    const stats = await preview()
    assert.deepEqual(stats, {previewId: stats.previewId, folders: 1, sessions: 1, skipped: 1, masked: 0, sort: "created"})
    assert.deepEqual(fs.readdirSync(cacheDir), [])
    assert.deepEqual((await local.call("LoadSessionFolders")).folders, [])
    await local.call("ApplyLegacySessionFolders", mobile.scope, stats.previewId, false)
    const applied = await local.call("LoadSessionFolders")
    assert.equal(applied.sort, "activity")
    assert.equal(applied.folders[0].name, "private-list")
    assert.notEqual(applied.folders[0].id, "old")
    assert.deepEqual(applied.folders[0].sessionIds, [id])
    await assert.rejects(preview(), /drawer\/not-empty/)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from("private-list")), false)
    await local.call("SaveDrafts", mobile.scope, [{id: "", text: "phone"}])
    local.channel.close()

    const restored = document()
    await restored.call("Connect", launch)
    const after = await restored.call("LoadDrafts")
    assert.notEqual(before.scope, after.scope)
    assert.deepEqual(after.texts, changes)
    assert.equal(after.lastSessionId, selected)
    await assert.rejects(restored.call("SaveLastSession", before.scope, ""), /dsh\/disconnected/)
    await restored.call("SaveLastSession", after.scope, "")
    assert.equal((await restored.call("LoadDrafts")).lastSessionId, undefined)
    assert.deepEqual(await restored.call("LoadSessionSeen"), {...bookmark, scope: after.scope})
    assert.deepEqual(await restored.call("LoadWorkspaceSelection"), {...project, scope: after.scope})
    assert.deepEqual(await restored.call("LoadSessionFolders"), {...folders, scope: after.scope})
    await assert.rejects(restored.call("SaveSessionFolders", folders), /dsh\/disconnected/)
    await assert.rejects(restored.call("SaveWorkspaceSelection", project), /dsh\/disconnected/)
    await assert.rejects(restored.call("SaveSessionSeen", bookmark), /dsh\/disconnected/)
    await assert.rejects(restored.call("SaveDrafts", before.scope, changes), /dsh\/disconnected/)
    const bytes = fs.readFileSync(fixture.vaultPath)
    bytes[bytes.length - 1] ^= 1
    fs.writeFileSync(fixture.vaultPath, bytes)
    await assert.rejects(restored.call("LoadDrafts"), /^Error: vault\/unavailable$/)
    await assert.rejects(restored.call("SaveDrafts", after.scope, changes), /^Error: vault\/unavailable$/)
    assert.ok(bytes.equals(fs.readFileSync(fixture.vaultPath)))
  })

  test("retiring an ArkWeb document during HUKS encryption prevents publication", {timeout: 10000}, async t => {
    const {document, fixture} = await drafts(t)
    const retired = document()
    await retired.call("Connect", launch)
    const {scope} = await retired.call("LoadDrafts")
    const entered = Promise.withResolvers(), release = Promise.withResolvers()
    fixture.change({beforeFinish: async ({encrypt}) => {
      if (encrypt) { entered.resolve(); await release.promise }
    }})
    void retired.call("SaveDrafts", scope, [{id: "", text: "pending"}])
    await entered.promise
    retired.channel.close()
    release.resolve()
    const current = document()
    await current.call("Connect", launch)
    assert.deepEqual((await current.call("LoadDrafts")).texts, [])
    assert.equal(fs.existsSync(fixture.vaultPath), false)
  })

  test("agent preset defaults are bound to the connected registry", {timeout: 15000}, async t => {
    const {call} = open(t)
    await call("Connect", launch)
    const generation = await call("PromptConnection")
    const initial = await call("ReadAgentPresets", generation)
    const active = state => state.presets.find(item => item.isDefault)?.id
    assert.equal(initial.writable, true)
    assert.equal(initial.custom, false)
    const doc = await call("ReadAgentPreset", generation, "minimal")
    assert.equal(typeof doc, "string")
    assert.ok(doc.length)
    const next = await call("SetDefaultAgentPreset", generation, initial.revision, "minimal", false)
    assert.equal(active(next), "minimal")
    const restored = await call("SetDefaultAgentPreset", generation, next.revision, "", true)
    assert.equal(restored.custom, false)
    assert.equal(active(restored), active(initial))
  })

  test("custom model routes use separate profile and credential receipts", {timeout: 15000}, async t => {
    const server = require("node:http").createServer((req, res) => {
      if (req.url !== "/v1/models" || req.headers.authorization) {
        res.writeHead(400).end()
        return
      }
      res.setHeader("Content-Type", "application/json")
      res.end(JSON.stringify({data: [{id: "harbor"}]}))
    })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    t.after(() => server.close())
    const {call} = open(t)
    await call("Connect", launch)
    const generation = await call("PromptConnection")
    const current = await call("Providers", generation)
    const api = "openai-completions"
    const address = `http://127.0.0.1:${server.address().port}/v1`
    const found = await call("DiscoverProvider", generation, api, address, "")
    assert.equal(found.models[0].id, "harbor")
    const created = await call("CreateProvider", generation, current.revision, {name: "Harbor", api, ...found})
    const id = created.createdId
    const profile = view => view.providers.find(p => p.id === id)
    assert.equal(profile(created).configured, false)
    const configured = await call("SetProviderKey", generation, created.revision, id, crypto.randomUUID())
    assert.equal(profile(configured).configured, true)
    const cleared = await call("RemoveProviderKey", generation, configured.revision, id)
    assert.equal(profile(cleared).configured, false)
    const after = await call("RemoveProvider", generation, cleared.revision, id)
    assert.equal(profile(after), undefined)
    await call("Disconnect")
  })

  test("MCP settings stay disabled until an explicit action", {timeout: 15000}, async t => {
    let requests = 0
    const server = require("node:http").createServer((req, res) => {
      requests++
      res.writeHead(503).end()
    })
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve))
    t.after(() => server.close())
    const {call} = open(t)
    await call("Connect", launch)
    const generation = await call("PromptConnection")
    const name = "local-ark"
    const current = await call("MCPSettings", generation)
    const origin = "http://127.0.0.1:" + server.address().port
    const saved = await call("CreateMCPServer", generation, current.revision, name, origin + "/mcp")
    assert.deepEqual(saved.servers, [{name, origin, enabled: false}])
    assert.equal(requests, 0)
    const result = await call("ProbeMCPServer", generation, name)
    assert.equal(result.ok, false)
    assert.equal("message" in result, false)
    assert.ok(requests > 0)
    const active = await call("SetMCPServerEnabled", generation, saved.revision, name, true)
    assert.equal(active.servers[0].enabled, true)
    await call("RestartMCPServer", generation, name)
    const off = await call("SetMCPServerEnabled", generation, active.revision, name, false)
    const after = await call("RemoveMCPServer", generation, off.revision, name)
    assert.deepEqual(after.servers, [])
    await call("Disconnect")
  })

  test("runtime preferences use the current host revision and restore its default", {timeout: 15000}, async t => {
    const {call} = open(t)
    await call("Connect", launch)
    const initial = await call("ReadRuntimeSettings")
    const cap = snapshot => snapshot.fields.find(f => f.key === "maxParallelToolCalls")
    const {namespace, key, revision, value} = cap(initial)
    const edit = {namespace, key, revision, reset: false, value: value === 3 ? 4 : 3}
    const after = await call("EditRuntimeSetting", initial.connection, edit)
    assert.equal(cap(after).value, edit.value)
    await assert.rejects(call("EditRuntimeSetting", initial.connection, edit), /settings\/conflict/)
    const reset = {...edit, reset: true, revision: cap(after).revision, value: null}
    const restored = await call("EditRuntimeSetting", initial.connection, reset)
    assert.equal(cap(restored).value, value)
    assert.equal(cap(restored).custom, false)
    await call("Disconnect")
  })

  test("native picker receives reviewed files, never a page-provided destination", {timeout: 30000}, async t => {
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "cache-"))
    const stage = path.join(cacheDir, "dsh-document-export")
    const files = new Map()
    let result = "saved"
    const {call} = document(null, {cacheDir, async save(name, current) {
      assert.ok(current())
      assert.equal(name, path.basename(name))
      files.set(name, fs.readFileSync(path.join(stage, name)))
      return result
    }})
    assert.equal(await call("SaveConversation", "reviewed"), true)
    assert.equal(files.get("DSH Go.txt").toString(), "reviewed")
    const entry = {type: "user", t: 0, text: "Hi"}
    const draft = {title: "read back", start: "2026-06-15T01:23:00Z", entries: [entry]}
    assert.equal(await call("SaveReplay", draft), true)
    const replay = await call("DecodeReplay", files.get("DSH Go.dshgo").toString())
    assert.equal(replay.title, draft.title)
    assert.equal(replay.entries[0].text, entry.text)
    await call("Connect", launch)
    const workspace = fs.mkdtempSync(path.join(process.env.HOME, "workspace-"))
    const id = await call("Create", workspace, "")
    fs.mkdirSync(path.join(workspace, ".git"))
    fs.writeFileSync(path.join(workspace, ".git", "HEAD"), "ref: refs/heads/topic")
    fs.writeFileSync(path.join(workspace, ".git", "config"), '[remote "origin"]\nurl = git@github.com:fixture/demo.git')
    const checkout = await call("ReadPullRequest", id, "")
    assert.equal(checkout.branch, "topic")
    assert.equal(checkout.repo, "fixture/demo")
    assert.equal(checkout.result, undefined)
    assert.equal(checkout.canLogin, false)
    await assert.rejects(call("PullAccount", "login", "", true), /ohos\/unsupported/)
    const data = Buffer.alloc(1024 * 1024 + 17, 0xfe)
    fs.writeFileSync(path.join(workspace, "数据.bin"), data)
    assert.equal(await call("DownloadFile", id, "数据.bin"), true)
    assert.ok(data.equals(files.get("数据.bin")))
    assert.equal(await call("ExportSession", id), true)
    assert.equal(files.get("dsh-session-" + id + ".zip").subarray(0, 2).toString(), "PK")
    await call("Disconnect")
    result = "cancelled"
    assert.equal(await call("SaveConversation", "cancelled"), false)
    result = "share/write"
    await assert.rejects(call("SaveConversation", "write"), /share\/write/)
    result = "share/dialog"
    await assert.rejects(call("SaveConversation", "dialog"), /share\/dialog/)
    assert.equal(fs.existsSync(stage), false)
  })

  test("private native login reaches the isolated engine without a launch URL in the web request", {timeout: 10000}, async t => {
    const url = new URL(launch)
    const {call, channel} = open(t, raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "credentials")
      const state = {phase: "ready", port: Number(url.port), token: url.searchParams.get("token")}
      assert.ok(channel.complete(JSON.stringify({id, state})))
    })
    assert.equal(await call("ConnectMobile"), "手机 DSH")
    assert.ok(Array.isArray(await call("Sessions")))
    await call("Disconnect")
  })

  test("ArkWeb native adapter connects to an isolated DSH and relays events", {timeout: 30000}, async t => {
    const {call, event} = open(t)
    await call("Connect", launch)
    await assert.rejects(open(t).call("Sessions"), /dsh\/disconnected/)
    const generation = await call("PromptConnection")
    await assert.rejects(call("CreateNewChat", "stale", process.env.HOME, "", "minimal"), /dsh\/disconnected/)
    const fallback = await call("CreateNewChat", generation, process.env.HOME, "ws-gone", "ops-ptc")
    assert.equal(fallback.workspaceFallback, true)
    assert.equal(fallback.missingPreset, "ops-ptc")
    assert.ok(fallback.usedPreset && fallback.sessionId)
    assert.ok((await call("Sessions")).some(session => session.sessionId === fallback.sessionId && session.cwd === process.env.HOME))
    const id = await call("CreateWithPreset", generation, process.env.HOME, "", "minimal")
    const created = await call("SessionCreatedAt", generation, [id])
    assert.ok(created[id] > 0)
    await assert.rejects(call("SessionCreatedAt", "stale", [id]), /dsh\/disconnected/)
    assert.ok(id)
    await call("ApplyChatOption", generation, id, {permission: "workspace-write"})
    await assert.rejects(call("ApplyChatOption", generation, id, {permission: "not-a-preset"}), /dsh\/chat-permission-failed/)
    assert.ok((await call("Sessions")).some(session => session.sessionId === id))
    const request = {sessionId: id}
    const archived = await call("Tool", "workspace/archiveSession", {request})
    assert.ok(archived.archivedSessionIds.includes(id))
    await assert.rejects(call("UnarchiveSession", "stale", id), /dsh\/disconnected/)
    await call("UnarchiveSession", generation, id)
    const baseline = event("tool:work")
    await call("Subscribe", "work", "workspace/follow", {})
    const frame = (await baseline).value
    assert.equal(frame.type, "baseline")
    assert.ok(!frame.value.archivedSessionIds.includes(id))
    await assert.rejects(call("CanDelete"), /ohos\/unsupported/)
    await assert.rejects(call("Delete", id), /ohos\/unsupported/)
    await assert.rejects(call("CanDelete", "stale"), /dsh\/disconnected/)
    await assert.rejects(call("Delete", "stale", id), /dsh\/disconnected/)
    await assert.rejects(call("ArchiveSessions", "stale", "old", [id]), /dsh\/disconnected/)
    await assert.rejects(call("SetSessionsPinned", "stale", [id], true), /dsh\/disconnected/)
    for (const pin of [true, false]) {
      assert.equal(await call("SetSessionsPinned", generation, [id], pin), 1)
      const stream = "pins-" + pin
      const read = event("tool:" + stream)
      await call("Subscribe", stream, "workspace/follow", {})
      const next = (await read).value
      assert.equal(next.type, "baseline")
      assert.equal((next.value.pinnedSessionIds ?? []).includes(id), pin)
      await call("Unsubscribe", stream)
    }
    await call("Unsubscribe", "work")
    await assert.rejects(call("Watch", id, -1), /ohos\/unsupported/)
    await assert.rejects(call("Unwatch"), /ohos\/unsupported/)
    const chat = event("chat", "snapshot")
    await call("Watch", id, -1, generation)
    const snapshot = await chat
    assert.equal(snapshot.type, "snapshot")
    assert.equal(snapshot.sessionId, id)
    await assert.rejects(call("Watch", id, -1, "stale"), /dsh\/disconnected/)
    await call("Unwatch", "stale")
    const message = ["steer", "local turn", "7781cfad-ff60-4341-a71e-d16797c96517", [], []]
    await assert.rejects(call("SendDuringTurn", id, "stale", ...message), /dsh\/disconnected/)
    // The previous turn has already ended. The Host must enqueue normally.
    assert.equal(await call("SendDuringTurn", id, snapshot.scope, ...message), "queue")
    await call("Cancel", id)
    await call("Unwatch", generation)
    await call("Disconnect")
    await assert.rejects(call("Sessions"), /dsh\/disconnected/)
  })

  test("ArkWeb saves only reviewed profile fields and imports the file and code", {timeout: 15000}, async t => {
    const {document} = await drafts(t)
    const cacheDir = fs.mkdtempSync(path.join(process.env.HOME, "profile-"))
    t.after(() => fs.rmSync(cacheDir, {recursive: true, force: true}))
    const stage = path.join(cacheDir, "dsh-document-export")
    const chosen = path.join(cacheDir, "selected.dshgo")
    const {call} = document(null, {cacheDir, async save(name, current) {
      assert.ok(current())
      assert.equal(name, "DSH Go Profile.dshgo")
      fs.copyFileSync(path.join(stage, name), chosen, fs.constants.COPYFILE_EXCL)
      return "saved"
    }})
    await call("Connect", launch)
    const fixture = fs.readFileSync(path.join(__dirname, "../../internal/desktop/testdata/profile.dshgo"), "utf8")
    const initial = await call("PreviewProfile", fixture)
    const theme = initial.changes.filter(item => item.namespace === "ui-theme")
    assert.equal(theme.length, 2)
    const apply = async (preview, rows) => {
      const result = await call("ApplyProfile", preview.id, rows.map(row => row.id))
      assert.deepEqual(result, [{namespace: "ui-theme", status: "applied", count: rows.length}])
    }
    // The native tests share a temporary DSH. Restore its prior values using
    // the v1 wire format, independently of the export paths under test.
    const original = Object.fromEntries(theme.map(item => [item.path[0], item.current]))
    const body = Buffer.from(JSON.stringify({v: 1, kind: "profile", settings: {"ui-theme": original}}))
    const compressed = require("node:zlib").deflateRawSync(body).toString("base64url")
    const sum = require("node:crypto").createHash("sha256").update(body).digest().subarray(0, 6).toString("base64url")
    const restore = async () => {
      const preview = await call("PreviewProfile", compressed + "." + sum)
      assert.equal(preview.skipped, 0)
      if (preview.changes.length) await apply(preview, preview.changes)
    }
    try {
      await apply(initial, theme)
      const {connection, fields} = await call("ReadProfileExport")
      const appearance = fields.filter(item => item.namespace === "ui-theme")
      assert.ok(appearance.some(item => item.field === "fontSize" && item.value === 16))
      const selected = appearance.find(item => item.field === "preference")
      assert.ok(selected?.value === "dark")
      const selection = {connection, fields: [selected]}
      const code = await call("ProfileCode", selection)
      assert.ok(typeof code === "string" && !code.startsWith("{"))
      assert.equal(await call("SaveProfile", selection), true)
      assert.equal(fs.existsSync(stage), false)
      const file = fs.readFileSync(chosen, "utf8")
      assert.ok(file.startsWith("{"))
      await restore()
      const verify = async input => {
        const preview = await call("PreviewProfile", input)
        assert.equal(preview.skipped, 0)
        assert.equal(preview.changes.length, 1)
        const [change] = preview.changes
        assert.ok(change.namespace === "ui-theme" && change.value === "dark")
        assert.deepEqual(change.path, ["preference"])
        return preview
      }
      await verify(file)
      const inline = await verify(code)
      await apply(inline, inline.changes)
      assert.equal((await call("PreviewProfile", file)).changes.length, 0)
    } finally {
      await restore()
      await call("Disconnect")
    }
  })
}
