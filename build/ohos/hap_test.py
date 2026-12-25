"""Test staging with the real OHOS Vite output. ELF headers and HAP ZIPs are format fixtures."""

import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
import zipfile

if __package__:
    from . import hap
else:
    import hap


class Staging(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.out = Path(scratch.name)
        self.web = self.out / "web/index.html"
        self.web.parent.mkdir()
        shutil.copyfile(hap.OUT / "web/index.html", self.web)
        (self.out / hap.LIBDIR).mkdir(parents=True)
        for name in hap.LIBS:
            (self.out / hap.LIBDIR / name).write_bytes(b"\x7fELF\x02\x01" + bytes(10) + b"\x03\x00\xb7\x00")

    def test_stage_profiles(self):
        for public, platform in [(False, "HarmonyOS"), (True, "OpenHarmony")]:
            project = hap.stage(self.out, public)
            entry = project / "entry"
            main = entry / "src/main"
            self.assertEqual((main / hap.PAGE).read_bytes(), self.web.read_bytes())
            self.assertCountEqual([item.name for item in (entry / hap.LIBDIR).iterdir()], hap.LIBS)
            self.assertTrue((entry / "oh_modules/libdsh_ark.so/index.d.ts").is_file())
            self.assertTrue((main / "resources/base/media/start_icon.png").is_file())
            app = json.loads((project / "AppScope/app.json5").read_bytes())["app"]
            self.assertEqual(app["bundleName"], "io.github.swkings.dshgo")
            product = json.loads((project / "build-profile.json5").read_bytes())["app"]["products"][0]
            self.assertEqual(product["runtimeOS"], platform)
            module = json.loads((main / "module.json5").read_bytes())["module"]
            self.assertEqual(module["requestPermissions"], [{"name": "ohos.permission.INTERNET"}])
            self.assertEqual(module["abilities"][0]["skills"], [
                {"entities": ["entity.system.home"], "actions": ["action.system.home"]}])
            self.assertTrue((main / module["abilities"][0]["srcEntry"]).is_file())

    def test_reject_invalid_inputs_before_replacement(self):
        project = hap.stage(self.out, False)
        self.web.write_bytes(self.web.read_bytes().replace(b'<script type="module">', b'<script type="module">bad;'))
        with self.assertRaisesRegex(SystemExit, "content security policy"):
            hap.stage(self.out, False)
        shutil.copyfile(hap.OUT / "web/index.html", self.web)
        lib = self.out / hap.LIBDIR / hap.LIBS[1]
        lib.write_bytes(b"\x7fELF\x02\x01" + bytes(10) + b"\x03\x00\x3e\x00")
        with self.assertRaisesRegex(SystemExit, "arm64"):
            hap.stage(self.out, False)
        lib.unlink()
        with self.assertRaisesRegex(SystemExit, "Missing"):
            hap.stage(self.out, False)
        self.assertEqual((project / "entry/src/main" / hap.PAGE).read_bytes(), self.web.read_bytes())

    def test_hap_checks(self):
        project = hap.stage(self.out, False)
        result = project / hap.HAP
        result.parent.mkdir(parents=True)
        main = project / "entry/src/main"
        with zipfile.ZipFile(result, "w") as archive:
            archive.write(main / hap.PAGE, hap.PAGE)
            archive.write(main / "module.json5", "module.json")
            archive.writestr("ets/modules.abc", b"fixture")
            for name in hap.LIBS:
                archive.write(project / "entry" / hap.LIBDIR / name, hap.LIBDIR / name)
        self.assertEqual(hap.verify(project), result)
        with zipfile.ZipFile(result, "a") as archive:
            archive.writestr("resources/rawfile/injected.html", b"")
        with self.assertRaisesRegex(SystemExit, "ArkWeb"):
            hap.verify(project)


class Sources(unittest.TestCase):
    def test_document_channel_types(self):
        main = hap.HERE / "app/entry/src/main"
        with tempfile.TemporaryDirectory() as temp:
            work = Path(temp)
            shutil.copyfile(main / "ets/DocumentBridge.ets", work / "DocumentBridge.ts")
            types = main / "cpp/types/libdsh_ark/index.d.ts"
            hap.write_json(work / "tsconfig.json", {"compilerOptions": {
                "noEmit": True, "strict": True, "target": "ES2022", "module": "ESNext",
                "moduleResolution": "bundler", "paths": {"libdsh_ark.so": [str(types)]},
            }})
            subprocess.run([hap.ROOT / "frontend/node_modules/.bin/tsc", "-p", work], check=True)


if __name__ == "__main__":
    unittest.main()
