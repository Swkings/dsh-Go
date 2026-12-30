"""Build mobile Wails clients without modifying the original Flutter hosts."""

import argparse
import json
import os
import platform
import plistlib
import re
import shutil
import subprocess
import tempfile
import xml.etree.ElementTree as ET
from pathlib import Path

import camera
import chat_alerts
import engine
import ios_chat_alerts
import ios_dictation
import ios_replay
import ios_share
import ios_shortcuts
import ios_widget
import pet
import voice
import widget
import replay
import shortcuts

ROOT = Path(__file__).resolve().parents[2]
BIN = ROOT / "bin"
CONFIG = ROOT / "build/config.yml"
CLI = BIN / "wails3" if (BIN / "wails3").exists() else "wails3"
ICON = ROOT / "app/ios/Runner/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png"
GO = ["go", "build", "-buildvcs=false", "-trimpath"]


def run(*args, **kwargs):
    subprocess.run(args, check=True, cwd=ROOT, **kwargs)


def overlay(stage, os_name):
    path = stage / "overlay.json"
    run(CLI, os_name, "overlay:gen", "-out", path, "-config", CONFIG)
    shim = f"main_{os_name}.gen.go"
    target = json.loads(path.read_text())["Replace"][str(ROOT / shim)]
    if not Path(target).is_file():
        raise SystemExit(f"Missing {shim}")
    return path


def picker_lifecycle(source, text):
    # The WebView and Go requests belong to this Activity. If Android replaces
    # it while the picker is open, the new Activity cannot consume the result.
    destroy = "protected void onDestroy() {"
    guards = ("if (webViewFileChooserCallback == null) {", "if (callbackID == -1) {")
    if any(text.count(anchor) != 1 for anchor in (*guards, destroy)):
        raise SystemExit("Wails picker lifecycle changed. Review Activity recreation.")
    for guard in guards:
        text = text.replace(guard, guard + """
                if (resultCode == RESULT_OK) {
                    android.widget.Toast.makeText(this, R.string.picker_reselect,
                            android.widget.Toast.LENGTH_LONG).show();
                }""")
    for lang in ("en", "zh", "es", "ja", "ko", "ru"):
        messages = ROOT / f"app/lib/l10n/parts/phone_skill_{lang}.arb"
        folder = source / "res" / ("values" if lang == "en" else f"values-{lang}")
        folder.mkdir(exist_ok=True)
        values = ET.Element("resources")
        label = ET.SubElement(values, "string", name="picker_reselect")
        label.text = json.loads(messages.read_text())["phoneSkillImportReadFailed"]
        ET.ElementTree(values).write(folder / "picker.xml", encoding="utf-8")
    return text.replace(destroy, destroy + """
        if (webViewFileChooserCallback != null) {
            webViewFileChooserCallback.onReceiveValue(null);
            webViewFileChooserCallback = null;
        }
        if (pendingFilePickerCallbackID != -1) {
            bridge.filePickerDone(pendingFilePickerCallbackID);
            pendingFilePickerCallbackID = -1;
        }""")


