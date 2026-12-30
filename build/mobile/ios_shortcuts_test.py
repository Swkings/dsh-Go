"""Wails host packaging checks, without invoking UIKit or codesigning."""

from pathlib import Path
import plistlib
import shutil
import tempfile
import unittest

import build
import ios_dictation
import ios_shortcuts


class ShortcutTest(unittest.TestCase):
    def test_localized_items(self):
        info = {"CFBundleIdentifier": "io.example.host"}
        ios_shortcuts.install(info)
        actions = info["UIApplicationShortcutItems"]
        self.assertEqual(
            [(item["UIApplicationShortcutItemType"], item["UIApplicationShortcutItemTitle"],
              item["UIApplicationShortcutItemIconSymbolName"]) for item in actions],
            [("io.example.host.new", "New chat", "square.and.pencil"), ("io.example.host.voice", "Voice input", "mic")],
        )
        with tempfile.TemporaryDirectory() as tmp:
            bundle = Path(tmp)
            ios_dictation.package(bundle, ios_shortcuts.TITLES)
            for locale in ("zh-Hans", "en", "ja", "es", "ru", "ko"):
                relative = Path(locale + ".lproj") / "InfoPlist.strings"
                messages = plistlib.loads((bundle / relative).read_bytes())
                self.assertEqual(set(messages), set(ios_dictation.KEYS + ios_shortcuts.TITLES))
                self.assertEqual(messages.pop("NSCameraUsageDescription"), ios_dictation.CAMERA_USAGE[locale])
                for key, value in messages.items():
                    self.assertIn(f'"{key}" = "{value}";', (ios_shortcuts.RUNNER / relative).read_text(encoding="utf-8"))

    @unittest.skipUnless(shutil.which(str(build.CLI)), "requires Wails iOS template generator")
    def test_native_entry(self):
        with tempfile.TemporaryDirectory() as tmp:
            app, info, _ = build.ios_host(Path(tmp))
            self.assertEqual([action["UIApplicationShortcutItemType"] for action in info["UIApplicationShortcutItems"]],
                             [info["CFBundleIdentifier"] + suffix for suffix in (".new", ".voice")])
            entry = (app / "replay_main.m").read_text()
            self.assertIn("dsh_handle_shortcut(options.shortcutItem)", entry)
            self.assertIn("performActionForShortcutItem:", entry)
            self.assertIn("completionHandler(dsh_handle_shortcut(item))", entry)
            self.assertIn("else if (self.window) openContext(scene, options.URLContexts)", entry)


if __name__ == "__main__":
    unittest.main()
