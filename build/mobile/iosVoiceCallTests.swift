import Foundation

private final class Input: WailsVoiceInput {
  let packets: WailsVoicePackets
  let interrupt: () -> Void
  var fail = false
  var stopped = false

  init(_ packets: WailsVoicePackets, _ interrupt: @escaping () -> Void) {
    self.packets = packets
    self.interrupt = interrupt
  }

  func start() throws { if fail { throw CocoaError(.fileReadUnknown) } }
  func stop() {
    precondition(!stopped)
    stopped = true
  }
}

@main @MainActor
enum VoiceCallTests {
  static func main() {
    var visible = WailsVoiceCall.Page.active
    var grant: ((Bool) -> Void)?
    var input: Input!
    var fail = false
    var now = 0.0
    var events: [String] = []
    var active = false
    let owner = WailsVoiceCall(acquire: { visible == .active }, page: { visible },
      permit: { grant = $0 }, make: { packets, interrupted in
        input = Input(packets, interrupted)
        input.fail = fail
        return input
      }, active: {
        precondition(active != $0)
        active = $0
      }, send: { events.append($0) }, now: { now })

    let id = String(repeating: "a", count: 32)
    let old = String(repeating: "b", count: 32)
    func command(_ op: String, _ serial: Int? = nil) {
      owner.run(op + ":" + id + (serial.map { ":\($0)" } ?? ""))
    }
    func expect(_ op: String, _ extra: String = "") {
      precondition(events.removeFirst() == op + ":" + id + extra)
    }
    func begin(_ background: Bool = true) {
      command(background ? "start" : "foreground")
      grant!(true)
      expect("ready")
      precondition(owner.backgroundActive == background && active)
    }
    func cancelled() {
      expect("cancel")
      precondition(events.isEmpty && !owner.busy && !active && !owner.backgroundActive && input.stopped)
    }
    func go(_ state: WailsVoiceCall.Page) {
      visible = state
      owner.refresh()
    }

    // No permission dialog from a background page. A late result must not
    // attach to its replacement, even when both used the same permission UI.
    go(.background)
    command("start")
    expect("cancel")
    precondition(grant == nil)
    go(.active)
    owner.run("start:" + old)
    let late = grant!
    go(.background)
    precondition(events.removeFirst() == "cancel:" + old)
    go(.active)
    command("foreground")
    late(true)
    precondition(input == nil && events.isEmpty)
    grant!(false)
    expect("denied")
    command("start")
    command("stop")
    grant!(true)
    precondition(!owner.busy && input == nil)
    command("foreground")
    go(.inactive)
    grant!(true)
    precondition(input == nil)
    go(.active)
    expect("ready")
    precondition(!owner.backgroundActive)
    go(.background)
    cancelled()
    go(.active)
    fail = true
    command("start")
    grant!(true)
    cancelled()
    fail = false

    // Only an authorized open graph can keep the engine running. A new
    // window or audio lease loss is terminal, even for a background call.
    begin()
    go(.background)
    precondition(owner.backgroundActive && active)
    owner.run("stop:" + old)
    owner.run("listen:" + old + ":1")
    precondition(input.packets.listening == 0 && events.isEmpty)
    go(.lost)
    cancelled()
    let revoked = input.interrupt
    go(.active)
    begin()
    revoked()
    precondition(owner.busy)
    input.interrupt()
    cancelled()
    input.interrupt()
    go(.active)
    precondition(!owner.busy && events.isEmpty)

    // Five PCM16 frames per packet, one in flight. A stale tap callback,
    // partial tail and a late acknowledgement cannot cross the mute boundary.
    begin()
    command("listen", 1)
    let frames = input.packets
    let block = Data((0..<3200).map { UInt8(truncatingIfNeeded: $0) })
    frames.append(block.prefix(719), to: 1)
    owner.refresh()
    precondition(events.isEmpty)
    frames.append(block.suffix(3200 - 719) + block + block.prefix(800), to: 1)
    owner.refresh()
    expect("pcm", ":1:" + block.base64EncodedString())
    command("ack", 2)
    owner.refresh()
    precondition(events.isEmpty)
    command("ack", 1)
    expect("pcm", ":1:" + block.base64EncodedString())
    command("idle", 2)
    command("confirm", 2)
    command("confirm", 2)
    expect("confirmed", ":2")
    expect("confirmed", ":2")
    command("mute")
    expect("muted")
    command("listen", 3)
    precondition(frames.listening == 0)
    command("unmute")
    expect("unmuted")
    command("confirm", 2)
    cancelled()

    begin()
    command("listen", 1)
    input.packets.append(block, to: 1)
    command("idle", 2)
    command("listen", 3)
    command("idle", 2)
    input.packets.append(block, to: 1)
    input.packets.append(block.prefix(3199), to: 3)
    owner.refresh()
    precondition(events.isEmpty)
    input.packets.append(Data(block.suffix(1)), to: 3)
    owner.refresh()
    expect("pcm", ":3:" + block.base64EncodedString())
    command("ack", 1)
    now += 2
    command("ack", 3)
    cancelled()

    // Both a silent graph and a muted renderer that stops responding end
    // the call without any command from the WebView.
    begin(false)
    command("listen", 1)
    now += 2
    owner.refresh()
    cancelled()
    begin()
    command("mute")
    expect("muted")
    go(.background)
    now += 5
    owner.refresh()
    expect("check")
    command("alive")
    now += 5
    owner.refresh()
    expect("check")
    now += 5
    owner.refresh()
    cancelled()
    go(.active)
    begin()
    // Let the production run-loop timer, rather than an explicit refresh,
    // deliver one block from the actual packet buffer.
    command("listen", 1)
    input.packets.append(block, to: 1)
    let deadline = Date(timeIntervalSinceNow: 2)
    while events.isEmpty && Date() < deadline {
      RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.02))
    }
    expect("pcm", ":1:" + block.base64EncodedString())
    command("stop")
    precondition(input.stopped && events.isEmpty && !owner.busy && !active)
  }
}
