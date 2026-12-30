"""Exercise both generated Android hosts without building or installing an APK."""

import json
from pathlib import Path
import shutil
import tempfile
import unittest
import xml.etree.ElementTree as ET

import build
import engine


@unittest.skipUnless(shutil.which(str(build.CLI)), "requires the Wails Android host generator")
class ChatAlertsTest(unittest.TestCase):
    def test_generated_hosts(self):
        android = "{http://schemas.android.com/apk/res/android}"
        for embedded in (False, True):
            with self.subTest(embedded=embedded), tempfile.TemporaryDirectory() as tmp:
                project, _ = build.android_host(Path(tmp))
                if embedded:
                    engine.configure(project, "arm64-v8a", check_only=True)
                source = project / "app/src/main"
                tree = ET.parse(source / "AndroidManifest.xml")
                permissions = [p.get(android + "name") for p in tree.findall("uses-permission")]
                self.assertEqual(permissions.count("android.permission.POST_NOTIFICATIONS"), 1)
                self.assertEqual(permissions.count("android.permission.POST_PROMOTED_NOTIFICATIONS"), 1)
                activities = {a.get(android + "name"): a for a in tree.findall("application/activity")}
                self.assertEqual(activities[".HomeShortcutEntry"].get(android + "exported"), "false")
                self.assertEqual(activities[".MainActivity"].get(android + "launchMode"), "singleTask")
                java = source / "java/com/wails/app"
                host = (java / "MainActivity.java").read_text()
                self.assertEqual(host.count("void onNewIntent("), 1)
                self.assertIn("takeLauncherAction(intent);", host)
                self.assertLess(host.index("ChatAlerts.attach(this);"),
                                host.index("if (savedInstanceState == null) takeLauncherAction(getIntent());"))
                self.assertIn('ChatAlerts.clicked(shortcut.substring("alert.".length()));', host)
                self.assertIn("HomeShortcutEntry.take(intent)", host)
                self.assertIn("replay.receive(this, intent);", host)
                alerts = (java / "ChatAlerts.java").read_text()
                self.assertIn("new Intent(app, HomeShortcutEntry.class)", alerts)
                self.assertIn("PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT", alerts)
                self.assertIn(".setPublicVersion(redacted)", alerts)
                self.assertIn(".setSilent(silent)", alerts)
                self.assertIn("ChatProgress.clear(manager)", alerts)
                progress = (java / "ChatProgress.java").read_text()
                self.assertIn("manager.canPostPromotedNotifications()", progress)
                self.assertIn("FocusProgress.allowed(app)", progress)
                self.assertLess(progress.index('!"granted".equals(status)'), progress.index("createNotificationChannel"))
                self.assertIn("PendingIntent.getActivity(app, ID,", progress)
                self.assertIn("manager.cancel(CHANNEL, ID)", progress)
                self.assertNotIn(".addAction(", progress)
                self.assertIn("canShowFocus", (java / "FocusProgress.java").read_text())
                self.assertNotIn(".addAction(", alerts)
                self.assertNotIn(".putExtra(", alerts[alerts.index("private static PendingIntent tap("):])
                self.assertIn("String status = permission(manager, false);", alerts)
                self.assertNotIn(".cancelAll(", alerts)
                self.assertTrue((source / "res/drawable/ic_stat_dsh.xml").is_file())
                self.check_strings(source)

    def check_strings(self, source):
        for lang in ("en", "zh", "ja", "ko", "es", "ru"):
            folder = "values" if lang == "en" else "values-" + lang
            original = ET.parse(build.ROOT / "app/android/app/src/main/res" / folder / "i18n_strings.xml")
            strings = json.loads((build.ROOT / f"app/lib/l10n/parts/state_{lang}.arb").read_bytes())
            generated = ET.parse(source / "res" / folder / "chat_alerts.xml")
            labels = {item.get("name"): item.text for item in generated.findall("string")}
            self.assertEqual(labels["pet_open_chat"], original.find("string[@name='pet_open_chat']").text)
            live = json.loads((build.ROOT / f"app/lib/l10n/parts/live_{lang}.arb").read_bytes())
            for key in ("PublicRunning", "PublicWaiting", "ChipWorking", "ChipApproval", "ChipQuestion",
                        "FocusChipWorking", "FocusChipApproval", "FocusChipQuestion"):
                self.assertEqual(labels["live_" + key.lower()], live["live" + key].replace("'", "\\'"))
            for name in ("Approval", "Question", "Done", "Stopped", "Failed"):
                self.assertEqual(labels["chat_alert_" + name.lower()], strings["stateAlertPublic" + name])


if __name__ == "__main__":
    unittest.main()
