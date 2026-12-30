"""Reuse Runner's static Home Screen items in the Wails bundle namespace."""

from pathlib import Path
import plistlib

RUNNER = Path(__file__).resolve().parents[2] / "app/ios/Runner"
TITLES = ("New chat", "Voice input")


def install(info):
    original = plistlib.loads((RUNNER / "Info.plist").read_bytes())
    items = []
    for item in original["UIApplicationShortcutItems"]:
        action = item["UIApplicationShortcutItemType"].rsplit(".", 1)[-1]
        if action in ("new", "voice"):
            item["UIApplicationShortcutItemType"] = info["CFBundleIdentifier"] + "." + action
            items.append(item)
    info["UIApplicationShortcutItems"] = items
