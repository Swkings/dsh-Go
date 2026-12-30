"""Exercise the real Wails host without launching a camera or building an APK."""

from pathlib import Path
import shutil
import tempfile
import unittest
import xml.etree.ElementTree as ET

import build
import engine


class CameraTest(unittest.TestCase):
    @unittest.skipUnless(shutil.which(str(build.CLI)), "requires Wails")
    def test_private_camera_output(self):
        for embedded in (False, True):
            with self.subTest(embedded=embedded), tempfile.TemporaryDirectory() as tmp:
                project, _ = build.android_host(Path(tmp))
                if embedded:
                    engine.configure(project, "arm64-v8a", check_only=True)
                self.check_host(project / "app/src/main")

    def check_host(self, source):
        android = "{http://schemas.android.com/apk/res/android}"
        root = ET.parse(source / "AndroidManifest.xml")
        for permission in root.findall("uses-permission"):
            self.assertNotIn(permission.get(android + "name"), {
                "android.permission." + name for name in
                ("CAMERA", "READ_MEDIA_IMAGES", "READ_EXTERNAL_STORAGE", "WRITE_EXTERNAL_STORAGE")
            })
        provider = root.find("application/provider[@" + android + "authorities='${applicationId}.chat-camera']")
        self.assertEqual(provider.get(android + "name"), "androidx.core.content.FileProvider")
        self.assertEqual(provider.get(android + "exported"), "false")
        self.assertEqual(provider.get(android + "grantUriPermissions"), "true")
        self.assertEqual(provider.find("meta-data").get(android + "resource"), "@xml/chat_camera")
        paths = ET.parse(source / "res/xml/chat_camera.xml").getroot()
        self.assertEqual([(node.tag, node.get("path")) for node in paths], [("cache-path", "chat-camera/")])
        java = source / "java/com/wails/app"
        activity = (java / "MainActivity.java").read_text()
        self.assertIn("camera = new ChatCamera(this, webView);", activity)
        self.assertIn("camera.retire();", activity)
        self.assertIn("camera.close();", activity)
        for name in ("CameraFile", "ChatCamera", "SharedPhotos"):
            self.assertTrue((java / (name + ".java")).is_file())


if __name__ == "__main__":
    unittest.main()
