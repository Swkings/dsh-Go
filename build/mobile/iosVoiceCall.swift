import Foundation

// VPIO delivers arbitrary frame sizes off the main thread. An interval can
// end during conversion, so the tap supplies the interval it observed first.
final class WailsVoicePackets: @unchecked Sendable {
  private let lock = NSLock()
  private var interval = 0
  private var bytes = Data()

  var listening: Int { lock.withLock { interval } }

  func reset(_ number: Int = 0) {
    lock.withLock {
      interval = number
      bytes = Data()
    }
  }

  func append(_ pcm: Data, to number: Int) {
    lock.withLock {
      // A stalled consumer is disconnected after two seconds. Never retain
      // additional microphone data if the main queue is stalled too.
      guard interval == number, interval != 0, bytes.count < 64_000 else { return }
      bytes.append(pcm)
    }
  }

  func next() -> Data? {
    lock.withLock {
      guard bytes.count >= 3200 else { return nil }
      let packet = bytes.prefix(3200)
      bytes.removeFirst(3200)
      return packet
    }
  }
}

protocol WailsVoiceInput: AnyObject {
  func start() throws
  func stop()
}

@MainActor
final class WailsVoiceCall {
  enum Page { case active, inactive, background, lost }
  typealias Permit = (@escaping (Bool) -> Void) -> Void
  typealias MakeInput = (WailsVoicePackets, @escaping () -> Void) -> WailsVoiceInput

  private final class Call {
    let id: String
    let background: Bool
    let packets = WailsVoicePackets()
    var granted = false
    var audio: WailsVoiceInput?
    var ready = false
    var muted = false
    var interval = 0
    var valid = false
    var waiting = false
    var deadline = 0.0
    var check = 0.0
    var answered = true
    var timer: Timer?

    init(_ id: String, background: Bool) {
      self.id = id
      self.background = background
    }
  }

  private var current: Call?
  var busy: Bool { current != nil }
  var backgroundActive: Bool { current?.ready == true && current?.background == true }
  private let acquire: () -> Bool
  private let page: () -> Page
  private let permit: Permit
  private let make: MakeInput
  private let active: (Bool) -> Void
  private let send: (String) -> Void
  private let now: () -> TimeInterval

  init(acquire: @escaping () -> Bool, page: @escaping () -> Page, permit: @escaping Permit,
       make: @escaping MakeInput, active: @escaping (Bool) -> Void, send: @escaping (String) -> Void,
       now: @escaping () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }) {
    self.acquire = acquire
    self.page = page
    self.permit = permit
    self.make = make
    self.active = active
    self.send = send
    self.now = now
  }

  func run(_ command: String) {
    let parts = command.split(separator: ":", omittingEmptySubsequences: false)
    guard parts.count == 2 || parts.count == 3 else { return }
    let op = parts[0], id = String(parts[1])
    if op == "foreground" || op == "start" {
      guard parts.count == 2, id.utf8.count == 32,
            id.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
            current?.id != id else { return }
      guard !busy, acquire() else { return send("cancel:" + id) }
      let call = Call(id, background: op == "start")
      current = call
      permit { [weak self, weak call] granted in
        guard let self, let call, self.current === call else { return }
        guard granted else { return self.end("denied") }
        call.granted = true
        self.refresh()
      }
      return
    }
    guard let call = current, call.id == id else { return }
    if op == "stop" { return end(nil) }
    guard call.ready, usable(call) else { return }
    switch op {
    case "alive": call.answered = true
    case "mute", "unmute":
      call.muted = op == "mute"
      if call.muted {
        call.packets.reset()
        call.waiting = false
        call.valid = false
      }
      send((call.muted ? "muted:" : "unmuted:") + id)
    default:
      guard parts.count == 3, let number = Int(parts[2]), number > 0 else { return }
      switch op {
      case "listen", "idle":
        let listen = op == "listen"
        guard number > call.interval, !listen || !call.muted else { return }
        call.interval = number
        call.waiting = false
        call.deadline = now() + 2
        if listen { call.valid = false }
        call.packets.reset(listen ? number : 0)
      case "ack":
        guard number == call.interval, call.waiting else { return }
        call.waiting = false
        call.deadline = now() + 2
        pump(call)
      case "confirm":
        guard number == call.interval, !call.muted, call.valid,
              call.packets.listening == 0 else { return end() }
        send("confirmed:\(id):\(number)")
      default: break
      }
    }
  }

  // A system permission sheet briefly deactivates the original window.
  // Approval never grants a start from the background or a replacement page.
  func refresh() {
    guard let call = current else { return }
    if call.ready { return pump(call) }
    switch page() {
    case .inactive: return
    case .background, .lost: return end()
    case .active: break
    }
    guard call.granted, call.audio == nil else { return }
    let audio = make(call.packets) { [weak self, weak call] in
      guard let self, let call, self.current === call else { return }
      self.end()
    }
    call.audio = audio
    do { try audio.start() } catch {
      if current === call { end() }
      return
    }
    guard current === call else { return }
    guard page() == .active else { return end() }
    call.ready = true
    call.check = now() + 5
    let timer = Timer(timeInterval: 0.05, repeats: true) { [weak self, weak call] _ in
      MainActor.assumeIsolated {
        guard let self, let call, self.current === call else { return }
        self.pump(call)
      }
    }
    call.timer = timer
    RunLoop.main.add(timer, forMode: .common)
    active(true)
    send("ready:" + call.id)
  }

  private func usable(_ call: Call) -> Bool {
    let state = page()
    guard state != .lost, state == .active || call.background,
          call.packets.listening == 0 || now() < call.deadline,
          call.answered || now() < call.check else {
      end()
      return false
    }
    return true
  }

  private func pump(_ call: Call) {
    guard usable(call) else { return }
    let time = now()
    if time >= call.check {
      call.answered = false
      call.check = time + 5
      send("check:" + call.id)
    }
    guard !call.waiting, let data = call.packets.next() else { return }
    call.waiting = true
    call.valid = true
    call.deadline = time + 2
    send("pcm:\(call.id):\(call.interval):" + data.base64EncodedString())
  }

  func end(_ reason: String? = "cancel") {
    guard let call = current else { return }
    current = nil
    call.timer?.invalidate()
    call.packets.reset()
    if call.ready { active(false) }
    call.audio?.stop()
    if let reason { send(reason + ":" + call.id) }
  }
}
