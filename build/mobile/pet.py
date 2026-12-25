"""Install the opt-in background pet in both generated Android hosts."""

import shutil
import xml.etree.ElementTree as ET
from pathlib import Path

HERE = Path(__file__).parent
STRINGS = {
    "en": ("Floating pet", "Floating pet is on", "Tap to return to DSH Go. Hold the pet to close it.", "Stop"),
    "zh": ("悬浮桌宠", "悬浮桌宠已开启", "点按返回 DSH Go，长按桌宠可关闭。", "关闭"),
    "ja": ("フローティングペット", "ペットを表示中", "タップで DSH Go に戻ります。ペットの長押しで終了します。", "終了"),
    "ko": ("플로팅 펫", "플로팅 펫 켜짐", "탭하면 DSH Go로 돌아갑니다. 펫을 길게 누르면 종료됩니다.", "종료"),
    "es": ("Mascota flotante", "Mascota flotante activa", "Toca para volver a DSH Go. Mantén pulsada la mascota para cerrarla.", "Cerrar"),
    "ru": ("Питомец поверх окон", "Питомец включён", "Нажмите, чтобы вернуться в DSH Go. Удерживайте питомца, чтобы скрыть его.", "Закрыть"),
}


def install(source, root, app, android):
    for permission in ("SYSTEM_ALERT_WINDOW", "FOREGROUND_SERVICE", "FOREGROUND_SERVICE_SPECIAL_USE"):
        ET.SubElement(root, "uses-permission", {android + "name": "android.permission." + permission})
    service = ET.SubElement(app, "service", {
        android + "name": ".PetOverlayService", android + "exported": "false",
        android + "foregroundServiceType": "specialUse",
    })
    ET.SubElement(service, "property", {
        android + "name": "android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE",
        android + "value": "Show the user-selected animated pet and its task activity over other apps until dismissed",
    })
    for name in ("PetOverlay.java", "PetOverlayService.java", "PetOverlayPolicy.java", "PetSprite.java"):
        shutil.copyfile(HERE / name, source / "java/com/wails/app" / name)
    for lang, values in STRINGS.items():
        labels = ET.Element("resources")
        for key, value in zip(("channel", "title", "hint", "stop"), values):
            ET.SubElement(labels, "string", name="pet_overlay_" + key).text = value
        folder = source / "res" / ("values" if lang == "en" else "values-" + lang)
        folder.mkdir(exist_ok=True)
        ET.ElementTree(labels).write(folder / "pet_overlay.xml", encoding="utf-8", xml_declaration=True)
