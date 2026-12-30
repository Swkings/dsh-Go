import Foundation

// Drive the original engine's callback contract without AVFoundation.
// The iOS target links IOSCompanionVoiceEngine from Runner instead.
@MainActor
final class IOSCompanionVoiceEngine {
  struct Event { let type: String, id: String }
  var emit: ((Event) -> Void)?
  var accepting = true
  var current: String?
  var polls = 0

  func ready(language: String) -> Bool { language == "en-US" }

  func speak(_ args: [String: Any], reply: @escaping (Bool) -> Void) {
    precondition(current == nil && args["text"] as? String == "hello")
    if accepting { current = args["id"] as? String }
    reply(accepting)
  }

  func end(_ type: String) {
    let previous = current!
    current = nil
    emit?(Event(type: type, id: previous))
  }

  func stop() { end("stopped") }
  func poll() { polls += 1 }
}

@main
struct SpeechTests {
  @MainActor static func main() {
    let engine = IOSCompanionVoiceEngine()
    var replies: [UInt: String] = [:]
    var available = true
    let speech = WailsSpeech(engine: engine, available: { available }) { ticket, code in
      precondition(replies.updateValue(code, forKey: ticket) == nil, "duplicate completion")
    }
    func read(_ ticket: UInt) {
      speech.read(ticket, language: "en-US", text: "hello")
    }
    read(1)
    engine.emit?(.init(type: "start", id: "1"))
    engine.emit?(.init(type: "range", id: "1"))
    speech.poll()
    precondition(engine.polls == 1 && replies.isEmpty)
    engine.end("done")
    precondition(replies[1] == "")
    read(2)
    read(3)
    precondition(replies[2] == "speech/interrupted")
    speech.stop(2)
    engine.emit?(.init(type: "done", id: "2"))
    precondition(engine.current == "3" && replies[3] == nil)
    speech.stop(3)
    speech.stop(3)
    precondition(replies[3] == "speech/interrupted" && engine.current == nil)
    read(4)
    available = false
    speech.poll()
    precondition(replies[4] == "speech/interrupted" && engine.current == nil)
    read(5)
    precondition(replies[5] == "speech/busy")
    available = true
    speech.read(6, language: "ja-JP", text: "hello")
    precondition(replies[6] == "speech/system-unavailable")
    engine.accepting = false
    read(7)
    precondition(replies[7] == "speech/busy")
    engine.accepting = true
    read(8)
    engine.end("error")
    precondition(replies[8] == "speech/interrupted")
    read(9)
    speech.stop()
    precondition(replies[9] == "speech/interrupted" && engine.current == nil)
  }
}
