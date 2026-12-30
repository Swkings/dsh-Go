"""Use the Flutter lock-screen text on every surface. No chat content crosses JNI."""

import json
from pathlib import Path
import shutil
import xml.etree.ElementTree as ET

HERE = Path(__file__).parent
APP = HERE.parents[1] / "app"


def install(source, root, android):
    # voice.install supplies POST_NOTIFICATIONS and the original status icon.
    ET.SubElement(root, "uses-permission", {android + "name": "android.permission.POST_PROMOTED_NOTIFICATIONS"})
    for name in ("ChatAlerts.java", "ChatAlertPolicy.java", "ChatProgress.java", "FocusProgress.java"):
        shutil.copyfile(HERE / name, source / "java/com/wails/app" / name)

    for lang in ("en", "zh", "ja", "ko", "es", "ru"):
        folder = "values" if lang == "en" else "values-" + lang
        labels = ET.Element("resources")
        original = ET.parse(APP / "android/app/src/main/res" / folder / "i18n_strings.xml")
        for name in ("live_channel", "notify_group_chats", "notify_channel_done", "notify_channel_done_description",
                     "notify_channel_failed", "notify_channel_failed_description",
                     "notify_channel_attention", "notify_channel_attention_description", "pet_open_chat"):
            labels.append(original.find(f"string[@name='{name}']"))
        progress = json.loads((APP / f"lib/l10n/parts/live_{lang}.arb").read_bytes())
        for kind in ("PublicRunning", "PublicWaiting", "ChipWorking", "ChipApproval", "ChipQuestion",
                     "FocusChipWorking", "FocusChipApproval", "FocusChipQuestion"):
            text = ET.SubElement(labels, "string", name="live_" + kind.lower())
            text.text = progress["live" + kind].replace("'", "\\'")
        strings = json.loads((APP / f"lib/l10n/parts/state_{lang}.arb").read_bytes())
        for kind in ("Approval", "Question", "Done", "Stopped", "Failed"):
            text = ET.SubElement(labels, "string", name="chat_alert_" + kind.lower())
            text.text = strings["stateAlertPublic" + kind].replace("'", "\\'")
        ET.ElementTree(labels).write(source / "res" / folder / "chat_alerts.xml", encoding="utf-8")
