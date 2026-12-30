import Foundation
#if canImport(UIKit)
import Speech
import UIKit
import WebKit
#endif

protocol DictationInput: AnyObject {
  func start() throws
  func finishRecognition()
  func discard()
}

enum DictationError: String, Error {
  case permission = "speech/permission-denied"
  case denied = "speech/dictation-denied"
  case unavailable = "speech/dictation-unavailable"
  case failed = "speech/dictation-failed"
  case busy = "speech/busy"
  case interrupted = "speech/interrupted"
  case changed = "speech/target-changed"
}

// The permission alerts may briefly deactivate the scene. Only the same
// foreground request may continue to the next alert or open the microphone.
final class WailsDictation {
  typealias Permit = (@escaping (Bool) -> Void) -> Void
  typealias Offer = (route: String, open: (@escaping ([String: Any]) -> Void) throws -> DictationInput)
  typealias Reply = (UInt, Int32, String) -> Void

  private final class Run {
    let ticket: UInt
    let id: String
    let language: String
    let route: String
    enum Step { case microphone, speech, waiting, ready, listening, finishing }
    var step = Step.microphone
    var input: DictationInput?
    var partial = ""
    var timer: Timer?

    init(_ ticket: UInt, _ id: String, _ language: String, _ route: String) {
      self.ticket = ticket
      self.id = id
      self.language = language
      self.route = route
    }
  }

  private let foreground: () -> Bool
  private let available: () -> Bool
  private let probe: (String) throws -> Offer
  private let microphone: Permit
  private let speech: Permit
  private let reply: Reply
  private var current: Run?
  var busy: Bool { current != nil }

  init(foreground: @escaping () -> Bool, available: @escaping () -> Bool,
       probe: @escaping (String) throws -> Offer,
       microphone: @escaping Permit, speech: @escaping Permit,
       reply: @escaping Reply) {
    self.foreground = foreground
    self.available = available
    self.probe = probe
    self.microphone = microphone
    self.speech = speech
    self.reply = reply
  }

  func run(_ ticket: UInt, _ action: String, _ id: String, _ language: String) {
    if action == "cancel" || action == "reset" {
      if action == "reset" || current?.id == id { cancel() }
      return
    }
    if action == "finish" {
      if let active = current, active.id == id, active.step == .listening {
        active.step = .finishing
        active.timer?.invalidate()
        active.input?.finishRecognition()
        // Match the original six-second wait and retain only the last
        // hypothesis if the recognizer never sends a final result.
        let timer = Timer(timeInterval: 6, repeats: false) { [weak self, weak active] _ in
          guard let self, let active, self.current === active else { return }
          self.finish(active.partial)
        }
        active.timer = timer
        RunLoop.main.add(timer, forMode: .common)
      }
      return reply(ticket, 0, "")
    }
    guard foreground() else { return reply(ticket, -1, DictationError.interrupted.rawValue) }
    do {
      guard available() else { throw DictationError.busy }
      let route = try probe(language).route
      if action == "probe" { return reply(ticket, 0, route) }
      guard route == action else { throw DictationError.changed }
      guard current == nil else { throw DictationError.busy }
      current = Run(ticket, id, language, route)
      activate()
    } catch {
      reply(ticket, -1, ((error as? DictationError) ?? .unavailable).rawValue)
    }
  }

  func activate() {
    guard let active = current, foreground() else { return }
    switch active.step {
    case .microphone, .speech:
      let audio = active.step == .microphone
      active.step = .waiting
      let ask = audio ? microphone : speech
      ask { [weak self, weak active] allowed in
        guard let self, let active, self.current === active else { return }
        guard allowed else { return self.cancel(audio ? .permission : .denied) }
        active.step = audio ? .speech : .ready
        self.activate()
      }
    case .ready:
      do {
        guard available() else { return cancel(.busy) }
        let offer = try probe(active.language)
        guard offer.route == active.route else { return cancel(.changed) }
        let input = try offer.open { [weak self, weak active] event in
          guard let self, let active, self.current === active else { return }
          self.heard(event, active)
        }
        active.input = input
        try input.start()
        guard current === active else { return }
        active.step = .listening
        // A WebKit call can acquire the microphone outside the native
        // coordinator while a previously requested permission is settling.
        let timer = Timer(timeInterval: 0.25, repeats: true) { [weak self, weak active] _ in
          guard let self, let active, self.current === active else { return }
          if !self.foreground() || !self.available() { self.cancel() }
        }
        active.timer = timer
        RunLoop.main.add(timer, forMode: .common)
        reply(active.ticket, 1, "")
      } catch {
        cancel((error as? DictationError) ?? .busy)
      }
    default: break
    }
  }

