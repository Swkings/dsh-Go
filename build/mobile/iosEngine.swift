import Foundation
#if canImport(UIKit)
import UIKit
#endif

// The Flutter and Wails hosts share the actual dlopen bindings and the
// authenticated lifecycle protocol in EngineChannel.swift.
protocol EmbeddedNode: AnyObject {
  init() throws
  func configureGuest(_ snapshot: [String: Any]) throws
  func updateLifecycle(foreground: Bool, continued: Bool)
  func begin(runtime: String, guest: String, home: String, cache: String, linuxDirectory: String,
             workspace: String, env: [String: String]) throws
  func currentState() -> [String: Any]
  func events() -> [[String: Any]]
  func stop()
}

protocol EmbeddedLifecycle: AnyObject {
  init(queue: DispatchQueue, updateNative: @escaping (Bool, Bool) -> Void,
       changed: @escaping () -> Void, lostServer: @escaping () -> Void)
  var foreground: Bool { get }
  var continued: Bool { get }
  var failure: String? { get }
  func observe(foreground: Bool)
  func observe(voiceCall: Bool)
  func runtime(baseUrl: String?, token: String?)
  func status() -> [String: Any?]
}

final class WailsEngine {
  static var payload: URL? {
    Bundle.main.url(forResource: "runtime", withExtension: "zip", subdirectory: "dsh-runtime")
  }

  private let queue = DispatchQueue(label: "dsh.wails.engine", qos: .userInitiated)
  private let host: EmbeddedNode.Type
  private var native: EmbeddedNode?
  private let lifecycleType: EmbeddedLifecycle.Type
  private lazy var lifecycle = lifecycleType.init(
    queue: queue,
    updateNative: { [weak self] foreground, continued in
      self?.native?.updateLifecycle(foreground: foreground, continued: continued)
    },
    changed: { [weak self] in self?.acknowledgePause() },
    lostServer: { [weak self] in
      guard let self, self.phase == "ready" else { return }
      // A failed HTTP request can race the native engine's terminal event.
      self.collect()
      if self.phase == "ready" { self.stop(restartBy: .distantFuture) }
    })

  private let support: URL?
  private let cache: URL?
  private var installer: RuntimeInstaller?
  private var archive: RuntimeArchive?
  private var current = false
  private var phase = "checking"
  private var failure = ""
  private var progress = 0
  private var timer: DispatchSourceTimer?
  private var revision = 0
  private var restartDeadline: DispatchTime?
  private var ready: (port: Int, token: String)?
  private var paused: (() -> Void)?

  init(host: EmbeddedNode.Type, lifecycle: EmbeddedLifecycle.Type, payload: URL? = WailsEngine.payload,
       support: URL? = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first,
       cache: URL? = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first) {
    self.host = host
    self.lifecycleType = lifecycle
    self.support = support
    self.cache = cache?.appendingPathComponent("dsh-runtime", isDirectory: true)
    #if canImport(UIKit)
    DispatchQueue.main.async { self.activity = WailsActivity(engine: self) }
    #endif
    guard let payload, let support, self.cache != nil else {
      phase = "missing"
      failure = "mobile/missing-asset"
      return
    }
    if FileManager.default.fileExists(atPath: support.appendingPathComponent("dsh-runtime-reset.json").path) {
      // Never run a partially reset profile or guess which paths can be deleted.
      phase = "missing"
      failure = "mobile/ios-reset"
      return
    }
    let installer = RuntimeInstaller(base: support.appendingPathComponent("dsh-runtime", isDirectory: true))
    self.installer = installer
    DispatchQueue.global(qos: .userInitiated).async { [self] in
      let bundle = try? RuntimeArchive(url: payload)
      let installed = try? installer.installed()
      queue.async { [self] in
        archive = bundle
        current = matches(installed)
        phase = bundle == nil ? "missing" : "idle"
        if bundle == nil { failure = "mobile/invalid-runtime" }
      }
    }
  }

  private func matches(_ installed: RuntimeManifest?) -> Bool {
    guard let bundled = archive?.manifest, let installed else { return false }
    return installed.runtimeVersion == bundled.runtimeVersion && installed.nodeVersion == bundled.nodeVersion
      && installed.dshVersion == bundled.dshVersion && installed.files == bundled.files
  }

