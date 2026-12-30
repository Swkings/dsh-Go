// Linux exercises the Wails state owner and both shared Swift protocol
// conformances. Apple archive extraction and the real host require an iOS SDK.
import Foundation

struct EngineFailure: Error {
  init(_ code: String, _ detail: String) {}
}
struct RuntimeManifest {
  let nodeVersion = "24.22.1", dshVersion = "fixture", runtimeVersion = "ios-fixture"
  let files = ["fixture"]
}
struct RuntimeArchive {
  let manifest = RuntimeManifest()
  init(url: URL) throws {
    if !FileManager.default.fileExists(atPath: url.path) { throw EngineFailure("invalid", "") }
  }
}
struct RuntimeInstaller {
  let base: URL
  var root: URL { base.appendingPathComponent("tree") }
  func installed() throws -> RuntimeManifest? {
    FileManager.default.fileExists(atPath: root.path) ? RuntimeManifest() : nil
  }
  func install(_ archive: RuntimeArchive, progress: (String, Int, Int) -> Void) throws {
    progress("verify", 1, 1)
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    progress("extract", 1, 1)
  }
}
enum ProfilePatchMigration {
  static func migrate(dshHome: URL) -> [String] { [] }
}

private final class Node: EmbeddedNode {
  static var count = 0
  static var holdStart = false
  static var holdStop = false
  static var continued = false
  static var startedContinued = false
  static var state: [String: Any] = [:]
  static var origin = "http://127.0.0.1:12345"
  func configureGuest(_ snapshot: [String: Any]) { precondition(snapshot.isEmpty) }
  func updateLifecycle(foreground: Bool, continued: Bool) { Self.continued = continued }
  func begin(runtime: String, guest: String, home: String, cache: String, linuxDirectory: String,
             workspace: String, env: [String: String]) throws {
    precondition(home == guest + "/root/.dsh" && workspace == guest + "/root/workspace")
    precondition(!linuxDirectory.hasPrefix(guest) && !linuxDirectory.hasPrefix(runtime))
    let patch = try Data(contentsOf: URL(fileURLWithPath: home + "/ios-host.patch.json"))
    precondition(patch == Data("[]".utf8))
    Self.count += 1
    Self.startedContinued = Self.continued
    Self.state = ["phase": "running", "baseUrl": Self.origin, "token": "fixture"]
  }
  func currentState() -> [String: Any] { Self.holdStart ? ["phase": "starting"] : Self.state }
  func events() -> [[String: Any]] { [] }
  func stop() {
    // Host::Stop leaves a terminal state and its exit code intact.
    guard let phase = Self.state["phase"] as? String, ["starting", "running", "stopping"].contains(phase) else { return }
    Self.state = ["phase": Self.holdStop ? "stopping" : "exited", "exitCode": 0]
  }
}

private final class Lifecycle: EmbeddedLifecycle {
  static var current: Lifecycle?
  let queue: DispatchQueue
  let lostServer: () -> Void
  let update: (Bool, Bool) -> Void
  let changed: () -> Void
  var foreground = true
  var continued = false
  var failure: String?
  var revision = 0
  var acknowledged = 0
  var observing: (() -> Void)?
  var connected = false

  required init(queue: DispatchQueue, updateNative: @escaping (Bool, Bool) -> Void,
                changed: @escaping () -> Void, lostServer: @escaping () -> Void) {
    self.queue = queue
    self.update = updateNative
    self.changed = changed
    self.lostServer = lostServer
    Lifecycle.current = self
  }
  func observe(foreground: Bool) {
    self.foreground = foreground
    update(foreground, continued)
    revision += 1
    observing?()
  }
  func observe(voiceCall: Bool) {
    continued = voiceCall
    update(foreground, continued)
    revision += 1
  }
  func runtime(baseUrl: String?, token: String?) {
    connected = baseUrl != nil
    precondition(baseUrl == nil || baseUrl == "http://127.0.0.1:12345")
  }
  func status() -> [String: Any?] { ["revision": revision, "acknowledgedRevision": acknowledged] }
}

