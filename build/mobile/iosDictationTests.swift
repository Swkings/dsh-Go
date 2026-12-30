import Foundation

private final class Input: DictationInput {
  let event: ([String: Any]) -> Void
  var ended = false
  var discarded = false
  init(_ event: @escaping ([String: Any]) -> Void) { self.event = event }
  func start() throws {}
  func finishRecognition() { precondition(!ended); ended = true }
  func discard() { discarded = true }
}

@main
enum DictationTests {
  static func main() {
    var active = true, blocked = false, route = "device"
    var microphone: ((Bool) -> Void)?, speech: ((Bool) -> Void)?
    var input: Input?
    var replies: [(UInt, Int32, String)] = []
    let owner = WailsDictation(foreground: { active }, available: { !blocked }, probe: { language in
      precondition(language == "zh-CN")
      return (route, { event in
        let source = Input(event)
        input = source
        return source
      })
    }, microphone: { microphone = $0 }, speech: { speech = $0 },
       reply: { replies.append(($0, $1, $2)) })
    func send(_ ticket: UInt, _ action: String, id: String = "a") {
      owner.run(ticket, action, id, "zh-CN")
    }
    func expect(_ ticket: UInt, _ kind: Int32, _ text: String) {
      precondition(replies.removeFirst() == (ticket, kind, text))
    }
    func begin(_ ticket: UInt) {
      send(ticket, route)
      microphone!(true)
      speech!(true)
      expect(ticket, 1, "")
    }
    send(1, "probe")
    expect(1, 0, "device")
    precondition(microphone == nil && speech == nil && input == nil)
    send(2, "apple")
    expect(2, -1, "speech/target-changed")
    send(3, "device")
    microphone!(false)
    expect(3, -1, "speech/permission-denied")
    precondition(speech == nil)
    send(4, "device")
    microphone!(true)
    speech!(false)
    expect(4, -1, "speech/dictation-denied")
    send(5, "device")
    let stale = microphone!
    send(0, "cancel")
    expect(5, -1, "speech/interrupted")
    send(6, "device")
    stale(true)
    microphone!(true)
    route = "apple"
    speech!(true)
    expect(6, -1, "speech/target-changed")
    precondition(input == nil)
    send(7, "apple")
    active = false
    owner.deactivate()
    microphone!(true)
    precondition(owner.busy && replies.isEmpty)
    active = true
    owner.activate()
    speech!(true)
    expect(7, 1, "")
    let old = input!
    old.event(["type": "partial", "text": "第一段"])
    expect(7, 1, "第一段")
    send(8, "finish")
    expect(8, 0, "")
    precondition(old.ended && owner.busy)
    old.event(["type": "final", "text": "最终结果"])
    old.event(["type": "end"])
    expect(7, 0, "最终结果")
    precondition(!owner.busy && old.discarded)
    begin(9)
    send(0, "cancel", id: "other")
    old.event(["type": "final", "text": "stale"])
    send(10, "apple", id: "other")
    expect(10, -1, "speech/busy")
    owner.deactivate()
    expect(9, -1, "speech/interrupted")
    precondition(input!.discarded)
    send(11, "apple")
    microphone!(true)
    let waiting = speech!
    send(0, "reset")
    waiting(true)
    expect(11, -1, "speech/interrupted")
    blocked = true
    send(12, "apple")
    expect(12, -1, "speech/busy")
    blocked = false
    begin(13)
    input!.event(["type": "error", "code": 3])
    expect(13, -1, "speech/interrupted")
    begin(14)
    input!.event(["type": "partial", "text": "保留最近的文字"])
    expect(14, 1, "保留最近的文字")
    send(15, "finish")
    expect(15, 0, "")
    RunLoop.main.run(until: Date(timeIntervalSinceNow: 6.25))
    expect(14, 0, "保留最近的文字")
    begin(16)
    blocked = true
    RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.5))
    expect(16, -1, "speech/interrupted")
    precondition(!owner.busy && input!.discarded && replies.isEmpty)
  }
}
