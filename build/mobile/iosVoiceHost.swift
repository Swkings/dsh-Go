import AVFoundation
import UIKit
import WebKit

extension IOSSpeechChannel: WailsVoiceInput {}

@MainActor
final class WailsVoiceHost {
  static let shared = WailsVoiceHost()
  private weak var browser: WKWebView?
  private weak var window: UIWindow?
  private var navigation: NSKeyValueObservation?
  private var previousIdle = false
  private var continued = false
  var backgroundChanged: ((Bool) -> Void)?

  private(set) lazy var call = WailsVoiceCall(
    acquire: { [unowned self] in acquire() },
    page: { [unowned self] in page() },
    permit: { WailsRecorder.askMicrophone($0) },
    make: { IOSSpeechChannel(packets: $0, revoked: $1) },
    active: { [unowned self] in change($0) },
    send: { event in event.withCString { dsh_voice_call_event($0) } })

  private init() {
    let center = NotificationCenter.default
    for event in [UIScene.didActivateNotification, UIScene.willDeactivateNotification,
                  UIApplication.protectedDataWillBecomeUnavailableNotification] {
      _ = center.addObserver(forName: event, object: nil, queue: .main) { [weak self] _ in
        MainActor.assumeIsolated { self?.call.refresh() }
      }
    }
    _ = center.addObserver(forName: UIScene.didEnterBackgroundNotification, object: nil, queue: .main) { [weak self] note in
      MainActor.assumeIsolated {
        guard let self, note.object as? UIScene === self.window?.windowScene else { return }
        if self.call.backgroundActive { self.call.refresh() }
        else { self.call.end() }
      }
    }
    _ = center.addObserver(forName: UIScene.didDisconnectNotification, object: nil, queue: .main) { [weak self] note in
      MainActor.assumeIsolated {
        if let self, note.object as? UIScene === self.window?.windowScene { self.call.end() }
      }
    }
    _ = center.addObserver(forName: UIWindow.didBecomeKeyNotification, object: nil, queue: .main) { [weak self] note in
      MainActor.assumeIsolated {
        if let self, let other = note.object as? UIWindow, other !== self.window { self.call.end() }
      }
    }
  }

  private func change(_ active: Bool) {
    if active { previousIdle = UIApplication.shared.isIdleTimerDisabled }
    UIApplication.shared.isIdleTimerDisabled = active || previousIdle
    if continued != call.backgroundActive {
      continued = call.backgroundActive
      backgroundChanged?(continued)
    }
  }

  private func acquire() -> Bool {
    guard UIApplication.shared.applicationState == .active,
          UIApplication.shared.isProtectedDataAvailable, let view = WailsRecorder.page,
          !view.isLoading, let owner = view.window, view.microphoneCaptureState == .none,
          !WailsRecorder.shared.busy, !WailsDictation.shared.busy else { return false }
    browser = view
    window = owner
    // A reload can have the same URL and the same WKWebView but no listener.
    navigation = view.observe(\.isLoading, options: [.new]) { [weak self] _, change in
      if change.newValue == true {
        MainActor.assumeIsolated { self?.call.end() }
      }
    }
    return true
  }

  private func page() -> WailsVoiceCall.Page {
    guard let view = browser, let owner = window, view.window === owner,
          view.url?.absoluteString == "wails://localhost/", !view.isLoading,
          view.microphoneCaptureState == .none, let scene = owner.windowScene,
          AVAudioSession.sharedInstance().recordPermission != .denied else { return .lost }
    switch scene.activationState {
    case .foregroundActive:
      guard UIApplication.shared.applicationState == .active else { return .inactive }
      guard owner.isKeyWindow, UIApplication.shared.isProtectedDataAvailable else { return .lost }
      return .active
    case .foregroundInactive: return .inactive
    case .background: return .background
    default: return .lost
    }
  }
}

@_cdecl("dsh_voice_call")
public func dshVoiceCall(_ raw: UnsafePointer<CChar>) {
  let command = String(cString: raw)
  DispatchQueue.main.async { WailsVoiceHost.shared.call.run(command) }
}
