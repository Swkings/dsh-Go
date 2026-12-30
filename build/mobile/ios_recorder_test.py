"""Exercise native recording and call ownership without microphone or network access."""

from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

import ios_engine

HERE = Path(__file__).resolve().parent


@unittest.skipUnless(shutil.which("swiftc"), "requires Swift")
class RecorderTest(unittest.TestCase):
    def test_shared_recorder(self):
        runner = ios_engine.RUNNER
        voice = runner / "VoiceChannel.swift"
        recorder = HERE / "iosRecorder.swift"
        flags = ["swiftc", "-swift-version", "5"]
        subprocess.run([*flags, "-parse", voice], check=True)
        subprocess.run([*flags, "-parse", "-D", "DSH_WAILS_RECORDER", voice,
                        runner / "IOSAudioSessionCoordinator.swift", runner / "PetOverlay/PetOverlayState.swift",
                        recorder, HERE / "iosVoiceHost.swift", HERE / "iosVoiceCall.swift",
                        HERE / "iosDictation.swift"], check=True)
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "capture"
            subprocess.run([*flags, "-parse-as-library", "-module-cache-path", Path(tmp) / "modules",
                            recorder, HERE / "iosRecorderTests.swift", "-o", binary], check=True)
            subprocess.run([binary], timeout=10, check=True)

    def test_voice_call(self):
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "voice-call"
            subprocess.run(["swiftc", "-swift-version", "5", "-parse-as-library",
                            "-module-cache-path", Path(tmp) / "modules",
                            HERE / "iosVoiceCall.swift", HERE / "iosVoiceCallTests.swift",
                            "-o", binary], check=True)
            subprocess.run([binary], timeout=10, check=True)


if __name__ == "__main__":
    unittest.main()
