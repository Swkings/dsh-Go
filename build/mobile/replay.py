"""Document VIEW and share-sheet intake in both generated Wails Android clients."""

import shutil
import xml.etree.ElementTree as ET
from pathlib import Path


def install(source, app, android):
    activity = app.find("activity")
    if activity.get(android + "name") != ".MainActivity" or activity.get(android + "launchMode") != "singleTask":
        raise SystemExit("Review document delivery against the new Wails Activity")
    view = ET.SubElement(activity, "intent-filter")
    ET.SubElement(view, "action", {android + "name": "android.intent.action.VIEW"})
    ET.SubElement(view, "category", {android + "name": "android.intent.category.DEFAULT"})
    ET.SubElement(view, "data", {android + "scheme": "content"})
    for mime in ("application/vnd.dshgo+json", "application/octet-stream"):
        ET.SubElement(view, "data", {android + "mimeType": mime})
    send = ET.SubElement(activity, "intent-filter")
    for action in ("SEND", "SEND_MULTIPLE"):
        ET.SubElement(send, "action", {android + "name": "android.intent.action." + action})
    ET.SubElement(send, "category", {android + "name": "android.intent.category.DEFAULT"})
    for mime in ("text/*", "application/json", "image/jpeg", "image/png", "application/vnd.dshgo+json",
                 "application/octet-stream", "application/pdf",
                 "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
                 "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
                 "application/vnd.openxmlformats-officedocument.presentationml.presentation"):
        ET.SubElement(send, "data", {android + "mimeType": mime})
    for name in ("ReplayIntake.java", "ReplayFile.java", "ShareInput.java", "PhotoFile.java",
                 "SharedBatch.java", "SharedPhotos.java", "SharedDocuments.java", "SharedMixed.java"):
        shutil.copyfile(Path(__file__).with_name(name), source / "java/com/wails/app" / name)


def wire_activity(text):
    # widget.wire_activity owns onNewIntent and verifies the main document.
    hooks = {
        "private WebView webView;": "private final ReplayIntake replay = new ReplayIntake();",
        "bridge.initialize();": "if (savedInstanceState == null) replay.receive(this, getIntent());",
        "super.onNewIntent(intent);": "replay.receive(this, intent);",
        "super.onResume();": "replay.foreground(true);",
        "super.onPause();": "replay.foreground(false);",
        "protected void onDestroy() {": "replay.page(false);\n        replay.clear();",
        "companionReady = false;": "        replay.page(false);",
        'companionReady = (WAILS_SCHEME + "://" + WAILS_HOST + "/").equals(url);':
            "        replay.page(companionReady && url.equals(view.getUrl()));",
    }
    for anchor, code in hooks.items():
        if text.count(anchor) != 1:
            raise SystemExit("Review replay handoff against the generated Wails Activity")
        indent = "    " if anchor == "private WebView webView;" else "        "
        text = text.replace(anchor, anchor + "\n" + indent + code)
    return text
