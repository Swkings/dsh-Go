"""The dictation owner runs without Apple services or microphone access."""

from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import unittest

import ios_dictation as voice

HERE = Path(__file__).resolve().parent


class DictationTest(unittest.TestCase):
    def test_permission_locales(self):
        info = {"UIBackgroundModes": ["fetch"]}
        voice.install(info)
        voice.install(info)
        keys = {"NSCameraUsageDescription", "NSMicrophoneUsageDescription", "NSSpeechRecognitionUsageDescription"}
        self.assertEqual(info.pop("UIBackgroundModes"), ["fetch", "audio"])
        self.assertEqual(set(info), keys)
        with tempfile.TemporaryDirectory() as tmp:
            bundle = Path(tmp)
            voice.package(bundle)
            for lang in ("zh-Hans", "en", "ja", "es", "ko", "ru"):
                rel = Path(lang + ".lproj") / "InfoPlist.strings"
                messages = plistlib.loads((bundle / rel).read_bytes())
                self.assertEqual(set(messages), keys)
                self.assertIn("Apple", messages["NSSpeechRecognitionUsageDescription"])
                for key, text in messages.items():
                    self.assertIn(f'"{key}" = "{text}";', (voice.RUNNER / rel).read_text(encoding="utf-8"))

    @unittest.skipUnless(shutil.which("swiftc"), "requires Swift")
    def test_native_lifecycle(self):
        channel = voice.RUNNER / "VoiceChannel.swift"
        owner = HERE / "iosDictation.swift"
        flags = ["swiftc", "-swift-version", "5"]
        subprocess.run([*flags, "-parse", channel], check=True)
        subprocess.run([*flags, "-parse", "-D", "DSH_WAILS_RECORDER", channel,
                        HERE / "iosRecorder.swift", HERE / "iosSpeech.swift", owner], check=True)
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "dictation"
            subprocess.run([*flags, "-parse-as-library", "-module-cache-path", Path(tmp) / "modules",
                            owner, HERE / "iosDictationTests.swift", "-o", binary], check=True)
            subprocess.run([binary], timeout=12, check=True)


if __name__ == "__main__":
    unittest.main()