@main private struct TestEngine {
  static func main() throws {
    let base = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
    let archive = base.appendingPathComponent("runtime.zip")
    try Data().write(to: archive)
    func make() -> WailsEngine {
      WailsEngine(host: Node.self, lifecycle: Lifecycle.self, payload: archive, support: base, cache: base)
    }
    let engine = make()
    func check(_ action: String = "status") -> [String: Any] {
      let snapshot = engine.command(action)!
      if action != "credentials" {
        precondition(snapshot["port"] == nil && snapshot["token"] == nil)
      }
      if snapshot["phase"] as? String != "ready" { precondition(snapshot["restartRevision"] == nil) }
      return snapshot
    }
    func wait(_ phase: String) -> [String: Any] {
      let end = Date().addingTimeInterval(3)
      while Date() < end {
        let state = check()
        if state["phase"] as? String == phase { return state }
        Thread.sleep(forTimeInterval: 0.01)
      }
      fatalError("Missing phase " + phase)
    }
    precondition(wait("idle")["current"] as? Bool == false)
    precondition(check("start")["phase"] as? String == "idle")
    precondition(engine.command("direct") == nil)
    precondition(check("install")["phase"] as? String == "installing")
    precondition(wait("idle")["current"] as? Bool == true)
    // An existing background-authorized call survives a local engine start.
    engine.observe(voiceCall: true)
    precondition(check("start")["phase"] as? String == "starting")
    let first = wait("ready")
    precondition(first["method"] as? String == "ios-embedded")
    let stale = "restart:\(first["restartRevision"] as! Int)"
    precondition(check("credentials")["port"] as? Int == 12345)
    precondition(check("start")["phase"] as? String == "ready" && Node.count == 1)
    let lifecycle = Lifecycle.current!
    precondition(Node.startedContinued)
    lifecycle.queue.sync { lifecycle.failure = "fixture" }
    precondition(check()["error"] as? String == "mobile/ios-lifecycle")
    lifecycle.queue.sync { lifecycle.failure = nil }
    var pauses = 0
    engine.observe(foreground: false) { pauses += 1 }
    lifecycle.queue.sync {
      precondition(Node.continued && !lifecycle.foreground)
      lifecycle.acknowledged = lifecycle.revision
    }
    engine.observe(voiceCall: false) { pauses += 1 }
    lifecycle.queue.sync {
      precondition(!Node.continued && !lifecycle.foreground)
      lifecycle.changed()
      precondition(pauses == 0)
      lifecycle.acknowledged = lifecycle.revision
      lifecycle.changed()
      precondition(pauses == 1)
    }
    engine.observe(foreground: true)
    lifecycle.queue.sync { lifecycle.lostServer() }
    let second = wait("ready")
    precondition(Node.count == 2)
    precondition(check(stale)["error"] as? String == "mobile/restart-stale")
    precondition(check()["error"] as? String == "")
    let restart = "restart:\(second["restartRevision"] as! Int)"
    lifecycle.queue.sync { Node.holdStop = true }
    precondition(check(restart)["phase"] as? String == "stopping")
    precondition(check("credentials")["token"] == nil)
    precondition(check(restart)["error"] as? String == "mobile/restart-stale")
    lifecycle.queue.sync {
      precondition(Node.count == 2)
      Node.state = ["phase": "exited", "exitCode": 0]
    }
    let third = wait("ready")
    precondition(Node.count == 3 && third["restartRevision"] as? Int != second["restartRevision"] as? Int)
    precondition(check(restart)["error"] as? String == "mobile/restart-stale")
    precondition(check("restart:\(third["restartRevision"] as! Int)")["phase"] as? String == "stopping")
    precondition(check("stop")["phase"] as? String == "stopping")
    lifecycle.queue.sync {
      Node.holdStop = false
      Node.state = ["phase": "exited", "exitCode": 0]
    }
    _ = wait("idle")
    precondition(check("credentials")["token"] == nil)
    // The listener becomes ready while the app is entering the background,
    // before the next poll. Only this pause's ACK may release the task.
    lifecycle.queue.sync {
      Node.holdStart = true
      lifecycle.observing = { Node.holdStart = false }
    }
    _ = check("start")
    engine.observe(foreground: false) { pauses += 1 }
    lifecycle.queue.sync {
      lifecycle.observing = nil
      lifecycle.changed()
      precondition(lifecycle.connected && pauses == 1, "Pause released before the running engine acknowledged it")
      lifecycle.acknowledged = lifecycle.revision
      lifecycle.changed()
      precondition(pauses == 2)
    }
    lifecycle.queue.sync {
      lifecycle.observing = { Node.state = ["phase": "exited", "exitCode": 70] }
    }
    engine.observe(foreground: true)
    lifecycle.queue.sync {
      lifecycle.observing = nil
      precondition(!lifecycle.connected, "Foreground collection kept an exited listener")
    }
    precondition(wait("idle")["error"] as? String == "mobile/ios-memory")
    precondition(check("credentials")["token"] == nil)
    _ = check("start")
    _ = wait("ready")
    let runs = Node.count
    lifecycle.queue.sync {
      // A transport failure can arrive before the next poll sees the heap-limit exit.
      Node.state = ["phase": "exited", "exitCode": 70]
      lifecycle.lostServer()
    }
    precondition(check()["error"] as? String == "mobile/ios-memory" && Node.count == runs,
                 "A dead listener must not restart an exited engine")
    precondition(check("credentials")["token"] == nil)
    // A heap-limit exit can also win after recovery has requested a stop.
    _ = check("start")
    _ = wait("ready")
    lifecycle.queue.sync {
      Node.holdStop = true
      lifecycle.lostServer()
      Node.state = ["phase": "exited", "exitCode": 70]
      Node.holdStop = false
    }
    precondition(check()["error"] as? String == "mobile/ios-memory" && Node.count == runs + 1,
                 "Heap pressure must cancel automatic recovery")
    precondition(check("credentials")["token"] == nil)
    Node.origin = "http://outside.invalid:12345"
    _ = check("start")
    precondition(wait("idle")["error"] as? String == "mobile/start")
    precondition(check("credentials")["token"] == nil)
    try Data().write(to: base.appendingPathComponent("dsh-runtime-reset.json"))
    precondition(make().command("status")?["error"] as? String == "mobile/ios-reset")
  }
}
