import Foundation

@main
enum CompanionTests {
  static func main() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "America/New_York")!
    func local(_ day: Int, _ hour: Int) -> Date {
      calendar.date(from: DateComponents(year: 2025, month: 3, day: day, hour: hour))!
    }
    let start = local(8, 22)
    let file = URL(fileURLWithPath: CommandLine.arguments[1])
    precondition(CompanionSnapshot().status(at: start, calendar: calendar) == nil)
    precondition(CompanionSnapshot(activity: "unknown", remainingMs: 1, now: start) == nil)
    precondition(CompanionSnapshot(activity: "play", remainingMs: -1, now: start) == nil)
    precondition((try? CompanionSnapshotStore.read(file)) == nil)
    for name in ["play", "snack", "rest"] {
      let fresh = CompanionSnapshot(activity: name, remainingMs: 3_600_000, now: start)!
      try CompanionSnapshotStore.save(fresh, to: file)
      let obj = try JSONSerialization.jsonObject(with: Data(contentsOf: file)) as! [String: Any]
      precondition(Set(obj.keys) == ["activity", "untilMs"])
      let snapshot = try CompanionSnapshotStore.read(file)
      precondition(snapshot.status(at: start, calendar: calendar) == name)
      precondition(snapshot.status(at: local(8, 23), calendar: calendar) == "asleep")
      precondition(snapshot.status(at: local(9, 6), calendar: calendar) == "waiting")
      // US daylight saving starts overnight, so a fixed seven-hour wait is wrong.
      let changes = snapshot.changes(after: start, calendar: calendar)
      precondition(changes == [local(8, 23), local(9, 6), local(9, 23)])
      precondition(snapshot.changes(after: local(9, 6), calendar: calendar) == [local(9, 23), local(10, 6)])
    }
    let idle = CompanionSnapshot(activity: "idle", remainingMs: 0, now: start)!
    try CompanionSnapshotStore.save(idle, to: file)
    let stored = try CompanionSnapshotStore.read(file)
    precondition(stored.status(at: start, calendar: calendar) == "waiting")
    precondition(stored.changes(after: start, calendar: calendar) == [local(8, 23), local(9, 6)])
    try Data("invalid".utf8).write(to: file)
    precondition((try? CompanionSnapshotStore.read(file)) == nil)
    do {
      try CompanionSnapshotStore.save(idle, to: file.appendingPathComponent("missing"))
      preconditionFailure("storage failure must reach the bridge")
    } catch {}
  }
}
