"""Install the same opt-in microphone service in both Wails Android hosts."""

import shutil
import xml.etree.ElementTree as ET
from pathlib import Path

HERE = Path(__file__).parent
RES = HERE.parents[1] / "app/android/app/src/main/res"


def install(source, root, app, android):
    # pet.install already declares FOREGROUND_SERVICE. build.py supplies RECORD_AUDIO.
    for permission in ("POST_NOTIFICATIONS", "FOREGROUND_SERVICE_MICROPHONE", "WAKE_LOCK"):
        ET.SubElement(root, "uses-permission", {android + "name": "android.permission." + permission})
    ET.SubElement(app, "service", {
        android + "name": ".VoiceCallService", android + "exported": "false",
        android + "foregroundServiceType": "microphone",
    })
    for name in ("VoiceBackground.java", "VoiceMicrophone.java", "VoiceCapturePolicy.java",
                 "VoiceCallService.java", "VoiceCallPolicy.java"):
        shutil.copyfile(HERE / name, source / "java/com/wails/app" / name)

    drawable = source / "res/drawable"
    drawable.mkdir(exist_ok=True)
    shutil.copyfile(RES / "drawable/ic_stat_dsh.xml", drawable / "ic_stat_dsh.xml")
    for lang in ("values", "values-zh", "values-ja", "values-ko", "values-es", "values-ru"):
        strings = ET.parse(RES / lang / "i18n_strings.xml")
        labels = ET.Element("resources")
        for key in ("channel", "channel_description", "title", "running", "muted", "mute", "unmute", "hang_up"):
            labels.append(strings.find(f"string[@name='voice_call_{key}']"))
        folder = source / "res" / lang
        folder.mkdir(exist_ok=True)
        ET.ElementTree(labels).write(folder / "voice_call.xml", encoding="utf-8", xml_declaration=True)
