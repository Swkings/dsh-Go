import Foundation

// The only substituted input is the microphone. Exercise the same permission,
// timer, release and one-shot receipt owner as both Wails iOS packages.
private final class Input: RecordingInput {
  let event: ([String: Any]) -> Void
  var finish: ((Data?) -> Void)?
  var discarded = false

  init(_ event: @escaping ([String: Any]) -> Void) { self.event = event }
  func start() throws {}
  func discard() { discarded = true }
  func finishWave(_ result: @escaping (Data?) -> Void) {
    precondition(finish == nil)
    finish = result
  }
}

@main
enum RecorderTests {
  static func main() {
    var foreground = true, busy = false
    var permission: ((Bool) -> Void)?
    var input: Input?
    let owner = WailsRecorder(foreground: { foreground }, permission: { done in permission = done }) { seconds, emit in
      guard !busy else { throw CocoaError(.fileReadNoPermission) }
      let mic = Input(emit)
      input = mic
      return mic
    }
    var replies: [(String, Int, Data?)] = []
    func send(_ action: String, _ id: String = "a") {
      owner.run(action, id: id, seconds: action == "start" ? 1 : 0) { replies.append(($0, $1, $2)) }
    }
    func check(_ error: String = "", length: Int = 0, wave: Data? = nil) {
      precondition(replies.removeFirst() == (error, length, wave))
    }
    func begin() {
      send("start")
      permission!(true)
      check()
    }

    let interrupted = "speech/interrupted"
    let bytes = Data(repeating: 1, count: 9644)
    foreground = false
    send("start")
    check(interrupted)
    precondition(permission == nil)
    foreground = true
    send("start")
    permission!(false)
    check("speech/permission-denied")
    send("start")
    let late = permission!
    send("cancel")
    check(interrupted)
    check()
    send("start")
    late(true)
    precondition(input == nil && replies.isEmpty)
    foreground = false
    permission!(true)
    precondition(input == nil && replies.isEmpty)
    foreground = true
    owner.activate()
    check()
    send("start", "b")
    check("speech/busy")
    send("cancel", "b")
    check()
    send("take")
    check(interrupted)
    precondition(!input!.discarded)
    send("stop")
    let sealed = input!.finish!
    owner.discard()
    check(interrupted)
    precondition(input!.discarded)
    begin()
    sealed(bytes)
    precondition(replies.isEmpty)
    input!.event(["type": "error"])
    precondition(input!.discarded)
    send("stop")
    check(interrupted)

    busy = true
    send("start")
    permission!(true)
    check("speech/busy")
    busy = false
    begin()
    send("stop")
    input!.finish!(Data(count: 9642))
    check("speech/invalid-audio")

    for automatic in [true, false] {
      begin()
      if automatic { input!.event(["type": "limit"]) }
      else { send("stop") }
      input!.finish!(bytes)
      if automatic {
        send("take")
        check(interrupted)
        send("stop")
      }
      check(length: bytes.count)
      send("take", "b")
      check(interrupted)
      send("take")
      check(length: bytes.count, wave: bytes)
      send("take")
      check(interrupted)
    }
    begin()
    send("stop")
    input!.finish!(bytes)
    check(length: bytes.count)
    send("reset")
    check()
    send("take")
    check(interrupted)

    // No WebView timer or audio tap arrives. The native deadline still stops capture.
    begin()
    RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.02))
    precondition(input!.finish == nil)
    RunLoop.main.run(until: Date(timeIntervalSinceNow: 1.2))
    send("stop")
    input!.finish!(bytes)
    check(length: bytes.count)
    foreground = false
    send("take")
    check(interrupted)
    foreground = true
    send("take")
    check(interrupted)
    precondition(replies.isEmpty)
  }
}
