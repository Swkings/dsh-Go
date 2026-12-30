"""Build the optional NodeMobile payload for a Wails iOS app."""

import json
from pathlib import Path
import shutil
import subprocess
import zipfile

ROOT = Path(__file__).resolve().parents[2]
ENGINE = ROOT / "app/ios/Engine"
RUNNER = ROOT / "app/ios/Runner"
SLICES = {"iphoneos": "ios-arm64", "iphonesimulator": "ios-arm64-simulator"}
NATIVE = ("DshNodeHost", "DshFlock", "DshRequireBuiltin")


def require_prepared():
    """The same pinned, iOS-specialized inputs as the Flutter host, without building a guest."""
    if not (ENGINE / ".ready").is_file():
        raise SystemExit("Missing iOS runtime. Run tooling/ios/prepare-engine.sh first.")
    pins = json.loads((ROOT / "runtime/ohos/package/composition.json").read_bytes())
    try:
        with zipfile.ZipFile(ENGINE / "runtime.zip") as archive:
            manifest = json.loads(archive.read("manifest.json"))
            if (manifest["schema"] != 1 or not manifest["runtimeVersion"].startswith("ios-") or
                    any(manifest[k] != pins[k] for k in ("nodeVersion", "dshVersion"))):
                raise ValueError("stale composition")
            loader = "files/node_modules/@dsh-go/ohos-native/index.cjs"
            text = archive.read(loader).decode("utf-8")
            mappings = ("flock: 'DshFlock.framework/DshFlock'", "'require-builtin': 'DshRequireBuiltin.framework/DshRequireBuiltin'")
            if (archive.namelist().count(loader) != 1 or any(text.count(v) != 1 for v in mappings)
                    or "libdsh_flock.so" in text or "libdsh_require_builtin.so" in text):
                raise ValueError("incompatible native loader")
    except (OSError, ValueError, KeyError, TypeError, AttributeError, zipfile.BadZipFile) as exc:
        raise SystemExit("Incompatible iOS runtime. Rerun tooling/ios/prepare-engine.sh.") from exc


def embed(stage, bundle, sdk):
    node = ENGINE / "NodeMobile.xcframework" / SLICES[sdk] / "NodeMobile.framework"
    if not (node / "NodeMobile").is_file():
        raise SystemExit(f"Missing NodeMobile framework for {sdk}. Rerun tooling/ios/prepare-engine.sh.")
    # The Wails host exposes no iSH, phone or browser controllers. Build only
    # the native engine and the two addons its specialized loader can resolve.
    built = stage / "ios-native"
    subprocess.run(["/bin/bash", ROOT / "tooling/ios/build-engine-native.sh", sdk, built], check=True)
    destination = bundle / "Frameworks"
    destination.mkdir()
    for framework in [node, *(built / f"{name}.framework" for name in NATIVE)]:
        target = destination / framework.name
        shutil.copytree(framework, target, ignore=shutil.ignore_patterns("Headers", "Modules", "_CodeSignature"))
        if sdk == "iphonesimulator":
            subprocess.run(["codesign", "--force", "--sign", "-", target], check=True)
    runtime = bundle / "dsh-runtime"
    runtime.mkdir()
    shutil.copyfile(ENGINE / "runtime.zip", runtime / "runtime.zip")


def link(source, stage, bundle, archive, sdk, sysroot, triple, libs, *, embedded):
    xcrun = ["xcrun", "--sdk", sdk]
    main = stage / "main.o"
    subprocess.run([*xcrun, "clang", "-isysroot", sysroot, "-target", triple, "-c", source / "replay_main.m",
                    "-o", main], check=True)
    audio = stage / "DshAudioSafe.o"
    subprocess.run([*xcrun, "clang", "-isysroot", sysroot, "-target", triple, "-fobjc-arc", "-c",
                    RUNNER / "DshAudioSafe.m", "-o", audio], check=True)
    # Both hosts use WidgetCenter and native voice capture. The Objective-C entry point starts Go,
    # and only the embedded host needs NodeMobile and its native libraries.
    swift = ["-sdk", sysroot, "-target", triple, "-module-name", "DshGoEngine" if embedded else "DshGo"]
    if embedded:
        swift += ["-D", "DSH_WAILS_ENGINE", RUNNER / "EngineRuntime.swift", RUNNER / "EngineChannel.swift",
                  ROOT / "build/mobile/iosEngine.swift", "-Xlinker", "-rpath", "-Xlinker", "@executable_path/Frameworks",
                  "-lcompression"]
    subprocess.run([*xcrun, "swiftc", "-swift-version", "5", "-parse-as-library", "-O", *swift,
                    "-D", "DSH_WAILS_RECORDER", "-import-objc-header", ROOT / "build/mobile/iosRecorder.h",
                    RUNNER / "PetOverlay/PetOverlayState.swift", RUNNER / "IOSAudioSessionCoordinator.swift",
                    RUNNER / "VoiceChannel.swift", ROOT / "build/mobile/iosRecorder.swift", audio,
                    ROOT / "build/mobile/iosVoiceCall.swift", ROOT / "build/mobile/iosVoiceHost.swift",
                    ROOT / "build/mobile/iosDictation.swift", "-framework", "Speech",
                    "-D", "DSH_WAILS_SPEECH", RUNNER / "IOSCompanionVoice.swift", ROOT / "build/mobile/iosSpeech.swift",
                    ROOT / "build/mobile/iosLive.swift", ROOT / "build/mobile/iosLiveHost.swift", "-framework", "ActivityKit",
                    ROOT / "build/mobile/iosChatAlerts.swift", ROOT / "build/mobile/iosWidget.swift",
                    main, "-Xlinker", "-force_load", "-Xlinker", archive,
                    *libs, "-framework", "WidgetKit", "-lresolv", "-o", bundle / "dsh-go"], check=True)
    if embedded:
        embed(stage, bundle, sdk)