def android_host(stage):
    info = dict(re.findall(r'^  (\w+): "([^"]+)"$', CONFIG.read_text(), re.M))
    run(CLI, "generate", "build-assets", "-silent", "-dir", stage, "-name", "dsh-go",
        "-binaryname", "dsh-go", "-productname", info["productName"],
        "-productversion", info["version"], "-productidentifier", info["productIdentifier"])
    project = stage / "android"
    gradle = project / "app/build.gradle"
    # Wails JNI names depend on the original Java namespace. Only change the
    # install identity, not the classes or the com.wails.app namespace.
    text = gradle.read_text().replace('applicationId = "com.wails.app"',
                                      f'applicationId = "{info["productIdentifier"]}"')
    # BuildConfig.DEBUG makes the generated Java bridge log RPC payloads,
    # including launch URLs. Keep debug signing without enabling those logs.
    gradle.write_text(text.replace('versionName = "1.0"', f'versionName = "{info["version"]}"')
                      .replace("minSdk = 21", "minSdk = 26")
                      .replace("debuggable = true", "debuggable = false"))

    source = project / "app/src/main"
    # Wails 3.2.0 checks data/ClipData, then re-parses rejected results without
    # checking the URI scheme. Keep the same content-only rule on that path.
    activity = source / "java/com/wails/app/MainActivity.java"
    parse = "results = FileChooserParams.parseResult(resultCode, data);"
    chrome = "webView.setWebChromeClient(new WebChromeClient() {"
    started = "super.onPageStarted(view, url, favicon);"
    text = replay.wire_activity(widget.wire_activity(picker_lifecycle(source, activity.read_text())))
    text = camera.wire_activity(text)
    init = "bridge.initialize();"
    copy = "String path = copyUriToCache(uri);"
    if any(text.count(anchor) != 1 for anchor in (chrome, started, parse, init, copy)):
        raise SystemExit("Wails WebView template changed. Review microphone and document callbacks.")
    shutil.copyfile(ROOT / "build/mobile/VoiceChromeClient.java", activity.with_name("VoiceChromeClient.java"))
    shutil.copyfile(ROOT / "build/mobile/VoiceScreenPolicy.java", activity.with_name("VoiceScreenPolicy.java"))
    shutil.copyfile(ROOT / "build/mobile/DocumentExport.java", activity.with_name("DocumentExport.java"))
    text = text.replace(init, "PetOverlay.attach(this);\n        DocumentExport.attach(this);\n        " + init)
    text = text.replace(copy, "if (!isFileChooserUriSafe(uri)) continue;\n                " + copy)
    text = text.replace(chrome, "webView.setWebChromeClient(new VoiceChromeClient(this, webView) {")
    text = text.replace(started, started + "\n                VoiceChromeClient.newDocument(view);")
    activity.write_text(text.replace(parse, parse + """
                if (results != null) {
                    results = java.util.Arrays.stream(results)
                        .filter(this::isFileChooserUriSafe).toArray(Uri[]::new);
                }"""))
    manifest = source / "AndroidManifest.xml"
    android = "{http://schemas.android.com/apk/res/android}"
    ET.register_namespace("android", android[1:-1])
    ET.register_namespace("tools", "http://schemas.android.com/tools")
    tree = ET.parse(manifest)
    root = tree.getroot()
    app = root.find("application")
    app.set(android + "allowBackup", "false")
    for node in root.findall("uses-permission"):
        if node.get(android + "name") not in ("android.permission.INTERNET", "android.permission.ACCESS_NETWORK_STATE"):
            root.remove(node)
    ET.SubElement(root, "uses-permission", {android + "name": "android.permission.RECORD_AUDIO"})
    ET.SubElement(root, "uses-feature", {android + "name": "android.hardware.microphone", android + "required": "false"})
    # Wails links AndroidX Biometric for its native API. This client doesn't use it.
    for name in ("USE_BIOMETRIC", "USE_FINGERPRINT"):
        ET.SubElement(root, "uses-permission", {
            android + "name": "android.permission." + name, "{http://schemas.android.com/tools}node": "remove",
        })
    root.remove(root.find("queries"))
    app.remove(app.find("service"))
    app.remove(app.find("provider"))  # Wails camera captures
    shortcuts.install(source, app, android, info["productIdentifier"])
    widget.install(source, app, android)
    replay.install(source, app, android)
    pet.install(source, root, app, android)
    voice.install(source, root, app, android)
    camera.install(source, app, android)
    chat_alerts.install(source, root, android)
    ET.indent(tree)
    tree.write(manifest, encoding="utf-8", xml_declaration=True)

    strings = source / "res/values/strings.xml"
    labels = ET.parse(strings)
    labels.find("string[@name='app_name']").text = info["productName"]
    labels.write(strings, encoding="utf-8", xml_declaration=True)
    for icon in (source / "res").glob("mipmap-*/ic_launcher*.png"):
        shutil.copyfile(ROOT / "app/android/app/src/main/res" / icon.parent.name / icon.name, icon)
    return project, overlay(project, "android")


