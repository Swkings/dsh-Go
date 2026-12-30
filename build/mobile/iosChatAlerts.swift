import Foundation
#if os(iOS)
import UIKit
import UserNotifications
#endif

enum ChatAlertKind: String, CaseIterable {
  case approval, question, completed, stopped, failed

  var title: String {
    switch self {
    case .approval: return "Approval"
    case .question: return "Question"
    case .completed: return "Done"
    case .stopped: return "Stopped"
    case .failed: return "Failed"
    }
  }

  var relevance: Double {
    switch self {
    case .approval, .question: return 1
    case .failed: return 0.85
    default: return 0.5
    }
  }
}

struct ChatAlertRoutes {
  static let prefix = "dsh-chat."
  private var last: (String, TimeInterval)?

  static func key(_ identifier: String) -> String? {
    guard identifier.hasPrefix(prefix) else { return nil }
    let key = identifier.dropFirst(prefix.count)
    guard key.utf8.count == 64, key.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) })
    else { return nil }
    return String(key)
  }

  // Scene connection options and the notification delegate can describe the
  // same cold launch. Later turns can reuse the identifier, but not that delivery.
  mutating func claim(_ identifier: String, delivered: TimeInterval) -> String? {
    guard let key = Self.key(identifier) else { return nil }
    if let last, last == (identifier, delivered) { return nil }
    last = (identifier, delivered)
    return key
  }
}

#if os(iOS)
private final class ChatAlertDelegate: NSObject, UNUserNotificationCenterDelegate {
  static let shared = ChatAlertDelegate()
  weak var previous: UNUserNotificationCenterDelegate?
  private let queue = DispatchQueue(label: "dsh.chat-alerts")
  private var routes = ChatAlertRoutes()

  func openLive(_ key: String) {
    queue.async { key.withCString { dsh_chat_alert_click($0) } }
  }

  func open(_ identifier: String, delivered: TimeInterval) {
    // UIKit must finish launching even if the Go runtime is not ready yet.
    queue.async {
      if let key = self.routes.claim(identifier, delivered: delivered) {
        key.withCString { dsh_chat_alert_click($0) }
      }
    }
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping @Sendable (UNNotificationPresentationOptions) -> Void
  ) {
    if ChatAlertRoutes.key(notification.request.identifier) != nil {
      // The visible chat or its in-app banner already owns this event.
      completionHandler([])
    } else {
      previous?.userNotificationCenter?(center, willPresent: notification, withCompletionHandler: completionHandler)
        ?? completionHandler([])
    }
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping @Sendable () -> Void
  ) {
    let notice = response.notification
    let identifier = notice.request.identifier
    guard ChatAlertRoutes.key(identifier) != nil else {
      previous?.userNotificationCenter?(center, didReceive: response, withCompletionHandler: completionHandler)
        ?? completionHandler()
      return
    }
    if response.actionIdentifier == UNNotificationDefaultActionIdentifier {
      open(identifier, delivered: notice.date.timeIntervalSinceReferenceDate)
    }
    completionHandler()
  }
}

@_cdecl("dsh_chat_alert_install")
public func installChatAlerts() {
  let center = UNUserNotificationCenter.current()
  let delegate = ChatAlertDelegate.shared
  delegate.previous = center.delegate
  center.delegate = delegate
}

@_cdecl("dsh_chat_alert_launch")
public func launchChatAlert(_ identifier: UnsafePointer<CChar>, _ delivered: Double) {
  ChatAlertDelegate.shared.open(String(cString: identifier), delivered: delivered)
}

// Both callbacks come directly from UIKit's scene delegate. Resolve the
// launch URL now, before the first queued Go cleanup retires old cards.
@_cdecl("dsh_chat_live_open")
@MainActor
public func openChatLive(_ url: UnsafePointer<CChar>) {
  if #available(iOS 16.2, *), let key = ChatLiveHost.lookup(String(cString: url)) {
    ChatAlertDelegate.shared.openLive(key)
  }
}

