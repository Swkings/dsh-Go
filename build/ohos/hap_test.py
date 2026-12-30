"""Test staging with the real OHOS Vite output. ELF headers and HAP ZIPs are format fixtures."""

import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest import mock
import zipfile

if __package__:
    from . import hap
else:
    import hap


def runtime_fixture(path, corrupt=False):
    engine = hap.engine_stage()
    files = [{"path": name, "size": 1, "sha256": hashlib.sha256(b"x").hexdigest()}
             for name in engine.runtime.required_entries()]
    manifest = {"schema": 1, "runtimeVersion": "fixture", "nodeVersion": "24.22.1",
                "dshVersion": engine.COMPOSITION["dshVersion"], "files": files}
    inner = io.BytesIO()
    with zipfile.ZipFile(inner, "w") as archive:
        def add(name, payload, method):
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            archive.writestr(info, payload, compress_type=method)
        add("manifest.json", json.dumps(manifest), zipfile.ZIP_STORED)
        for item in files:
            add("files/" + item["path"], b"y" if corrupt else b"x", zipfile.ZIP_DEFLATED)
    with zipfile.ZipFile(path, "w") as bundle:
        bundle.writestr(engine.runtime.ASSET, inner.getvalue())
    return inner.getvalue()


def pack_ui(archive, main):
    for path in (hap.PAGE, hap.FORM_PROFILE, *hap.WIDGET_MEDIA):
        archive.write(main / path, path)
    archive.writestr("ets/modules.abc", b"fixture")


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
            self.check_recorder(main)
            skills = [
                {"entities": ["entity.system.home"], "actions": ["action.system.home"]},
                {"entities": ["entity.system.browsable"], "actions": ["ohos.want.action.viewData"],
                 "uris": [{"scheme": "dshgo", "host": "open", "path": "companion"}]}]
            if not public:
                skills.append({"actions": ["ohos.want.action.sendData"], "uris": [
                    {"scheme": "file", "utd": "general.text", "maxFileSupported": 1}]})
            self.assertEqual(module["abilities"][0]["skills"], skills)
            adapter = (main / "ets/ShareSource.ets").read_text()
            self.assertEqual("@kit.ShareKit" in adapter, not public)
            self.assertEqual((main / "ets/HmsShareKit.ets").is_file(), not public)
            hap.check_permissions(module, False)
            self.assertTrue((main / module["abilities"][0]["srcEntry"]).is_file())
            self.check_vault(main)
            self.check_widget(main)

    def check_widget(self, main):
        original = hap.ROOT / "app/ohos/entry/src/main"
        module = json.loads((main / "module.json5").read_bytes())["module"]
        expected = json.loads((original / "module.json5").read_bytes())["module"]["extensionAbilities"]
        self.assertEqual(module["extensionAbilities"], [item for item in expected if item["name"] == "CompanionFormAbility"])
        profile = json.loads((main / hap.FORM_PROFILE).read_bytes())["forms"]
        self.assertEqual([item["name"] for item in profile], ["companion_room"])
        for path in (module["extensionAbilities"][0]["srcEntry"], profile[0]["src"], hap.FORM_PROFILE,
                     "ets/companion/CompanionWidgetStore.ets", "ets/companion/CompanionWidgetForms.ets",
                     "ets/companion/CompanionWidgetData.ets", *hap.WIDGET_MEDIA):
            self.assertEqual((main / path).read_bytes(), (original / path).read_bytes())
        self.assertFalse((main / "ets/plugins/CompanionWidgetPlugin.ets").exists())
        for lang in ("base", "zh_CN", "ru_RU", "ja_JP", "es_ES", "ko_KR"):
            source = "en_US" if lang == "base" else lang
            arb = json.loads((hap.ROOT / f"app/lib/l10n/parts/companion_{source[:2]}.arb").read_bytes())
            values = json.loads((main / f"resources/{lang}/element/string.json").read_bytes())["string"]
            strings = {s["name"]: s["value"] for s in values}
            self.assertEqual(len(strings), len(values))
            self.assertEqual(strings["companion_widget_status_snack"], arb["companionStatusSnacking"])
            self.assertEqual(strings["companion_widget_status_play"], arb["companionStatusPlaying"])
            self.assertEqual(strings["companion_widget_status_rest"], arb["companionStatusResting"])
            self.assertEqual(strings["companion_widget_status_idle"], arb["companionStatusIdle"])
            card = json.loads((original / f"resources/{source}/element/string.json").read_bytes())["string"]
            labels = {entry["name"]: entry["value"] for entry in card}
            for field in ("name", "waiting", "asleep", "label", "description"):
                key = "companion_widget_" + field
                self.assertEqual(strings[key], labels[key])
            public = json.loads((hap.ROOT / f"app/lib/l10n/parts/state_{source[:2]}.arb").read_bytes())
            for name in ("approval", "question", "completed", "failed", "stopped"):
                original_key = "Done" if name == "completed" else name.capitalize()
                self.assertEqual(strings["chat_alert_" + name], public["stateAlertPublic" + original_key])
            live = json.loads((hap.ROOT / f"app/lib/l10n/parts/live_{source[:2]}.arb").read_bytes())
            self.assertEqual(strings["chat_progress_running"], live["livePublicRunning"])
            self.assertEqual(strings["chat_progress_waiting"], live["livePublicWaiting"])
            template = hap.HERE / f"app/entry/src/main/resources/{lang}/element/string.json"
            self.assertEqual(len(strings), len(json.loads(template.read_bytes())["string"]) + 16)

    def check_vault(self, main):
        original = hap.ROOT / "app/ohos/entry/src/main/ets/plugins"
        self.assertEqual((main / "ets/SecretVault.ets").read_bytes(), (original / "SecretVault.ets").read_bytes())
        self.assertEqual((main / "ets/WebFilePolicy.ets").read_bytes(), (original / "WebFilePolicy.ets").read_bytes())
        self.assertFalse((main / "ets/SecretsPlugin.ets").exists())
        self.assertNotIn("flutter_ohos", (main / "ets/SecretVault.ets").read_text(encoding="utf-8"))

    def check_recorder(self, main):
        original = hap.ROOT / "app/ohos/entry/src/main/ets/plugins"
        for name in ("OhosVoiceRecorder", "VoicePcm", "VoicePcmTap", "VoiceTypes", "VoiceMicLease",
                     "CallEnergyGate", "OhosCallCapture", "OhosCallRoute", "OhosSpeechCall", "OhosSpeechCallBackground"):
            self.assertEqual((main / f"ets/{name}.ets").read_bytes(), (original / f"{name}.ets").read_bytes())
        for name in ("VoicePlugin", "HmsVoiceRecognizer", "CompanionVoicePlugin"):
            self.assertFalse((main / f"ets/{name}.ets").exists())
        module = json.loads((main / "module.json5").read_bytes())["module"]
        self.assertEqual(module["abilities"][0]["backgroundModes"], ["audioPlayback", "audioRecording"])
        self.assertCountEqual(module["requestPermissions"], [
            {"name": "ohos.permission.INTERNET"},
            {"name": "ohos.permission.KEEP_BACKGROUND_RUNNING"},
            {"name": "ohos.permission.MICROPHONE", "reason": "$string:mic_reason",
             "usedScene": {"abilities": ["EntryAbility"], "when": "inuse"}},
        ])
        for lang in ("base", "zh_CN", "ru_RU", "ja_JP", "es_ES", "ko_KR"):
            resources = json.loads((main / f"resources/{lang}/element/string.json").read_bytes())
            self.assertTrue(next(s["value"] for s in resources["string"] if s["name"] == "mic_reason"))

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
            pack_ui(archive, main)
            archive.write(main / "module.json5", "module.json")
            for name in hap.LIBS:
                archive.write(project / "entry" / hap.LIBDIR / name, hap.LIBDIR / name)
        self.assertEqual(hap.verify(project), result)
        with zipfile.ZipFile(result, "a") as archive:
            archive.writestr("resources/rawfile/injected.html", b"")
        with self.assertRaisesRegex(SystemExit, "ArkWeb"):
            hap.verify(project)

    def test_hap_microphone_scope(self):
        project = hap.stage(self.out, False)
        result = project / hap.HAP
        result.parent.mkdir(parents=True)
        main = project / "entry/src/main"
        for change in ("always", "ability", "reason", "extra", "background"):
            data = json.loads((main / "module.json5").read_bytes())
            mic = next(p for p in data["module"]["requestPermissions"] if p["name"] == "ohos.permission.MICROPHONE")
            if change == "always":
                mic["usedScene"]["when"] = "always"
            elif change == "ability":
                mic["usedScene"]["abilities"].append("OtherAbility")
            elif change == "reason":
                del mic["reason"]
            elif change == "background":
                data["module"]["abilities"][0]["backgroundModes"] = ["taskKeeping"]
            else:
                data["module"]["requestPermissions"].append({"name": "ohos.permission.CAMERA"})
            with zipfile.ZipFile(result, "w") as archive:
                pack_ui(archive, main)
                archive.writestr("module.json", json.dumps(data))
                for name in hap.LIBS:
                    archive.write(project / "entry" / hap.LIBDIR / name, hap.LIBDIR / name)
            with self.assertRaisesRegex(SystemExit, "permission set|in-use|background modes"):
                hap.verify(project)

    def test_hap_requires_companion_form_and_assets(self):
        project = hap.stage(self.out, False)
        result = project / hap.HAP
        result.parent.mkdir(parents=True)
        main = project / "entry/src/main"
        for missing in (None, hap.FORM_PROFILE, *hap.WIDGET_MEDIA):
            data = json.loads((main / "module.json5").read_bytes())
            if missing is None:
                data["module"].pop("extensionAbilities")
            with zipfile.ZipFile(result, "w") as archive:
                for path in (hap.PAGE, hap.FORM_PROFILE, *hap.WIDGET_MEDIA):
                    if path != missing:
                        archive.write(main / path, path)
                archive.writestr("ets/modules.abc", b"fixture")
                archive.writestr("module.json", json.dumps(data))
                for name in hap.LIBS:
                    archive.write(project / "entry" / hap.LIBDIR / name, hap.LIBDIR / name)
            with self.assertRaisesRegex(SystemExit, "companion form"):
                hap.verify(project)

    def engine_inputs(self):
        engine = hap.engine_stage()
        native = self.out / "arm64-v8a"
        native.mkdir()
        for name in (*engine.LIBS, engine.SHARED, "libflutter.so"):
            shutil.copyfile(self.out / hap.LIBDIR / hap.LIBS[0], native / name)
        source = self.out / "dsh-runtime-rawfile.zip"
        payload = runtime_fixture(source)
        self.enterContext(mock.patch.dict(os.environ, DSH_OHOS_NATIVE_LIBS=str(native),
                                         DSH_NODE_HEADERS=str(self.out), DSH_OHOS_RUNTIME=str(source)))
        return engine, native, source, payload

    def test_engine_staging_and_isolation(self):
        engine, _, _, payload = self.engine_inputs()
        remote = hap.stage(self.out, False)
        with mock.patch.object(engine.build, "native_sdk", return_value=self.out), \
                mock.patch.object(engine.hap_audit, "load_audit", return_value=lambda *_: ([], {})), \
                mock.patch.object(engine.hap_audit, "load_contract") as contract, \
                mock.patch.object(engine.isolation, "verify") as verify:
            contract.return_value.check_files.return_value = []
            local = hap.stage(self.out, True, engine=True)
            self.check_vault(local / "entry/src/main")
            contract.return_value.check_files.assert_called_once()
            self.assertEqual([(call.args[-2].name, call.args[-1]) for call in verify.call_args_list],
                             [(engine.HOST, "ark"), *[(name, "addon") for name in engine.ADDONS]])
        self.assertNotEqual(local, remote)
        entry = local / "entry"
        main = entry / "src/main"
        self.assertEqual((main / engine.runtime.HAP_ASSET).read_bytes(), payload)
        self.assertCountEqual([file.name for file in (entry / hap.LIBDIR).iterdir()],
                              [*hap.LIBS, *engine.LIBS, engine.SHARED])
        self.assertTrue((entry / "oh_modules" / engine.HOST / "index.d.ts").is_file())
        package = json.loads((entry / "oh-package.json5").read_bytes())
        self.assertEqual(package["dependencies"][engine.HOST], "file:./src/main/cpp/types/libdsh_host")
        for src in engine.SOURCE.glob("*.ets"):
            self.assertEqual((main / "ets" / src.name).read_bytes(), src.read_bytes())
        runtime = main / "ets/runtime"
        self.assertTrue((runtime / "RuntimeController.ets").is_file())
        self.assertFalse((runtime / "RuntimePlugin.ets").exists())
        for src in runtime.glob("*.ets"):
            self.assertNotIn("@ohos/flutter_ohos", src.read_text())
        self.check_recorder(main)
        self.check_widget(main)
        self.assertFalse((remote / "entry/src/main/ets/runtime").exists())
        self.assertFalse((remote / "entry/src/main" / engine.runtime.HAP_ASSET).exists())
        self.assertIn("= null", (remote / "entry/src/main/ets/Engine.ets").read_text())
        self.assertCountEqual([file.name for file in (remote / "entry" / hap.LIBDIR).iterdir()], hap.LIBS)

    def test_engine_reject_invalid_inputs(self):
        engine, native, source, payload = self.engine_inputs()
        with mock.patch.object(engine, "check_native") as check:
            local = hap.stage(self.out, False, engine=True)
            check.side_effect = ValueError("missing host export")
            with self.assertRaisesRegex(SystemExit, "missing host export"):
                hap.stage(self.out, False, engine=True)
            check.side_effect = None
            runtime_fixture(source, corrupt=True)
            with self.assertRaisesRegex(SystemExit, "SHA256"):
                hap.stage(self.out, False, engine=True)
            with zipfile.ZipFile(source, "a") as bundle:
                bundle.writestr("../not-an-asset", b"")
            with self.assertRaisesRegex(SystemExit, "Stored"):
                hap.stage(self.out, False, engine=True)
            (native / engine.HOST).write_bytes(b"not an ELF")
            with self.assertRaisesRegex(SystemExit, "arm64"):
                hap.stage(self.out, False, engine=True)
            (native / engine.HOST).unlink()
            with self.assertRaisesRegex(SystemExit, "Missing"):
                hap.stage(self.out, False, engine=True)
            os.environ.pop("DSH_OHOS_NATIVE_LIBS")
            with self.assertRaisesRegex(SystemExit, "DSH_OHOS_NATIVE_LIBS"):
                hap.stage(self.out, False, engine=True)
        self.assertEqual((local / "entry/src/main" / engine.runtime.HAP_ASSET).read_bytes(), payload)

    def pack_engine_hap(self, project, method=zipfile.ZIP_STORED, module=None):
        asset = hap.engine_stage().runtime.HAP_ASSET
        main = project / "entry/src/main"
        result = project / hap.HAP
        result.parent.mkdir(parents=True, exist_ok=True)
        with zipfile.ZipFile(result, "w") as archive:
            pack_ui(archive, main)
            if module is None:
                archive.write(main / "module.json5", "module.json")
            else:
                archive.writestr("module.json", json.dumps({"module": module}))
            archive.write(main / asset, asset, compress_type=method)
            for file in (project / "entry" / hap.LIBDIR).iterdir():
                archive.write(file, hap.LIBDIR / file.name)
        return result

    def test_engine_hap_requires_stored_runtime(self):
        engine, _, _, _ = self.engine_inputs()
        with mock.patch.object(engine, "check_native"):
            project = hap.stage(self.out, False, engine=True)
        result = self.pack_engine_hap(project)
        self.assertEqual(hap.verify(project, engine=True), result)
        with self.assertRaisesRegex(SystemExit, "ArkWeb"):
            hap.verify(project)
        self.pack_engine_hap(project, zipfile.ZIP_DEFLATED)
        with self.assertRaisesRegex(SystemExit, "Stored"):
            hap.verify(project, engine=True)

    def test_task_keeping_is_engine_only_and_isolated(self):
        with self.assertRaisesRegex(SystemExit, "requires --engine"):
            hap.stage(self.out, True, task_keeping=True)
        with self.assertRaisesRegex(SystemExit, "requires --engine"):
            hap.verify(self.out, task_keeping=True)
        engine, _, _, _ = self.engine_inputs()
        with mock.patch.object(engine, "check_native"):
            standard = hap.stage(self.out, True, engine=True)
            local = hap.stage(self.out, True, engine=True, task_keeping=True)
        self.assertEqual(local, self.out / "engine-task-keeping-hap")
        path = Path("entry/src/main/module.json5")
        expected = json.loads((standard / path).read_bytes())["module"]
        expected["abilities"][0]["backgroundModes"].append("taskKeeping")
        expected["requestPermissions"].append({"name": "ohos.permission.KEEP_BACKGROUND_RUNNING_SYSTEM"})
        self.assertEqual(json.loads((local / path).read_bytes())["module"], expected)
        result = self.pack_engine_hap(local)
        self.assertEqual(hap.verify(local, engine=True, task_keeping=True), result)
        with self.assertRaisesRegex(SystemExit, "permission set"):
            hap.verify(local, engine=True)
        self.pack_engine_hap(standard)
        with self.assertRaisesRegex(SystemExit, "permission set"):
            hap.verify(standard, engine=True, task_keeping=True)

    def test_task_keeping_rejects_changed_permissions_and_modes(self):
        engine, _, _, _ = self.engine_inputs()
        with mock.patch.object(engine, "check_native"):
            local = hap.stage(self.out, False, engine=True, task_keeping=True)
        manifest = (local / "entry/src/main/module.json5").read_bytes()
        for change in ("missing", "missing-acl", "extra", "mode", "audio", "ability", "form"):
            with self.subTest(change=change):
                module = json.loads(manifest)["module"]
                perms = module["requestPermissions"]
                ability = module["abilities"][0]
                if change == "missing":
                    perms.remove({"name": "ohos.permission.KEEP_BACKGROUND_RUNNING"})
                elif change == "missing-acl":
                    del perms[-1]
                elif change == "extra":
                    perms.append({"name": "ohos.permission.READ_PASTEBOARD"})
                elif change == "mode":
                    del ability["backgroundModes"]
                elif change == "audio":
                    ability["backgroundModes"].remove("audioRecording")
                elif change == "ability":
                    ability["name"] = "OtherAbility"
                else:
                    module["extensionAbilities"][0]["backgroundModes"] = ["taskKeeping"]
                self.pack_engine_hap(local, module=module)
                with self.assertRaisesRegex(SystemExit, "permission set|background modes"):
                    hap.verify(local, engine=True, task_keeping=True)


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
