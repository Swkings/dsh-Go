"""Use the original Android launcher artwork and translations in both Wails APKs."""

from pathlib import Path
import shutil
import xml.etree.ElementTree as ET

HERE = Path(__file__).parent
RES = HERE.parents[1] / "app/android/app/src/main/res"


def install(source, app, android, package):
    main = app.find("activity")
    ET.SubElement(main, "meta-data", {
        android + "name": "android.app.shortcuts", android + "resource": "@xml/shortcuts",
    })
    ET.SubElement(app, "activity", {
        android + "name": ".HomeShortcutEntry", android + "exported": "false",
        android + "excludeFromRecents": "true", android + "noHistory": "true",
        android + "taskAffinity": "", android + "theme": "@android:style/Theme.NoDisplay",
    })

    dest = source / "java/com/wails/app"
    for name in ("HomeShortcutEntry", "HomeShortcutPolicy", "HomeShortcuts"):
        shutil.copyfile(HERE / (name + ".java"), dest / (name + ".java"))

    res = source / "res"
    (res / "xml").mkdir(exist_ok=True)
    menu = ET.parse(RES / "xml/shortcuts.xml")
    for intent in menu.findall("shortcut/intent"):
        action = intent.get(android + "action").rsplit(".", 1)[-1]
        intent.set(android + "action", "com.wails.app.action." + action)
        intent.set(android + "targetClass", "com.wails.app.HomeShortcutEntry")
        intent.set(android + "targetPackage", package)
    menu.write(res / "xml/shortcuts.xml", encoding="utf-8", xml_declaration=True)
    (res / "drawable").mkdir(exist_ok=True)
    for icon in ("new_chat", "voice", "chat"):
        for suffix in (".xml", "_glyph.xml"):
            path = "drawable/ic_shortcut_" + icon + suffix
            shutil.copyfile(RES / path, res / path)
    for folder in ("values", "values-night"):
        (res / folder).mkdir(exist_ok=True)
        shutil.copyfile(RES / folder / "entry_colors.xml", res / folder / "entry_colors.xml")
    for folder in ("values", "values-zh", "values-ja", "values-es", "values-ko", "values-ru"):
        strings = ET.parse(RES / folder / "entry_strings.xml")
        labels = ET.Element("resources")
        for key in ("shortcut_new_chat", "shortcut_voice_input"):
            labels.append(strings.find(f"string[@name='{key}']"))
        (res / folder).mkdir(exist_ok=True)
        ET.ElementTree(labels).write(res / folder / "entry_strings.xml", encoding="utf-8")