  func command(_ action: String) -> [String: Any]? {
    queue.sync {
      if action == "stop" { restartDeadline = nil }
      if timer != nil { collect() }
      var stale = false
      switch action {
      case "install":
        if phase == "idle", !current { install() }
      case "start":
        if phase == "idle", current { start() }
      case "stop":
        if phase == "ready" || phase == "starting" { stop() }
      case _ where action.hasPrefix("restart:"):
        if phase == "ready", action == "restart:\(revision)" {
          stop(restartBy: .now() + .seconds(20))
        } else {
          stale = true
        }
      case "credentials", "status": break
      default: return nil
      }
      let error = phase == "ready" && lifecycle.failure != nil ? "mobile/ios-lifecycle" : failure
      var snapshot: [String: Any] = [
        "phase": phase, "error": stale ? "mobile/restart-stale" : error, "current": current, "progress": progress,
        "method": "ios-embedded", "direct": false,
        "node": archive?.manifest.nodeVersion ?? "", "dsh": archive?.manifest.dshVersion ?? "",
      ]
      if phase == "ready" { snapshot["restartRevision"] = revision }
      if action == "credentials", phase == "ready", let ready {
        snapshot["port"] = ready.port
        snapshot["token"] = ready.token
      }
      return snapshot
    }
  }

  private func install() {
    guard let archive, let installer else { return }
    phase = "installing"
    failure = ""
    progress = 0
    DispatchQueue.global(qos: .userInitiated).async { [self] in
      var last = 0
      do {
        _ = try directory(installer.base)
        try installer.install(archive) { step, done, total in
          let percent = total > 0 ? 100 * done / total : 100
          let value = step == "verify" ? percent / 2 : step == "extract" ? 50 + percent / 2 : 100
          if value != last {
            last = value
            queue.async { self.progress = value }
          }
        }
        let installed = try installer.installed()
        queue.async { [self] in
          current = matches(installed)
          phase = "idle"
          if !current { failure = "mobile/install" }
        }
      } catch {
        queue.async { [self] in
          phase = "idle"
          failure = "mobile/install"
        }
      }
    }
  }

  private func directory(_ url: URL) throws -> URL {
    try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    var resolved = url.resolvingSymlinksInPath()
    #if canImport(UIKit)
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try resolved.setResourceValues(values)
    #endif
    return resolved
  }

  private func start() {
    guard let installer, let support, let cache else { return }
    current = matches(try? installer.installed())
    guard current else { return }
    do {
      let guest = try directory(support.appendingPathComponent("runtime/rootfs", isDirectory: true))
      let linux = try directory(support.appendingPathComponent("linux-tools", isDirectory: true))
      let cache = try directory(cache)
      let home = guest.appendingPathComponent("root/.dsh", isDirectory: true)
      let workspace = guest.appendingPathComponent("root/workspace", isDirectory: true)
      let agents = guest.appendingPathComponent("root/.agents", isDirectory: true)
      for folder in [home, agents, workspace.appendingPathComponent("DSH-Go", isDirectory: true)] {
        guard folder.resolvingSymlinksInPath().path == folder.path else {
          throw EngineFailure("ios_invalid_path", "工作目录已被重定向。")
        }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
      }
      _ = ProfilePatchMigration.migrate(dshHome: home)
      // node_runner.cc always reads this app-owned patch if it exists. This
      // host has no phone-tool consent UI or iSH installation owner.
      try Data("[]".utf8).write(to: home.appendingPathComponent("ios-host.patch.json"), options: .atomic)
      let runner = try native ?? host.init()
      native = runner
      try runner.configureGuest([:])
      runner.updateLifecycle(foreground: lifecycle.foreground, continued: lifecycle.continued)
      NSTimeZone.resetSystemTimeZone()
      try runner.begin(runtime: installer.root.path, guest: guest.path, home: home.path, cache: cache.path,
                       linuxDirectory: linux.path, workspace: workspace.path, env: ["TZ": TimeZone.current.identifier])
      revision += 1
      failure = ""
      phase = "starting"
      let polling = DispatchSource.makeTimerSource(queue: queue)
      polling.schedule(deadline: .now(), repeating: .milliseconds(250))
      polling.setEventHandler { [weak self] in self?.collect() }
      timer = polling
      polling.resume()
    } catch {
      phase = "idle"
      failure = "mobile/start"
    }
  }

  private func stop(restartBy deadline: DispatchTime? = nil) {
    restartDeadline = deadline
    phase = "stopping"
    ready = nil
    lifecycle.runtime(baseUrl: nil, token: nil)
    native?.stop()
  }

