"""Build the Companion WidgetKit target for the Wails iOS hosts."""

import json
import plistlib
from pathlib import Path

HERE = Path(__file__).resolve().parent
APP = HERE.parents[1] / "app"
SOURCES = APP / "ios/CompanionWidget"


def install(info):
    # Leave dshgo:// to the Flutter app when the two hosts coexist.
    scheme = info["CFBundleIdentifier"]
    info["CFBundleURLTypes"] = [dict(CFBundleTypeRole="Viewer", CFBundleURLName=scheme + ".widget",
                                    CFBundleURLSchemes=[scheme])]
    info["NSSupportsLiveActivities"] = True
    info["DSHLiveURL"] = scheme + "://open/live/"
    info["DSHCompanionURL"] = scheme + "://open/companion"


def package(run, sdk, sysroot, triple, bundle, info, entitlements):
    extension = bundle / "PlugIns/CompanionWidget.appex"
    extension.mkdir(parents=True)
    original = plistlib.loads((SOURCES / "Info.plist").read_bytes())
    values = {key: info[key] for key in (
        "MinimumOSVersion", "CFBundleShortVersionString", "CFBundleVersion", "DSHShareGroup", "DSHCompanionURL", "DSHLiveURL",
    )}
    values.update(CFBundleExecutable="CompanionWidget", CFBundleIdentifier=info["CFBundleIdentifier"] + ".widget",
                  CFBundleName="CompanionWidget", CFBundleDisplayName="DSH Go", CFBundlePackageType="XPC!",
                  CFBundleDevelopmentRegion="en", CFBundleInfoDictionaryVersion="6.0",
                  UIDeviceFamily=[1, 2], NSExtension=original["NSExtension"])
    (extension / "Info.plist").write_bytes(plistlib.dumps(values))

    for lang in ("en", "zh", "es", "ja", "ko", "ru"):
        def strings(part):
            return json.loads((APP / f"lib/l10n/parts/{part}_{lang}.arb").read_bytes())

        labels = strings("companion")
        messages = {key: labels["companion" + suffix] for key, suffix in (
            ("room", "Title"), ("visit", "EntrySubtitle"),
            ("snack", "StatusSnacking"), ("play", "StatusPlaying"),
            ("rest", "StatusResting"), ("asleep", "StatusSleeping"), ("waiting", "WidgetWaiting"),
        )}
        live, state = strings("live"), strings("state")
        messages.update({
            "live.running": live["livePublicRunning"], "live.stale": live["liveStale"],
            "live.approval": state["stateAlertPublicApproval"], "live.question": state["stateAlertPublicQuestion"],
            "live.open": strings("hive")["hiveOpenChat"],
        })
        resources = extension / (("zh-Hans" if lang == "zh" else lang) + ".lproj")
        resources.mkdir()
        (resources / "Localizable.strings").write_bytes(plistlib.dumps(messages, fmt=plistlib.FMT_BINARY))

    # The WidgetKit @main bundle provides its own entry point.
    run("xcrun", "--sdk", sdk, "swiftc", "-sdk", sysroot, "-target", triple, "-swift-version", "5",
        "-O", "-parse-as-library", "-application-extension", "-D", "DSH_WAILS_WIDGET",
        "-module-name", "DshGoWidget", "-framework", "WidgetKit", "-framework", "SwiftUI",
        "-framework", "ActivityKit", HERE / "iosLive.swift", HERE / "iosLiveWidget.swift",
        SOURCES / "CompanionWidget.swift", HERE / "iosWidget.swift", "-o", extension / "CompanionWidget")
    if sdk == "iphonesimulator":
        run("codesign", "--force", "--sign", "-", "--entitlements", entitlements, extension)
