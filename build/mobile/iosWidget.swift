import Foundation
#if canImport(WidgetKit)
import WidgetKit
#endif

// A complete projection, never a patch to a Flutter or Host record.
struct CompanionSnapshot: Codable {
  enum Activity: String, Codable {
    case idle, snack, play, rest
  }

  var activity: Activity = .idle
  var untilMs: Double?

  init() {}

  init?(activity: String, remainingMs: Int64, now: Date) {
    guard let value = Activity(rawValue: activity), remainingMs >= 0 else { return nil }
    self.activity = value
    untilMs = (now.timeIntervalSince1970 * 1000).rounded(.down) + Double(remainingMs)
  }

  private var end: Date? {
    untilMs.map { Date(timeIntervalSince1970: $0 / 1000) }
  }

  func status(at date: Date, calendar: Calendar = .current) -> String? {
    guard let end else { return nil }
    if activity != .idle && date < end { return activity.rawValue }
    let hour = calendar.component(.hour, from: date)
    return hour < 6 || hour >= 23 ? "asleep" : "waiting"
  }

  func displayStatus(at date: Date) -> String {
    guard let key = status(at: date) else { return "" }
    return NSLocalizedString(key, comment: "")
  }

  // WidgetKit may defer the next refresh. Include the local sleep/wake
  // transitions after this activity, including days with a clock change.
  func changes(after now: Date, calendar: Calendar = .current) -> [Date] {
    guard let end else { return [] }
    let transitions = [6, 23].compactMap { hour in
      calendar.nextDate(after: max(now, end), matching: DateComponents(hour: hour), matchingPolicy: .nextTime)
    }
    return (end > now ? [end] : []) + transitions.sorted()
  }
}

enum CompanionSnapshotStore {
  static let kind = "DSHGoCompanionWidget"

  static func save(_ snapshot: CompanionSnapshot, to file: URL) throws {
    let data = try JSONEncoder().encode(snapshot)
    try data.write(to: file, options: .atomic)
  }

  static func read(_ file: URL) throws -> CompanionSnapshot {
    try JSONDecoder().decode(CompanionSnapshot.self, from: Data(contentsOf: file))
  }

  #if canImport(WidgetKit)
  static var file: URL? {
    guard let group = Bundle.main.object(forInfoDictionaryKey: "DSHShareGroup") as? String else { return nil }
    return FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group)?
      .appendingPathComponent("companion-widget.json")
  }

  static func load() -> CompanionSnapshot {
    guard let file, let snapshot = try? read(file) else { return CompanionSnapshot() }
    return snapshot
  }

  static var openURL: URL? {
    (Bundle.main.object(forInfoDictionaryKey: "DSHCompanionURL") as? String).flatMap(URL.init(string:))
  }
  #endif
}

#if canImport(WidgetKit) && !DSH_WAILS_WIDGET
@_cdecl("dsh_update_widget")
public func updateCompanionWidget(_ name: UnsafePointer<CChar>, _ remainingMs: Int64) -> Int32 {
  autoreleasepool {
    guard let file = CompanionSnapshotStore.file,
          let snapshot = CompanionSnapshot(activity: String(cString: name), remainingMs: remainingMs, now: Date())
    else { return 0 }
    do {
      try CompanionSnapshotStore.save(snapshot, to: file)
    } catch {
      return 0
    }
    WidgetCenter.shared.reloadTimelines(ofKind: CompanionSnapshotStore.kind)
    return 1
  }
}
#endif
