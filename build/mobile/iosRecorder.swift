import Foundation
#if canImport(UIKit)
import AVFoundation
import UIKit
import WebKit
#endif

protocol RecordingInput: AnyObject {
  func start() throws
  func finishWave(_ result: @escaping (Data?) -> Void)
  func discard()
}

// Main-thread ownership extends through the review step. Only a private
// take from Go can consume a reviewed WAV, and only once.
final class WailsRecorder {
  typealias Reply = (_ error: String, _ length: Int, _ wav: Data?) -> Void
  typealias Permit = (@escaping (Bool) -> Void) -> Void
  typealias MakeInput = (Int, @escaping ([String: Any]) -> Void) throws -> RecordingInput

  private final class Capture {
    let id: String
    let seconds: Int
    var reply: Reply?
    var granted = false
    var input: RecordingInput?
    var timer: Timer?
    var stopping = false
    var wave: Data?
    var reviewed = false

    init(_ id: String, _ seconds: Int, _ reply: @escaping Reply) {
      self.id = id
      self.seconds = seconds
      self.reply = reply
    }

    func answer(_ error: String = "", length: Int = 0) {
      let pending = reply
      reply = nil
      pending?(error, length, nil)
    }
  }

  private let foreground: () -> Bool
  private let permission: Permit
  private let make: MakeInput
  private var current: Capture?

  init(foreground: @escaping () -> Bool, permission: @escaping Permit, make: @escaping MakeInput) {
    self.foreground = foreground
    self.permission = permission
    self.make = make
  }

  func run(_ action: String, id: String, seconds: Int, reply: @escaping Reply) {
    if action == "reset" || action == "cancel" {
      if action == "reset" || current?.id == id { discard() }
      return reply("", 0, nil)
    }
    guard foreground() else { discard(); return reply("speech/interrupted", 0, nil) }
    if action == "start" {
      guard current == nil else { return reply("speech/busy", 0, nil) }
      let capture = Capture(id, seconds, reply)
      current = capture
      permission { [weak self, weak capture] granted in
        guard let self, let capture, self.current === capture else { return }
        guard granted else { return self.discard("speech/permission-denied") }
        capture.granted = true
        self.activate()
      }
      return
    }
    guard let capture = current, capture.id == id else { return reply("speech/interrupted", 0, nil) }
    if action == "stop", capture.reply == nil, !capture.reviewed {
      capture.reply = reply
      if let wave = capture.wave { review(capture, wave) }
      else { finish(capture) }
    } else if action == "take", capture.reviewed, let wave = capture.wave {
      current = nil
      reply("", wave.count, wave)
    } else {
      reply("speech/interrupted", 0, nil)
    }
  }

  // The permission alert can return just before the scene becomes active.
  // Backgrounding removes the owner, so a later activation cannot restart it.
  func activate() {
    guard let capture = current, capture.granted, capture.input == nil,
          capture.wave == nil, foreground() else { return }
    do {
      let input = try make(capture.seconds) { [weak self, weak capture] event in
        guard let self, let capture, self.current === capture else { return }
        switch event["type"] as? String {
        case "error": self.discard()
        case "limit": self.finish(capture)
        default: break
        }
      }
      capture.input = input
      try input.start()
    } catch {
      return discard("speech/busy")
    }
    guard current === capture else { return }
    // Also stop when no PCM arrives or the WebView timer is suspended.
    let end = Date(timeIntervalSinceNow: Double(capture.seconds))
    let timer = Timer(fire: end, interval: 0, repeats: false) { [weak self, weak capture] _ in
      guard let self, let capture, self.current === capture else { return }
      self.finish(capture)
    }
    capture.timer = timer
    RunLoop.main.add(timer, forMode: .common)
    capture.answer()
  }

  private func finish(_ capture: Capture) {
    guard let input = capture.input, !capture.stopping else { return }
    capture.stopping = true
    capture.timer?.invalidate()
    input.finishWave { [weak self, weak capture] wave in
      guard let self, let capture, self.current === capture else { return }
      capture.input = nil
      guard let wave, wave.count >= 44 + 9600 else { return self.discard("speech/invalid-audio") }
      capture.wave = wave
      if capture.reply != nil { self.review(capture, wave) }
    }
  }

  private func review(_ capture: Capture, _ wave: Data) {
    capture.reviewed = true
    capture.answer(length: wave.count)
  }

  func discard(_ error: String = "speech/interrupted") {
    guard let capture = current else { return }
    current = nil
    capture.timer?.invalidate()
    capture.input?.discard()
    capture.answer(error)
  }
}

#if canImport(UIKit)
extension RecorderSession: RecordingInput {}

extension WailsRecorder {
  var busy: Bool { current != nil }

  // Wails 3.2.0 mounts the main WKWebView directly on its root controller.
  // Do not grant a navigated document access to the application's microphone.
  @MainActor static var page: WKWebView? {
    for case let scene as UIWindowScene in UIApplication.shared.connectedScenes where scene.activationState == .foregroundActive {
      let views = scene.keyWindow?.rootViewController?.viewIfLoaded?.subviews ?? []
      for case let view as WKWebView in views where view.url?.absoluteString == "wails://localhost/" {
        return view
      }
    }
    return nil
  }

  @MainActor static func askMicrophone(_ done: @escaping (Bool) -> Void) {
    let session = AVAudioSession.sharedInstance()
    switch session.recordPermission {
    case .granted: done(true)
    case .denied: done(false)
    default:
      session.requestRecordPermission { granted in
        DispatchQueue.main.async { done(granted) }
      }
    }
  }

  @MainActor static let shared: WailsRecorder = {
    let recorder = WailsRecorder(foreground: {
      UIApplication.shared.isProtectedDataAvailable && page != nil
    }, permission: { done in askMicrophone(done) }, make: { seconds, emit in
      // A WebKit call owns its own audio session outside the coordinator.
      guard let page, page.microphoneCaptureState == .none else { throw IOSAudioSessionFailure.busy }
      IOSAudioSessionCoordinator.shared.retry(userInitiated: true)
      return RecorderSession(maxSeconds: seconds, emit: emit)
    })
    let center = NotificationCenter.default
    for event in [UIScene.didEnterBackgroundNotification, UIScene.didDisconnectNotification,
                  UIApplication.protectedDataWillBecomeUnavailableNotification] {
      _ = center.addObserver(forName: event, object: nil, queue: .main) { _ in recorder.discard() }
    }
    _ = center.addObserver(forName: UIScene.didActivateNotification, object: nil, queue: .main) { _ in
      recorder.activate()
    }
    return recorder
  }()
}

@_cdecl("dsh_record")
public func dshRecord(_ command: UnsafePointer<CChar>, _ key: UnsafePointer<CChar>, _ seconds: Int32, _ ticket: UInt) {
  let action = String(cString: command), id = String(cString: key)
  DispatchQueue.main.async {
    if action == "start", WailsDictation.shared.busy || WailsVoiceHost.shared.call.busy {
      return dsh_record_reply(ticket, "speech/busy", 0, nil)
    }
    WailsRecorder.shared.run(action, id: id, seconds: Int(seconds)) { error, length, wave in
      guard ticket != 0 else { return }
      if let wave {
        DispatchQueue.global(qos: .userInitiated).async {
          wave.withUnsafeBytes { dsh_record_reply(ticket, "", Int32(length), $0.baseAddress) }
        }
      } else {
        dsh_record_reply(ticket, error, Int32(length), nil)
      }
    }
  }
}
#endif
