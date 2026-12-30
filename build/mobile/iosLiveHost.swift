import ActivityKit
import UIKit

@available(iOS 16.2, *)
@MainActor
enum ChatLiveHost {
  private typealias Card = Activity<ChatLiveAttributes>
  private static var pending: ChatLiveState?
  private static var shownKey: String?
  private static var refresh: Task<Void, Never>?

  static var enabled: Bool { ActivityAuthorizationInfo().areActivitiesEnabled }

  // Go serializes commands and waits for completion. A renewal already in
  // flight must finish before a different key can replace it or clear it.
  static func display(_ state: ChatLiveState?) async {
    pending = nil
    refresh?.cancel()
    await refresh?.value
    refresh = nil
    let cards = Card.activities
    guard let state, enabled else {
      shownKey = nil
      for card in cards { await card.end(nil, dismissalPolicy: .immediate) }
      return
    }
    let current = cards.first(where: isLive)
    for card in cards where card.id != current?.id {
      await card.end(nil, dismissalPolicy: .immediate)
    }
    if let current {
      let previous = current.content.state
      let next = previous.key == state.key && previous.phase == state.phase ? previous : state
      await current.update(content(next))
      follow(current, next)
    } else if shownKey != state.key {
      // A swipe dismissed this key if it was shown but no longer exists.
      pending = state
      activate()
    }
  }

  static func activate() {
    guard let state = pending, UIApplication.shared.applicationState == .active else { return }
    pending = nil
    // A disabled setting or system limit must not break ordinary alerts.
    guard enabled, let card = try? Card.request(attributes: ChatLiveAttributes(),
      content: content(state), pushType: nil) else { return }
    follow(card, state)
  }

  private static func isLive(_ card: Card) -> Bool {
    card.activityState == .active || card.activityState == .stale
  }

  private static func content(_ state: ChatLiveState) -> ActivityContent<ChatLiveState> {
    ActivityContent(state: state, staleDate: state.staleDate(from: Date()))
  }

  private static func follow(_ card: Card, _ state: ChatLiveState) {
    shownKey = state.key
    guard state.phase == .running else { return }
    // No task runs while iOS suspends the app. Only running cards go stale.
    refresh = Task { @MainActor in
      while !Task.isCancelled {
        do { try await Task.sleep(for: .seconds(60)) } catch { return }
        guard !Task.isCancelled, enabled, isLive(card) else { return }
        await card.update(content(state))
      }
    }
  }

  static func lookup(_ url: String) -> String? {
    guard let base = ChatLiveState.baseURL, url.hasPrefix(base), enabled else { return nil }
    for card in Card.activities where isLive(card) {
      if let key = card.content.state.resolve(url, base: base) { return key }
    }
    return nil
  }
}