def android(stage, arch, target):
    project, shim = android_host(stage)
    default = "Library/Android/sdk" if platform.system() == "Darwin" else "Android/Sdk"
    sdk = Path(os.getenv("ANDROID_HOME") or os.getenv("ANDROID_SDK_ROOT") or Path.home() / default)
    ndk = os.getenv("ANDROID_NDK_HOME") or os.getenv("ANDROID_NDK_ROOT")
    if not ndk:
        ndk = max((p.parent for p in (sdk / "ndk").glob("*/source.properties")), default=None,
                  key=lambda p: tuple(map(int, re.findall(r"\d+", p.name))))
    if not ndk:
        raise SystemExit("Android NDK missing. Set ANDROID_NDK_HOME or install an NDK under the Android SDK.")
    host = "darwin-x86_64" if platform.system() == "Darwin" else "linux-x86_64"
    prefix, abi = ("aarch64", "arm64-v8a") if arch == "arm64" else ("x86_64", "x86_64")
    if target != "android":
        engine.configure(project, abi, check_only=target == "engine-check")
    cc = Path(ndk) / f"toolchains/llvm/prebuilt/{host}/bin/{prefix}-linux-android26-clang"
    lib = project / "app/src/main/jniLibs" / abi / "libwails.so"
    lib.parent.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ, GOOS="android", GOARCH=arch, CGO_ENABLED="1", CC=str(cc), CXX=str(cc) + "++",
               CGO_LDFLAGS="-Wl,-z,max-page-size=16384")
    # Pion uses anet on Android. Its interface enumeration updates net.zoneCache
    # via go:linkname, which requires this linker option on Go 1.23+.
    run(*GO, "-tags=production", "-ldflags=-s -w -checklinkname=0", "-buildmode=c-shared",
        "-overlay", shim, "-o", lib, ".", env=env)
    gradle = [os.environ["GRADLE"]] if os.getenv("GRADLE") else ["sh", "gradlew"]
    tasks = ["testDebugUnitTest", "assembleDebug"] if target == "engine-check" else ["assembleDebug"]
    subprocess.run([*gradle, "--no-daemon", *tasks], cwd=project, check=True,
                   env=dict(os.environ, ANDROID_HOME=str(sdk)))
    apk = project / "app/build/outputs/apk/debug/app-debug.apk"
    engine.check_package(apk, abi, target, cc.parent / "llvm-readelf")
    if target == "engine-check":
        tests = (project / "app/build/test-results/testDebugUnitTest").glob("TEST-*.xml")
        print("Android engine JVM tests:", sum(int(ET.parse(path).getroot().get("tests")) for path in tests))
    else:
        name = "dsh-go-engine" if target == "engine" else "dsh-go"
        apk.replace(BIN / f"{name}-{arch}.apk")


def ios_host(stage):
    source = stage / "ios"
    run(CLI, "ios", "xcode:gen", "-outdir", source, "-config", CONFIG, "-icon", ICON)
    app = source / "main"
    info = plistlib.loads((app / "Info.plist").read_bytes())
    # Vite's default production WebKit target is Safari 16.4.
    info.update(CFBundleExecutable="dsh-go", MinimumOSVersion="16.4",
                NSLocalNetworkUsageDescription="连接你选择的局域网 DSH 主机。",
                NSPhotoLibraryUsageDescription="将你选中的图片发送给 DSH。")
    ios_replay.install(ROOT, app, info)
    ios_widget.install(info)
    ios_shortcuts.install(info)
    ios_dictation.install(info)
    (app / "Info.plist").write_bytes(plistlib.dumps(info))
    return app, info, overlay(source, "ios")


