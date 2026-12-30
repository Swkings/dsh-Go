"""Generate the iOS entry, run the portable tap policy and check notification privacy."""

import json
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import unittest

import build
import ios_chat_alerts as alerts

HERE = Path(__file__).resolve().parent


class ChatAlertTest(unittest.TestCase):
    def test_public_messages(self):
        with tempfile.TemporaryDirectory() as tmp:
            bundle = Path(tmp)
            alerts.package(bundle)
            for lang in ("en", "zh", "es", "ja", "ko", "ru"):
                folder = bundle / ("zh-Hans.lproj" if lang == "zh" else lang + ".lproj")
                labels = plistlib.loads((folder / "ChatAlerts.strings").read_bytes())
                state = json.loads((alerts.PARTS / f"state_{lang}.arb").read_bytes())
                hive = json.loads((alerts.PARTS / f"hive_{lang}.arb").read_bytes())
                self.assertEqual(set(labels), {"Open", "Approval", "Question", "Done", "Stopped", "Failed"})
                self.assertEqual(labels.pop("Open"), hive["hiveOpenChat"])
                for key, value in labels.items():
                    self.assertEqual(value, state["stateAlertPublic" + key])
                    self.assertNotIn("{", value)

    @unittest.skipUnless(shutil.which(str(build.CLI)), "requires the Wails iOS template")
    def test_wails_entry(self):
        with tempfile.TemporaryDirectory() as temp:
            app, _, _ = build.ios_host(Path(temp))
            entry = (app / "replay_main.m").read_text()
            self.assertLess(entry.index("[super application:app didFinishLaunchingWithOptions:options]"),
                            entry.index("if (started) dsh_chat_alert_install();"))
            self.assertIn("options.notificationResponse", entry)
            self.assertIn("UNNotificationDefaultActionIdentifier", entry)
            self.assertIn("dsh_chat_alert_launch(response.notification.request.identifier.UTF8String,", entry)
            self.assertIn("dsh_handle_shortcut(options.shortcutItem)", entry)
            self.assertIn("openContext(scene, options.URLContexts)", entry)
            code = (HERE / "iosChatAlerts.swift").read_text()
            self.assertIn("delegate.previous = center.delegate", code)
            self.assertIn("let status = await permission(request: false)", code)
            prompt = code.index("guard request, UIApplication.shared.applicationState == .active")
            self.assertLess(prompt, code.index("center.requestAuthorization("))
            self.assertLess(prompt, code.index("UIApplication.shared.open(url)"))
            self.assertIn("content.sound = silent ? nil : .default", code)
            self.assertNotIn("content.userInfo", code)
            self.assertNotIn("UNNotificationAction(", code)
            self.assertNotIn("removeAll", code)
            self.assertIn('case "live.status":', code)
            self.assertIn("ChatLiveHost.lookup(String(cString: url))", code)
            self.assertIn("ChatLiveState.Phase(rawValue: action)", code)
            self.assertLess(code.index("await ChatLiveHost.display(nil)"), code.index('guard action == "clear"'))
            self.assertLess(code.index('guard action == "clear"'), code.index("center.pendingNotificationRequests()"))

    @unittest.skipUnless(shutil.which("swiftc"), "requires Swift")
    def test_route_policy(self):
        source = HERE / "iosChatAlerts.swift"
        flags = ["swiftc", "-swift-version", "5"]
        subprocess.run([*flags, "-parse", "-target", "arm64-apple-ios16.4", source, HERE / "iosLive.swift",
                        HERE / "iosLiveHost.swift"], check=True)
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "alerts"
            subprocess.run([*flags, "-parse-as-library", "-module-cache-path", Path(tmp) / "modules",
                            source, HERE / "iosChatAlertsTests.swift", "-o", binary], check=True)
            subprocess.run([binary], timeout=12, check=True)


if __name__ == "__main__":
    unittest.main()