@_cdecl("dsh_chat_live_active")
@MainActor
public func activateChatLive() {
  if #available(iOS 16.2, *) { ChatLiveHost.activate() }
}

@MainActor
private enum ChatAlerts {
  static let center = UNUserNotificationCenter.current()
  static var requesting = false

  static func permission(request: Bool) async -> String {
    if requesting { return "pending" }
    let settings = await center.notificationSettings()
    let status = settings.authorizationStatus
    if status != .notDetermined && status != .denied {
      return settings.alertSetting == .disabled && settings.notificationCenterSetting == .disabled &&
        settings.lockScreenSetting == .disabled ? "disabled" : "granted"
    }
    guard request, UIApplication.shared.applicationState == .active else { return "denied" }
    if status == .notDetermined {
      requesting = true
      center.requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in
        Task { @MainActor in requesting = false }
      }
      return "pending"
    }
    guard let url = URL(string: UIApplication.openNotificationSettingsURLString) else { return "denied" }
    return await UIApplication.shared.open(url) ? "pending" : "denied"
  }

  static func command(_ action: String, key: String, option: Bool) async throws -> String {
    let identifier = ChatAlertRoutes.prefix + key
    switch action {
    case "permission":
      return await permission(request: option)
    case "dismiss":
      center.removePendingNotificationRequests(withIdentifiers: [identifier])
      center.removeDeliveredNotifications(withIdentifiers: [identifier])
      return "ok"
    case "live.status":
      if #available(iOS 16.2, *) { return ChatLiveHost.enabled ? "granted" : "disabled" }
      return "unsupported"
    case "live.clear", "clear":
      if #available(iOS 16.2, *) { await ChatLiveHost.display(nil) }
      guard action == "clear" else { return "ok" }
      let pending = await center.pendingNotificationRequests()
      center.removePendingNotificationRequests(withIdentifiers:
        pending.map(\.identifier).filter { ChatAlertRoutes.key($0) != nil })
      let delivered = await center.deliveredNotifications()
      center.removeDeliveredNotifications(withIdentifiers:
        delivered.map(\.request.identifier).filter { ChatAlertRoutes.key($0) != nil })
      return "ok"
    default:
      if let phase = ChatLiveState.Phase(rawValue: action) {
        guard let key = ChatAlertRoutes.key(identifier) else { return "error" }
        if #available(iOS 16.2, *) { await ChatLiveHost.display(ChatLiveState(phase: phase, key: key)) }
        return "ok"
      }
      guard let kind = ChatAlertKind(rawValue: action) else { return "error" }
      let status = await permission(request: false)
      guard status == "granted" else { return status }
      let silent = option
      if silent {
        let delivered = await center.deliveredNotifications()
        if delivered.contains(where: { $0.request.identifier == identifier }) { return "ok" }
      } else {
        center.removeDeliveredNotifications(withIdentifiers: [identifier])
      }
      let content = UNMutableNotificationContent()
      content.title = NSLocalizedString(kind.title, tableName: "ChatAlerts", comment: "")
      content.body = NSLocalizedString("Open", tableName: "ChatAlerts", comment: "")
      content.sound = silent ? nil : .default
      content.interruptionLevel = silent ? .passive : .active
      content.relevanceScore = kind.relevance
      try await center.add(UNNotificationRequest(identifier: identifier, content: content, trigger: nil))
      return "ok"
    }
  }
}

@_cdecl("dsh_chat_alert")
public func chatAlert(_ ticket: UInt, _ op: UnsafePointer<CChar>, _ tag: UnsafePointer<CChar>, _ option: Int32) {
  let action = String(cString: op), key = String(cString: tag)
  Task { @MainActor in
    let result = (try? await ChatAlerts.command(action, key: key, option: option != 0)) ?? "error"
    result.withCString { dsh_chat_alert_reply(ticket, $0) }
  }
}
#endif