  private func heard(_ event: [String: Any], _ active: Run) {
    switch event["type"] as? String {
    case "partial":
      active.partial = event["text"] as? String ?? ""
      reply(active.ticket, 1, active.partial)
    case "final":
      let text = event["text"] as? String ?? ""
      finish(text.isEmpty ? active.partial : text)
    case "error":
      switch event["code"] as? Int {
      case 3: cancel()
      case 7: finish(active.partial)
      case 9: cancel(.denied)
      default: cancel(.failed)
      }
    case "end": finish(active.partial)
    default: break
    }
  }

  func deactivate() {
    if current?.input != nil { cancel() }
  }

  func cancel(_ error: DictationError = .interrupted) {
    finish("", error: error)
  }

  private func finish(_ text: String, error: DictationError? = nil) {
    guard let active = current else { return }
    current = nil
    active.timer?.invalidate()
    active.input?.discard()
    if let error { reply(active.ticket, -1, error.rawValue) }
    else if foreground() { reply(active.ticket, 0, text) }
    else { reply(active.ticket, -1, DictationError.interrupted.rawValue) }
  }
}

#if canImport(UIKit)
extension RecognizerSession: DictationInput {}

extension WailsDictation {
  @MainActor static let shared: WailsDictation = {
    let dictation = WailsDictation(foreground: {
      UIApplication.shared.isProtectedDataAvailable && WailsRecorder.page != nil
    }, available: {
      guard let page = WailsRecorder.page else { return false }
      return page.microphoneCaptureState == .none && !WailsRecorder.shared.busy && !WailsVoiceHost.shared.call.busy
    }, probe: { language in
      let status = SFSpeechRecognizer.authorizationStatus()
      if status == .denied || status == .restricted { throw DictationError.denied }
      guard let recognizer = SFSpeechRecognizer(locale: Locale(identifier: language)),
            recognizer.isAvailable else { throw DictationError.unavailable }
      let device = recognizer.supportsOnDeviceRecognition
      return (device ? "device" : "apple", { emit in
        IOSAudioSessionCoordinator.shared.retry(userInitiated: true)
        return RecognizerSession(recognizer: recognizer, requireDevice: device, emit: emit)
      })
    }, microphone: { done in WailsRecorder.askMicrophone(done) }, speech: { done in
      let status = SFSpeechRecognizer.authorizationStatus()
      guard status == .notDetermined else { return done(status == .authorized) }
      SFSpeechRecognizer.requestAuthorization { status in
        DispatchQueue.main.async { done(status == .authorized) }
      }
    }, reply: { ticket, kind, value in
      dsh_dictation_reply(ticket, kind, value)
    })
    let center = NotificationCenter.default
    for event in [UIScene.didEnterBackgroundNotification, UIScene.didDisconnectNotification,
                  UIApplication.protectedDataWillBecomeUnavailableNotification] {
      _ = center.addObserver(forName: event, object: nil, queue: .main) { _ in dictation.cancel() }
    }
    _ = center.addObserver(forName: UIScene.willDeactivateNotification, object: nil, queue: .main) { _ in
      dictation.deactivate()
    }
    _ = center.addObserver(forName: UIScene.didActivateNotification, object: nil, queue: .main) { _ in
      dictation.activate()
    }
    return dictation
  }()
}

@_cdecl("dsh_dictation")
public func dshDictation(_ ticket: UInt, _ command: UnsafePointer<CChar>, _ key: UnsafePointer<CChar>,
                         _ locale: UnsafePointer<CChar>) {
  let action = String(cString: command), id = String(cString: key), language = String(cString: locale)
  DispatchQueue.main.async { WailsDictation.shared.run(ticket, action, id, language) }
}
#endif
