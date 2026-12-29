"""Attach the local replay viewer to both temporary Wails iOS hosts."""

from pathlib import Path
import plistlib
import shutil
import subprocess

HERE = Path(__file__).resolve().parent


def install(root, app, info):
    # The original app owns this type. Register only as another viewer,
    # without claiming its URL schemes or exposing this app's Documents.
    original = plistlib.loads((root / "app/ios/Runner/Info.plist").read_bytes())
    doc, = [item for item in original["UTExportedTypeDeclarations"]
            if item["UTTypeTagSpecification"].get("public.filename-extension") == ["dshgo"]]
    info.update(UTImportedTypeDeclarations=[doc], LSSupportsOpeningDocumentsInPlace=True,
                CFBundleDocumentTypes=[dict(CFBundleTypeName=doc["UTTypeDescription"],
                                            CFBundleTypeRole="Viewer", LSHandlerRank="Alternate",
                                            LSItemContentTypes=[doc["UTTypeIdentifier"]])])

    # Wails also sets the class in configurationForConnectingSceneSession.
    # Keep its launch sequence and dispatch to subclasses without swizzling
    # or trying to overlay Objective-C sources in the Go module cache.
    scene, = info["UIApplicationSceneManifest"]["UISceneConfigurations"]["UIWindowSceneSessionRoleApplication"]
    main = (app / "main.m").read_text()
    entry = 'UIApplicationMain(argc, argv, nil, @"WailsAppDelegate")'
    if scene["UISceneDelegateClassName"] != "WailsSceneDelegate" or main.count(entry) != 1:
        raise SystemExit("Wails iOS launch changed. Review replay document routing.")
    scene["UISceneDelegateClassName"] = "DSHReplaySceneDelegate"
    module = subprocess.check_output(["go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}",
                                      "github.com/wailsapp/wails/v3"], cwd=root, text=True).strip()
    shutil.copyfile(Path(module) / "pkg/application/application_ios_delegate.h", app / "application_ios_delegate.h")
    main = main.replace(entry, entry.replace("WailsAppDelegate", "DSHReplayAppDelegate"))
    (app / "replay_main.m").write_text((HERE / "iosReplay.m").read_text() + "\n" + main)
