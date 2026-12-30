"""WidgetKit packaging and portable Swift snapshot tests. No App Group required."""

import json
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import Mock

import ios_share
import ios_widget


class IOSWidgetTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def test_extension(self):
        for sdk in ("iphonesimulator", "iphoneos"):
            bundle = self.root / sdk / "DSH Go.app"
            props = dict(CFBundleIdentifier="io.example.go", MinimumOSVersion="16.4",
                         CFBundleVersion="7", CFBundleShortVersionString="2.3.3")
            ios_widget.install(props)
            entitlements = ios_share.prepare(props, self.root)
            run = Mock()
            ios_widget.package(run, sdk, "sdk", "triple", bundle, props, entitlements)
            folder = bundle / "PlugIns/CompanionWidget.appex"
            widget = plistlib.loads((folder / "Info.plist").read_bytes())
            self.assertNotIn("$(", str(widget))
            self.assertNotIn("DSHCompanionAccessGroup", widget)
            self.assertEqual(widget["CFBundleIdentifier"], "io.example.go.widget")
            self.assertTrue(props["NSSupportsLiveActivities"])
            self.assertEqual(widget["DSHLiveURL"], "io.example.go://open/live/")
            self.assertEqual(widget["DSHCompanionURL"], "io.example.go://open/companion")
            self.assertEqual(widget["NSExtension"]["NSExtensionPointIdentifier"], "com.apple.widgetkit-extension")
            for key in ("DSHLiveURL", "DSHShareGroup", "DSHCompanionURL", "MinimumOSVersion", "CFBundleVersion",
                        "CFBundleShortVersionString"):
                self.assertEqual(widget[key], props[key])

            swift = run.call_args_list[0].args
            self.assertIn("-application-extension", swift)
            self.assertIn("DSH_WAILS_WIDGET", swift)
            self.assertIn(("-framework", "ActivityKit"), zip(swift, swift[1:]))
            self.assertNotIn("_NSExtensionMain", swift)
            self.assertEqual([p.name for p in swift if isinstance(p, Path) and p.suffix == ".swift"],
                             ["iosLive.swift", "iosLiveWidget.swift", "CompanionWidget.swift", "iosWidget.swift"])
            self.assertEqual(swift[-1], folder / widget["CFBundleExecutable"])
            for language in ("en", "zh-Hans", "ja", "ko", "es", "ru"):
                messages = plistlib.loads((folder / (language + ".lproj") / "Localizable.strings").read_bytes())
                lang = "zh" if language == "zh-Hans" else language
                for target, part, key in (
                    ("running", "live", "livePublicRunning"), ("stale", "live", "liveStale"),
                    ("approval", "state", "stateAlertPublicApproval"), ("question", "state", "stateAlertPublicQuestion"),
                    ("open", "hive", "hiveOpenChat"),
                ):
                    labels = json.loads((ios_widget.APP / f"lib/l10n/parts/{part}_{lang}.arb").read_bytes())
                    value = messages.pop("live." + target)
                    self.assertEqual(value, labels[key])
                    self.assertTrue(value and "{" not in value)
                self.assertEqual(set(messages), {"snack", "play", "rest", "asleep", "waiting", "room", "visit"})
                self.assertTrue(all(messages.values()))

            if sdk == "iphonesimulator":
                self.assertEqual(run.call_args.args, ("codesign", "--force", "--sign", "-", "--entitlements",
                                                      entitlements, folder))
            else:
                self.assertEqual(run.call_count, 1)

    @unittest.skipUnless(shutil.which("swiftc"), "requires Swift")
    def test_swift_snapshot(self):
        view = ios_widget.SOURCES / "CompanionWidget.swift"
        source = ios_widget.HERE / "iosWidget.swift"
        shared = ios_widget.HERE / "iosLive.swift"
        live_widget = ios_widget.HERE / "iosLiveWidget.swift"
        flags = ["swiftc", "-swift-version", "5"]
        subprocess.run([*flags, "-parse", view], check=True)
        subprocess.run([*flags, "-parse", "-target", "arm64-apple-ios16.4", "-D", "DSH_WAILS_WIDGET",
                        view, source, shared, live_widget], check=True)
        binary = self.root / "snapshot"
        subprocess.run([*flags, "-parse-as-library", "-module-cache-path", self.root / "modules",
                        source, shared, ios_widget.HERE / "iosWidgetTests.swift", "-o", binary], check=True)
        subprocess.run([binary, self.root / "snapshot.json"], check=True)


if __name__ == "__main__":
    unittest.main()
