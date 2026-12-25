import CoreGraphics
import Darwin
import Foundation

// Check only the launched process's normal windows. Titles and screen capture
// would require additional permissions on the runner.
let pid = Int(CommandLine.arguments[1])!
let deadline = ProcessInfo.processInfo.systemUptime + 40
while ProcessInfo.processInfo.systemUptime < deadline {
    let windows = CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID) as? [[String: Any]]
    for window in windows ?? [] {
        guard window[kCGWindowOwnerPID as String] as? Int == pid,
              window[kCGWindowLayer as String] as? Int == 0,
              let bounds = window[kCGWindowBounds as String] as? [String: NSNumber],
              let width = bounds["Width"], let height = bounds["Height"] else { continue }
        if width.doubleValue > 400 && height.doubleValue > 250 { exit(0) }
    }
    if kill(pid_t(pid), 0) != 0 { break }
    Thread.sleep(forTimeInterval: 0.25)
}
exit(1)
