"""Keep the Wails host's camera and voice permission prompts in sync with Runner."""

from pathlib import Path
import plistlib
import re

RUNNER = Path(__file__).resolve().parents[2] / "app/ios/Runner"
KEYS = ("NSCameraUsageDescription", "NSMicrophoneUsageDescription", "NSSpeechRecognitionUsageDescription")


def install(info):
    original = plistlib.loads((RUNNER / "Info.plist").read_bytes())
    info.update({key: original[key] for key in KEYS})
    modes = info.setdefault("UIBackgroundModes", [])
    if "audio" not in modes:
        modes.append("audio")


def package(bundle, shortcut_titles=()):
    for lang in ("en", "zh-Hans", "es", "ja", "ko", "ru"):
        source = RUNNER / (lang + ".lproj") / "InfoPlist.strings"
        messages = dict(re.findall(r'^"([^"]+)" = "([^"]*)";$', source.read_text(encoding="utf-8"), re.M))
        selected = {key: messages[key] for key in (*KEYS, *shortcut_titles)}
        target = bundle / (lang + ".lproj")
        target.mkdir(exist_ok=True)
        (target / source.name).write_bytes(plistlib.dumps(selected, fmt=plistlib.FMT_BINARY))
