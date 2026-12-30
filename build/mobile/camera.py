"""Attach the chat camera to the local document in both Android hosts."""

from pathlib import Path
import shutil
import xml.etree.ElementTree as ET


def install(source, app, android):
    # Grant the camera only its output URI. Keep the Wails general-purpose
    # capture provider and broad camera permission out of the manifest.
    provider = ET.SubElement(app, "provider", {
        android + "name": "androidx.core.content.FileProvider",
        android + "authorities": "${applicationId}.chat-camera",
        android + "exported": "false", android + "grantUriPermissions": "true",
    })
    ET.SubElement(provider, "meta-data", {
        android + "name": "android.support.FILE_PROVIDER_PATHS",
        android + "resource": "@xml/chat_camera",
    })
    paths = ET.Element("paths")
    ET.SubElement(paths, "cache-path", name="photo", path="chat-camera/")
    ET.ElementTree(paths).write(source / "res/xml/chat_camera.xml", encoding="utf-8")
    for name in ("ChatCamera.java", "CameraFile.java"):
        shutil.copyfile(Path(__file__).with_name(name), source / "java/com/wails/app" / name)


def wire_activity(text):
    hooks = {
        "private WailsBridge bridge;": "private ChatCamera camera;",
        'webView.addJavascriptInterface(new WailsJSBridge(bridge, webView), "wails");':
            "    camera = new ChatCamera(this, webView);",
        "super.onPageStarted(view, url, favicon);": "            camera.retire();",
        "protected void onDestroy() {": "    if (camera != null) camera.close();",
    }
    for anchor, code in hooks.items():
        if text.count(anchor) != 1:
            raise SystemExit("Review camera ownership against the generated Wails Activity")
        text = text.replace(anchor, anchor + "\n    " + code)
    return text