  private func collect() {
    guard let native else { return }
    let state = native.currentState()
    _ = native.events()
    if let deadline = restartDeadline, deadline <= .now() {
      restartDeadline = nil
      failure = "mobile/restart-timeout"
    }
    switch state["phase"] as? String {
    case "running" where phase != "stopping":
      let prefix = "http://127.0.0.1:"
      guard let origin = state["baseUrl"] as? String, origin.hasPrefix(prefix),
            let port = UInt16(origin.dropFirst(prefix.count)), port > 0, origin == prefix + String(port),
            let token = state["token"] as? String, !token.isEmpty else {
        failure = "mobile/start"
        stop()
        return
      }
      ready = (Int(port), token)
      phase = "ready"
      lifecycle.runtime(baseUrl: origin, token: token)
    case "stopping":
      phase = "stopping"
      ready = nil
      lifecycle.runtime(baseUrl: nil, token: nil)
    case "idle", "exited", "error":
      // State() joins the old Node environment before another start is safe.
      timer?.cancel()
      timer = nil
      if state["exitCode"] as? Int == 70 {
        // Node reports heap pressure even if a stop raced its exit.
        restartDeadline = nil
        failure = "mobile/ios-memory"
      } else if phase != "stopping" {
        failure = phase == "starting" ? "mobile/start" : "mobile/exited"
      }
      ready = nil
      phase = "idle"
      lifecycle.runtime(baseUrl: nil, token: nil)
      if restartDeadline != nil {
        restartDeadline = nil
        start()
      }
    default:
      if phase == "ready" {
        failure = "mobile/exited"
        stop()
      }
    }
  }

  func observe(foreground: Bool, paused: (() -> Void)? = nil) {
    observe(paused) { $0.observe(foreground: foreground) }
  }

  func observe(voiceCall: Bool, paused: (() -> Void)? = nil) {
    observe(paused) { $0.observe(voiceCall: voiceCall) }
  }

  private func observe(_ paused: (() -> Void)?, _ update: @escaping (EmbeddedLifecycle) -> Void) {
    queue.async { [self] in
      self.paused = paused
      update(lifecycle)
      // The listener may have started or exited since the last timer tick.
      if timer != nil { collect() }
      acknowledgePause()
    }
  }

  private func acknowledgePause() {
    guard let paused else { return }
    let status = lifecycle.status()
    if phase != "ready" || status["acknowledgedRevision"] as? Int == status["revision"] as? Int {
      self.paused = nil
      paused()
    }
  }

  #if canImport(UIKit)
  @MainActor private var activity: WailsActivity?
  #endif
}

#if canImport(UIKit)
// This short task records suspension. It never grants background compute.
@MainActor private final class WailsActivity: NSObject {
  private let engine: WailsEngine
  private var task: UIBackgroundTaskIdentifier = .invalid
  private var owner: UUID?

  init(engine: WailsEngine) {
    self.engine = engine
    super.init()
    let center = NotificationCenter.default
    center.addObserver(self, selector: #selector(background), name: UIApplication.didEnterBackgroundNotification, object: nil)
    center.addObserver(self, selector: #selector(foreground), name: UIApplication.willEnterForegroundNotification, object: nil)
    let voice = WailsVoiceHost.shared
    voice.backgroundChanged = { [weak self] active in
      guard let self else { return }
      // Hangup or interruption can remove the last execution source while
      // backgrounded. Wait for this revision, not the original scene pause.
      let pause = !active && UIApplication.shared.applicationState == .background
      self.engine.observe(voiceCall: active, paused: pause ? self.pauseReceipt() : nil)
    }
    if voice.call.backgroundActive { engine.observe(voiceCall: true) }
    engine.observe(foreground: UIApplication.shared.applicationState != .background)
  }

  @objc private func background() {
    engine.observe(foreground: false, paused: pauseReceipt())
  }

  private func pauseReceipt() -> () -> Void {
    let ticket = UUID()
    owner = ticket
    if task == .invalid {
      task = UIApplication.shared.beginBackgroundTask(withName: "dsh.engine.pause") { [weak self] in self?.end() }
    }
    return { [weak self] in
      DispatchQueue.main.async {
        if self?.owner == ticket { self?.end() }
      }
    }
  }

  @objc private func foreground() {
    engine.observe(foreground: true)
    end()
  }

  private func end() {
    owner = nil
    guard task != .invalid else { return }
    UIApplication.shared.endBackgroundTask(task)
    task = .invalid
  }
}

@_cdecl("dsh_mobile_available")
public func dshMobileAvailable() -> Int32 {
  guard WailsEngine.payload != nil, let frameworks = Bundle.main.privateFrameworksPath else { return 0 }
  return FileManager.default.fileExists(atPath: frameworks + "/DshNodeHost.framework/DshNodeHost") ? 1 : 0
}

@_cdecl("dsh_mobile_command")
public func dshMobileCommand(_ raw: UnsafePointer<CChar>?) -> UnsafeMutablePointer<CChar>? {
  autoreleasepool {
    guard let raw, let action = String(validatingUTF8: raw), let state = WailsEngine.shared.command(action),
          let data = try? JSONSerialization.data(withJSONObject: state) else { return nil }
    return strdup(String(decoding: data, as: UTF8.self))
  }
}
#endif