def ios(stage, target, embedded):
    import ios_engine
    if embedded:
        ios_engine.require_prepared()
    if not shutil.which("xcrun"):
        raise SystemExit("The iOS build requires macOS and Xcode.")
    source, info, shim = ios_host(stage)
    simulator = target == "simulator"
    sdk = "iphonesimulator" if simulator else "iphoneos"
    xcrun = ["xcrun", "--sdk", sdk]
    sysroot = subprocess.check_output([*xcrun, "--show-sdk-path"], text=True).strip()
    version = info["MinimumOSVersion"]
    triple = f"arm64-apple-ios{version}" + ("-simulator" if simulator else "")
    flags = ["-isysroot", sysroot, "-target", triple]
    env = dict(os.environ, GOOS="ios", GOARCH="arm64", CGO_ENABLED="1", CC="clang",
               CGO_CFLAGS=" ".join(flags), CGO_LDFLAGS=" ".join(flags))
    archive = stage / "dsh-go.a"
    tags = "production,mobile_engine" if embedded else "production"
    run(*GO, "-tags", tags, "-ldflags=-s -w", "-buildmode=c-archive",
        "-overlay", shim, "-o", archive, ".", env=env)
    product = "dsh-go-engine" if embedded else "dsh-go"
    bundle = stage / f"{product}-{target}.app"
    bundle.mkdir()
    frameworks = ("Foundation UIKit QuickLook WebKit Security CoreFoundation UniformTypeIdentifiers Network "
                  "LocalAuthentication UserNotifications AVFoundation CoreLocation CoreMotion SystemConfiguration")
    libs = [arg for framework in frameworks.split() for arg in ("-framework", framework)]
    ios_engine.link(source, stage, bundle, archive, sdk, sysroot, triple, libs, embedded=embedded)
    icons = stage / "icons.plist"
    run(*xcrun, "actool", "--compile", bundle, "--app-icon", "AppIcon", "--platform", sdk,
        "--minimum-deployment-target", version, "--product-type", "com.apple.product-type.application",
        "--target-device", "iphone", "--target-device", "ipad",
        "--output-partial-info-plist", icons, source / "Assets.xcassets")
    info.update(plistlib.loads(icons.read_bytes()))
    entitlements = ios_share.prepare(info, stage)
    ios_share.package(run, sdk, sysroot, triple, bundle, info, entitlements)
    ios_widget.package(run, sdk, sysroot, triple, bundle, info, entitlements)
    ios_dictation.package(bundle, ios_shortcuts.TITLES)
    ios_chat_alerts.package(bundle)
    (bundle / "Info.plist").write_bytes(plistlib.dumps(info))
    run(*xcrun, "ibtool", "--minimum-deployment-target", version, "--target-device", "iphone",
        "--target-device", "ipad", "--compile", bundle / "LaunchScreen.storyboardc", source / "LaunchScreen.storyboard")
    if simulator:
        run("codesign", "--force", "--sign", "-", "--entitlements", entitlements, bundle)
    output = BIN / bundle.name
    if output.exists():
        shutil.rmtree(output)
    bundle.rename(output)
    if not simulator:
        shutil.copyfile(entitlements, output.with_suffix(".entitlements"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="target", required=True)
    commands.add_parser("prepare")
    for target in ("android", "engine", "engine-check"):
        commands.add_parser(target).add_argument("arch", choices=["arm64", "amd64"])
    for target in ("ios", "ios-engine"):
        commands.add_parser(target).add_argument("platform", choices=["simulator", "device"])
    args = parser.parse_args()
    BIN.mkdir(exist_ok=True)
    if args.target == "prepare":
        directory = BIN / ".mobile"
        android_host(directory)
        ios_host(directory)
        print(f"Generated Wails mobile hosts and overlays at {directory}")
    else:
        # Never mix stale JNI libraries or a previous device signature into a new build.
        with tempfile.TemporaryDirectory(dir=BIN, prefix=".mobile-") as tmp:
            if args.target in ("ios", "ios-engine"):
                ios(Path(tmp), args.platform, args.target == "ios-engine")
            else:
                android(Path(tmp), args.arch, args.target)
