"""Check speech ownership and terminal events without an iOS SDK."""

from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

import ios_engine

HERE = Path(__file__).resolve().parent


@unittest.skipUnless(shutil.which("swiftc"), "requires Swift")
class SpeechTest(unittest.TestCase):
    def test_speech(self):
        voice = ios_engine.RUNNER / "IOSCompanionVoice.swift"
        speech = HERE / "iosSpeech.swift"
        flags = ["swiftc", "-swift-version", "5"]
        subprocess.run([*flags, "-parse", voice], check=True)
        subprocess.run([*flags, "-parse", "-D", "DSH_WAILS_SPEECH", voice, speech], check=True)
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "speech"
            subprocess.run([*flags, "-parse-as-library", "-module-cache-path", Path(tmp) / "modules",
                            speech, HERE / "iosSpeechTests.swift", "-o", binary], check=True)
            subprocess.run([binary], timeout=10, check=True)


if __name__ == "__main__":
    unittest.main()
