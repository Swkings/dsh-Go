import Foundation
#if canImport(UIKit)
import UIKit
import WebKit
#endif

// One Wails request owns one spoken segment. Acceptance is not completion:
// only the terminal event lets Go release the ticket and start the next one.
@MainActor
final class WailsSpeech {
  private let engine: IOSCompanionVoiceEngine
  private let available: () -> Bool
  private let reply: (UInt, String) -> Void
  private var ticket: UInt?
  private var timer: Timer?

  init(engine: IOSCompanionVoiceEngine, available: @escaping () -> Bool,
       reply: @escaping (UInt, String) -> Void) {
    self.engine = engine
    self.available = available
    self.reply = reply
    engine.emit = { [weak self] event in
      guard let self, let ticket = self.ticket, event.id == String(ticket) else { return }
      switch event.type {
      case "done": self.finish(ticket, "")
      case "stopped", "error": self.finish(ticket, "speech/interrupted")
      default: break
      }
    }
  }

  func read(_ ticket: UInt, language: String, text: String) {
    guard available() else { return reply(ticket, "speech/busy") }
    stop()
    guard engine.ready(language: language) else { return reply(ticket, "speech/system-unavailable") }
    self.ticket = ticket
    engine.speak(["id": String(ticket), "text": text]) { [weak self] accepted in
      if !accepted { self?.finish(ticket, "speech/busy") }
    }
    guard self.ticket == ticket else { return }
    let timer = Timer(timeInterval: 0.25, repeats: true) { [weak self] _ in
      MainActor.assumeIsolated { self?.poll() }
    }
    self.timer = timer
    RunLoop.main.add(timer, forMode: .common)
  }

  func poll() {
    guard ticket != nil else { return }
    if available() { engine.poll() }
    else { stop() }
  }

  func stop(_ owner: UInt = 0) {
    guard let ticket, owner == 0 || owner == ticket else { return }
    engine.stop()
  }

  private func finish(_ owner: UInt, _ error: String) {
    guard ticket == owner else { return }
    ticket = nil
    timer?.invalidate()
    timer = nil
    reply(owner, error)
  }
}

#if canImport(UIKit)
private extension WailsSpeech {
  static let shared: WailsSpeech = {
    let speech = WailsSpeech(engine: .system(), available: {
      guard UIApplication.shared.isProtectedDataAvailable, let page = WailsRecorder.page else { return false }
      // The foreground WebKit call is outside the native audio coordinator.
      return page.microphoneCaptureState == .none && !WailsRecorder.shared.busy && !WailsDictation.shared.busy
    }, reply: { ticket, error in
      dsh_speech_reply(ticket, error)
    })
    for event in [UIScene.willDeactivateNotification, UIScene.didDisconnectNotification,
                  UIApplication.protectedDataWillBecomeUnavailableNotification] {
      _ = NotificationCenter.default.addObserver(forName: event, object: nil, queue: .main) { _ in
        MainActor.assumeIsolated { speech.stop() }
      }
    }
    return speech
  }()
}

@_cdecl("dsh_speech_start")
public func dshSpeechStart(_ ticket: UInt, _ language: UnsafePointer<CChar>, _ text: UnsafePointer<CChar>) {
  let lang = String(cString: language), words = String(cString: text)
  DispatchQueue.main.async { WailsSpeech.shared.read(ticket, language: lang, text: words) }
}

@_cdecl("dsh_speech_stop")
public func dshSpeechStop(_ ticket: UInt) {
  DispatchQueue.main.async { WailsSpeech.shared.stop(ticket) }
}
#endif
