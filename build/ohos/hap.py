"""Stage a standalone ArkWeb project or build its unsigned API 26 entry HAP."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import zipfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
OUT = ROOT / "bin/.ohos"
LIBS = ("libdsh_ark.so", "libdsh_binding.so")
TASK_PERMISSION = "ohos.permission.KEEP_BACKGROUND_RUNNING_SYSTEM"
PLUGINS = ("SecretVault", "WebFilePolicy", "OhosVoiceRecorder", "VoicePcm", "VoicePcmTap", "VoiceTypes", "VoiceMicLease",
           "CallEnergyGate", "OhosCallCapture", "OhosCallRoute", "OhosSpeechCall", "OhosSpeechCallBackground")
LIBDIR = Path("libs/arm64-v8a")
PAGE = Path("resources/rawfile/web/index.html")
HAP = Path("entry/build/default/outputs/default/entry-default-unsigned.hap")
FORM_PROFILE = Path("resources/base/profile/companion_form.json")
WIDGET_MEDIA = tuple(Path(f"resources/base/media/companion_widget_{pose}.png")
                     for pose in ("idle", "sleeping", "happy"))


def manifest():
    config = (ROOT / "build/config.yml").read_text(encoding="utf-8")
    info = dict(re.findall(r'^  (version|companyName|productIdentifier): "([^"]+)"$', config, re.M))
    pubspec = (ROOT / "app/pubspec.yaml").read_text(encoding="utf-8")
    release = re.search(r"^version: *([^+\s]+)\+(\d+)", pubspec, re.M)
    if not release or release[1] != info["version"]:
        raise SystemExit("The Wails and app versions must match")
    return {"app": {"bundleName": info["productIdentifier"], "vendor": info["companyName"],
                    "versionCode": int(release[2]), "versionName": info["version"],
                    "icon": "$media:layered_image", "label": "$string:app_name"}}


def check_page(page):
    # Refuse a regular Vite build or an altered script. The only page allowed
    # to hold the native proxy must have the CSP from the dedicated OHOS build.
    text = page.read_text(encoding="utf-8")
    scripts = re.findall(r'<script type="module">(.*?)</script>', text, re.S)
    if len(scripts) != 1:
        raise SystemExit("Expected one inline OHOS module")
    digest = base64.b64encode(hashlib.sha256(scripts[0].encode("utf-8")).digest()).decode("ascii")
    policy = ("default-src 'none'; base-uri 'none'; form-action 'none'; "
              f"script-src 'sha256-{digest}'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:")
    if f'<meta http-equiv="Content-Security-Policy" content="{policy}">' not in text.partition("<script")[0]:
        raise SystemExit("OHOS content security policy does not match the inline module")


def write_json(path, data):
    path.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")


def public_profile(project):
    # OpenHarmony uses the API number and default device type in the same
    # layout as tooling/ohos/check-arkts.sh. No Flutter embedding is required.
    profile = project / "build-profile.json5"
    data = json.loads(profile.read_bytes())
    product = data["app"]["products"][0]
    product.update(runtimeOS="OpenHarmony", compileSdkVersion=product["compatibleSdkVersion"])
    write_json(profile, data)
    target = project / "entry/build-profile.json5"
    data = json.loads(target.read_bytes())
    data["targets"][0]["runtimeOS"] = "OpenHarmony"
    write_json(target, data)
    module = project / "entry/src/main/module.json5"
    data = json.loads(module.read_bytes())
    data["module"]["deviceTypes"] = ["default", "tablet"]
    write_json(module, data)


def check_library(lib):
    if not lib.is_file():
        raise SystemExit(f"Missing native OHOS library: {lib.name}")
    with lib.open("rb") as stream:
        header = stream.read(20)
    if header[:6] != b"\x7fELF\x02\x01" or header[16:20] != b"\x03\x00\xb7\x00":
        raise SystemExit(f"Expected an arm64 shared library: {lib.name}")


def engine_stage():
    if __package__:
        from . import engine_stage as adapter
    else:
        import engine_stage as adapter
    return adapter


def stage_resources(original, main):
    sources = ("ets/formability/CompanionFormAbility.ets", "ets/widget/pages/CompanionCard.ets",
               "ets/companion/CompanionWidgetStore.ets", "ets/companion/CompanionWidgetForms.ets",
               "ets/companion/CompanionWidgetData.ets")
    for path in (*sources, FORM_PROFILE, *WIDGET_MEDIA):
        (main / path).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(original / path, main / path)

    # The original card has its own idle text. Active labels came from the
    # app's localizations, never from a remote host or caller-supplied prose.
    states = {"snack": "Snacking", "play": "Playing", "rest": "Resting", "idle": "Idle"}
    for locale in ("base", "es_ES", "ja_JP", "ko_KR", "ru_RU", "zh_CN"):
        source = "en_US" if locale == "base" else locale
        strings = json.loads((original / f"resources/{source}/element/string.json").read_bytes())
        card = {item["name"]: item["value"] for item in strings["string"]}
        lang = source[:2]
        labels = json.loads((ROOT / f"app/lib/l10n/parts/companion_{lang}.arb").read_bytes())
        target = main / f"resources/{locale}/element/string.json"
        data = json.loads(target.read_bytes())
        for key in ("label", "description", "name", "waiting", "asleep"):
            name = "companion_widget_" + key
            data["string"].append({"name": name, "value": card[name]})
        for state, suffix in states.items():
            data["string"].append({"name": "companion_widget_status_" + state,
                                   "value": labels["companionStatus" + suffix]})
        public = json.loads((ROOT / f"app/lib/l10n/parts/state_{lang}.arb").read_bytes())
        for kind in ("Approval", "Question", "Done", "Stopped", "Failed"):
            name = "completed" if kind == "Done" else kind.lower()
            data["string"].append({"name": "chat_alert_" + name, "value": public["stateAlertPublic" + kind]})
        live = json.loads((ROOT / f"app/lib/l10n/parts/live_{lang}.arb").read_bytes())
        for kind in ("Running", "Waiting"):
            data["string"].append({"name": "chat_progress_" + kind.lower(), "value": live["livePublic" + kind]})
        write_json(target, data)


def check_permissions(module, task_keeping):
    expected = ["ohos.permission.INTERNET", "ohos.permission.MICROPHONE", "ohos.permission.KEEP_BACKGROUND_RUNNING"]
    if task_keeping:
        expected.append(TASK_PERMISSION)
    permissions = module.get("requestPermissions", [])
    if sorted(permission["name"] for permission in permissions) != sorted(expected):
        raise SystemExit("Unexpected permission set in HAP")
    mic = next(p for p in permissions if p["name"] == "ohos.permission.MICROPHONE")
    if (mic.get("usedScene") != {"abilities": ["EntryAbility"], "when": "inuse"} or
            mic.get("reason") != "$string:mic_reason"):
        raise SystemExit("Expected in-use microphone permission for EntryAbility")
    abilities = module.get("abilities", [])
    modes = [(ability["name"], mode) for ability in abilities for mode in ability.get("backgroundModes", [])]
    allowed = ["audioPlayback", "audioRecording"] + (["taskKeeping"] if task_keeping else [])
    if (sorted(modes) != [("EntryAbility", mode) for mode in allowed] or
            any(ext.get("backgroundModes") for ext in module.get("extensionAbilities", []))):
        raise SystemExit("Unexpected background modes in HAP")


def stage(out, public, engine=False, task_keeping=False):
    if task_keeping and not engine:
        raise SystemExit("--task-keeping requires --engine")
    web = out / "web/index.html"
    if not web.is_file():
        raise SystemExit("Missing OHOS web/index.html. Build the OHOS frontend first.")
    check_page(web)
    for name in LIBS:
        check_library(out / LIBDIR / name)

    output = out / ("engine-hap" if engine else "hap")
    if task_keeping:
        output = out / "engine-task-keeping-hap"
    with tempfile.TemporaryDirectory(dir=out) as temp:
        project = Path(temp) / "app"
        shutil.copytree(HERE / "app", project, ignore=shutil.ignore_patterns(
            ".idea", ".hvigor", "build", "local.properties", "oh_modules", "node_modules", "libs"))
        if public:
            public_profile(project)
        entry = project / "entry"
        main = entry / "src/main"
        if task_keeping:
            # The Flutter device overlay also enables pasteboard and reminders.
            # This isolated variant only requests the local engine's task mode.
            path = main / "module.json5"
            data = json.loads(path.read_bytes())
            module = data["module"]
            ability = next(a for a in module["abilities"] if a["name"] == "EntryAbility")
            ability.setdefault("backgroundModes", []).append("taskKeeping")
            module["requestPermissions"].append({"name": TASK_PERMISSION})
            check_permissions(module, True)
            write_json(path, data)
        write_json(project / "AppScope/app.json5", manifest())
        original = ROOT / "app/ohos"
        if not public:
            # Only HarmonyOS ships Huawei Share Kit. Keep the OpenHarmony
            # dependency graph and the public receiver list free of HMS.
            shutil.copyfile(HERE / "share/ShareSource.ets", main / "ets/ShareSource.ets")
            shutil.copyfile(original / "entry/src/main/ets/plugins/HmsShareKit.ets", main / "ets/HmsShareKit.ets")
            path = main / "module.json5"
            data = json.loads(path.read_bytes())
            ability = next(a for a in data["module"]["abilities"] if a["name"] == "EntryAbility")
            ability["skills"].append({"actions": ["ohos.want.action.sendData"], "uris": [
                {"scheme": "file", "utd": "general.text", "maxFileSupported": 1}
            ]})
            write_json(path, data)
        # The vault and recorder are independent of the Flutter plugin channels.
        for name in PLUGINS:
            shutil.copyfile(original / f"entry/src/main/ets/plugins/{name}.ets", main / f"ets/{name}.ets")
        media = Path("AppScope/resources/base/media")
        (project / media).mkdir()
        for name in ("layered_image.json", "foreground.png", "background.png"):
            shutil.copyfile(original / media / name, project / media / name)
        icon = Path("resources/base/media/start_icon.png")
        (main / icon).parent.mkdir()
        shutil.copyfile(original / "entry/src/main" / icon, main / icon)
        stage_resources(original / "entry/src/main", main)
        (main / PAGE).parent.mkdir(parents=True)
        shutil.copyfile(web, main / PAGE)
        (entry / LIBDIR).mkdir(parents=True)
        # Mirror the SDK gate's oh_modules link without an online installer.
        (entry / "oh_modules").mkdir()
        (entry / "oh_modules/libdsh_ark.so").symlink_to("../src/main/cpp/types/libdsh_ark", target_is_directory=True)
        if engine:
            adapter = engine_stage()
            try:
                adapter.stage(entry, entry / LIBDIR, original / "entry/src/main", check_library)
            except adapter.INPUT_ERRORS as error:
                raise SystemExit(f"OHOS engine: {error}") from error
        for name in LIBS:
            shutil.copyfile(out / LIBDIR / name, entry / LIBDIR / name)
        if output.exists():
            output.rename(Path(temp) / "previous")
        project.rename(output)
    return output


def verify(project, engine=False, task_keeping=False):
    if task_keeping and not engine:
        raise SystemExit("--task-keeping requires --engine")
    result = project / HAP
    with zipfile.ZipFile(result) as archive:
        names = [item.filename for item in archive.infolist() if not item.is_dir()]
        raw = [path for path in names if path.startswith("resources/rawfile/")]
        expected = [PAGE.as_posix()]
        native = LIBS
        if engine:
            adapter = engine_stage()
            expected.append(adapter.runtime.HAP_ASSET)
            native += adapter.libraries(project / "entry" / LIBDIR)
        if sorted(raw) != sorted(expected) or archive.read(PAGE.as_posix()) != (project / "entry/src/main" / PAGE).read_bytes():
            raise SystemExit("Unexpected ArkWeb resources in HAP")
        libs = [path for path in names if path.startswith("libs/")]
        if sorted(libs) != sorted((LIBDIR / name).as_posix() for name in native):
            raise SystemExit("Unexpected native libraries in HAP")
        if engine:
            try:
                adapter.verify(archive, project / "entry" / LIBDIR)
            except adapter.INPUT_ERRORS as error:
                raise SystemExit(f"OHOS engine HAP: {error}") from error
        if not archive.getinfo("ets/modules.abc").file_size:
            raise SystemExit("HAP is missing ArkTS bytecode")
        module = json.loads(archive.read("module.json"))["module"]
        forms = module.get("extensionAbilities", [])
        if (len(forms) != 1 or forms[0].get("name") != "CompanionFormAbility" or forms[0].get("type") != "form"
                or not any(item.get("name") == "ohos.extension.form" and item.get("resource") == "$profile:companion_form"
                           for item in forms[0].get("metadata", []))
                or any(path.as_posix() not in names for path in (FORM_PROFILE, *WIDGET_MEDIA))):
            raise SystemExit("Missing or unexpected companion form in HAP")
        check_permissions(module, task_keeping)
    return result


def build(project, engine=False, task_keeping=False):
    tool = shutil.which("hvigorw") or shutil.which("hvigor")
    if not tool:
        raise SystemExit("Building an unsigned HAP requires the API 26 SDK and hvigorw or hvigor on PATH.")
    if not os.getenv("DEVECO_SDK_HOME") and os.getenv("OHOS_SDK") and not os.getenv("OHOS_BASE_SDK_HOME"):
        raise SystemExit("For OpenHarmony, set OHOS_BASE_SDK_HOME to the SDK root containing 26.0.0/.")
    # A standalone installation keeps hvigor and its plugin under the same
    # node_modules, outside the temporary project. DevEco resolves its own.
    for directory in Path(tool).resolve().parents:
        if directory.name == "node_modules" and (directory / "@ohos/hvigor-ohos-plugin").is_dir():
            (project / "node_modules").symlink_to(directory, target_is_directory=True)
            break
    subprocess.run([tool, "--mode", "module", "-p", "product=default", "-p", "module=entry@default",
                    "-p", "buildMode=release", "assembleHap", "--no-daemon", "--no-parallel", "--no-incremental"],
                   cwd=project, check=True)
    return verify(project, engine, task_keeping)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--build", action="store_true", help="use the installed hvigor toolchain")
    parser.add_argument("--engine", action="store_true", help="stage the local Node engine in a separate project")
    parser.add_argument("--task-keeping", action="store_true",
                        help="request local task keeping for an ACL-entitled distribution (requires --engine)")
    args = parser.parse_args()
    oh = bool(os.getenv("OHOS_BASE_SDK_HOME") or os.getenv("OHOS_SDK")) and not os.getenv("DEVECO_SDK_HOME")
    directory = stage(OUT, oh, args.engine, args.task_keeping)
    print(build(directory, args.engine, args.task_keeping) if args.build else directory)
