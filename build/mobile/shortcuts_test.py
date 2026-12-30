"""Generate each actual Wails Activity and manifest without building an APK."""

from pathlib import Path
import re
import shutil
import tempfile
import unittest
import xml.etree.ElementTree as ET

import build
import engine


@unittest.skipUnless(shutil.which(str(build.CLI)), "requires the Wails Android host generator")
class HomeShortcutsTest(unittest.TestCase):
    def test_launcher_entries(self):
        android = "{http://schemas.android.com/apk/res/android}"
        for embedded in (False, True):
            with self.subTest(embedded=embedded), tempfile.TemporaryDirectory() as tmp:
                project, _ = build.android_host(Path(tmp))
                if embedded:
                    engine.configure(project, "arm64-v8a", check_only=True)
                gradle = (project / "app/build.gradle").read_text()
                package = re.search(r'applicationId = "([^"]+)"', gradle)[1]
                self.assertEqual(package.endswith(".engine"), embedded)
                source = project / "app/src/main"
                app = ET.parse(source / "AndroidManifest.xml").find("application")
                activities = {item.get(android + "name"): item for item in app.findall("activity")}
                main = activities[".MainActivity"]
                self.assertEqual(main.get(android + "launchMode"), "singleTask")
                self.assertIn(("android.app.shortcuts", "@xml/shortcuts"), [
                    (node.get(android + "name"), node.get(android + "resource")) for node in main.findall("meta-data")
                ])
                entry = activities[".HomeShortcutEntry"]
                self.assertEqual(entry.get(android + "exported"), "false")
                self.assertEqual(entry.get(android + "taskAffinity"), "")
                self.assertEqual(entry.get(android + "excludeFromRecents"), "true")
                self.assertFalse(entry.findall("intent-filter"))

                menu = ET.parse(source / "res/xml/shortcuts.xml").findall("shortcut/intent")
                self.assertEqual([node.get(android + "action") for node in menu],
                                 ["com.wails.app.action.NEW_CHAT", "com.wails.app.action.VOICE_INPUT"])
                for node in menu:
                    self.assertEqual(node.get(android + "targetClass"), "com.wails.app.HomeShortcutEntry")
                    self.assertEqual(node.get(android + "targetPackage"), package)
                for lang in ("values", "values-zh", "values-ja", "values-es", "values-ko", "values-ru"):
                    labels = ET.parse(source / "res" / lang / "entry_strings.xml").findall("string")
                    self.assertEqual({label.get("name") for label in labels},
                                     {"shortcut_new_chat", "shortcut_voice_input"})
                host = (source / "java/com/wails/app/MainActivity.java").read_text()
                self.assertEqual(host.count("void onNewIntent("), 1)
                self.assertIn("if (savedInstanceState == null) takeLauncherAction(getIntent());", host)
                self.assertIn("replay.receive(this, intent);", host)
                self.assertIn("takeLauncherAction(intent);", host)
                self.assertIn("HomeShortcutEntry.take(intent)", host)
                self.assertIn('!(WAILS_SCHEME + "://" + WAILS_HOST + "/").equals(webView.getUrl())', host)
                self.assertIn("dsh:home-shortcut", host)
                self.assertIn("dsh:open-companion", host)


if __name__ == "__main__":
    unittest.main()
