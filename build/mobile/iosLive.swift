import Foundation
#if os(iOS)
import ActivityKit
#endif

// ActivityKit carries the same opaque lookup key as a local notification.
// Only a random per-card token may leave the app through a custom URL.
struct ChatLiveState: Codable, Hashable {
  enum Phase: String, Codable {
    case running = "live.running"
    case approval = "live.approval"
    case question = "live.question"
  }

  let phase: Phase
  let key: String
  let token: UUID

  init(phase: Phase, key: String) {
    self.phase = phase
    self.key = key
    token = UUID()
  }

  func staleDate(from now: Date) -> Date? {
    phase == .running ? now.addingTimeInterval(150) : nil
  }

  func link(base: String) -> String {
    base + token.uuidString
  }

  func resolve(_ url: String, base: String) -> String? {
    url == link(base: base) ? key : nil
  }

  static var baseURL: String? {
    Bundle.main.object(forInfoDictionaryKey: "DSHLiveURL") as? String
  }
}

#if os(iOS)
@available(iOS 16.2, *)
struct ChatLiveAttributes: ActivityAttributes {
  typealias ContentState = ChatLiveState
}
#endif
