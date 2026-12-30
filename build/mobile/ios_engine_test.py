"""Linux checks only. No Apple SDK, personal data or signing identity needed."""

import json
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import build
import ios_engine as engine

HERE = Path(__file__).resolve().parent


class IOSEngineTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name) / "test with spaces"
        self.root.mkdir()

    def prepare(self, folder, loader=None):
        folder.mkdir(exist_ok=True)
        (folder / ".ready").touch()
        manifest = json.loads((engine.ROOT / "runtime/ohos/package/composition.json").read_bytes())
        manifest["runtimeVersion"] = "ios-sample"
        with zipfile.ZipFile(folder / "runtime.zip", "w") as z:
            z.writestr("manifest.json", json.dumps(manifest))
            z.writestr("files/node_modules/@dsh-go/ohos-native/index.cjs",
                       loader or "flock: 'DshFlock.framework/DshFlock',\n"
                                 "'require-builtin': 'DshRequireBuiltin.framework/DshRequireBuiltin'")

    def test_refuses_absent_and_stale_inputs(self):
        directory = self.root / "Engine"
        with patch.object(engine, "ENGINE", directory):
            with self.assertRaisesRegex(SystemExit, "prepare-engine"):
                engine.require_prepared()
            self.prepare(directory, "flock: 'libdsh_flock.so'")
            with self.assertRaisesRegex(SystemExit, "Incompatible"):
                engine.require_prepared()
            self.prepare(directory)
            engine.require_prepared()
            with self.assertRaisesRegex(SystemExit, "NodeMobile"):
                engine.embed(self.root, self.root, "iphoneos")

    @unittest.skipUnless(shutil.which(str(build.CLI)), "requires Wails iOS template generator")
    def test_replay_viewer(self):
        app, info, overlay = build.ios_host(self.root)
        self.assertTrue(overlay.is_file())
        self.assertEqual(info, plistlib.loads((app / "Info.plist").read_bytes()))
        doc, = info["UTImportedTypeDeclarations"]
        self.assertEqual(doc["UTTypeTagSpecification"]["public.filename-extension"], ["dshgo"])
        self.assertEqual(doc["UTTypeTagSpecification"]["public.mime-type"], ["application/vnd.dshgo+json"])
        role, = info["CFBundleDocumentTypes"]
        self.assertEqual(role["LSItemContentTypes"], [doc["UTTypeIdentifier"]])
        self.assertEqual((role["CFBundleTypeRole"], role["LSHandlerRank"]), ("Viewer", "Alternate"))
        self.assertTrue(info["LSSupportsOpeningDocumentsInPlace"])
        for key in ("UIFileSharingEnabled", "UTExportedTypeDeclarations"):
            self.assertNotIn(key, info)
        self.assertTrue(info["NSMicrophoneUsageDescription"])
        self.assertIn("Apple", info["NSSpeechRecognitionUsageDescription"])
        self.assertEqual(info["UIBackgroundModes"].count("audio"), 1)
        registration, = info["CFBundleURLTypes"]
        self.assertEqual(registration["CFBundleURLSchemes"], [info["CFBundleIdentifier"]])
        self.assertEqual(info["DSHCompanionURL"], info["CFBundleIdentifier"] + "://open/companion")
        scene, = info["UIApplicationSceneManifest"]["UISceneConfigurations"]["UIWindowSceneSessionRoleApplication"]
        self.assertEqual(scene["UISceneDelegateClassName"], "DSHReplaySceneDelegate")
        entry = (app / "replay_main.m").read_text()
        self.assertTrue(entry.endswith((app / "main.m").read_text().replace(
            '@"WailsAppDelegate"', '@"DSHReplayAppDelegate"')))
        self.assertIn("config.delegateClass = [DSHReplaySceneDelegate class]", entry)
        self.assertIn("[super scene:scene willConnectToSession:session options:options]", entry)
        self.assertIn("openContext(scene, options.URLContexts)", entry)
        self.assertIn("openContext(scene, contexts)", entry)
        self.assertIn("if (contexts.count != 1) return", entry)
        self.assertIn("if (url.isFileURL)", entry)
        self.assertIn('url.absoluteString isEqualToString:[NSBundle.mainBundle objectForInfoDictionaryKey:@"DSHCompanionURL"]', entry)
        self.assertIn("dsh_widget_open();", entry)
        self.assertIn("dsh_chat_live_open(url.absoluteString.UTF8String);", entry)
        self.assertIn("dsh_chat_live_active();", entry)
        self.assertIn("dsh_replay_open(scene, contexts)", entry)
        self.assertIn("dsh_replay_disconnect(scene)", entry)
        self.assertIn("dsh_share_scene(YES)", entry)
        self.assertIn("dsh_share_scene(NO)", entry)
        self.assertTrue((app / "application_ios_delegate.h").is_file())

    def test_document_framework_in_both_hosts(self):
        # c-archive link flags are not carried into the final native link.
        for embedded in (False, True):
            stage = self.root / ("embedded" if embedded else "remote")
            stage.mkdir()
            (stage / "icons.plist").write_bytes(plistlib.dumps({}))
            info = {"MinimumOSVersion": "16.4", "CFBundleExecutable": "dsh-go",
                    "CFBundleIdentifier": "io.example.dsh", "CFBundleVersion": "1",
                    "CFBundleShortVersionString": "1.0"}
            build.ios_widget.install(info)
            with (patch.object(build, "BIN", self.root),
                  patch.object(build, "ios_host", return_value=(stage, info, "overlay")),
                  patch.object(shutil, "which", return_value="xcrun"),
                  patch.object(subprocess, "check_output", return_value="sdk"),
                  patch.object(build, "run") as run,
                  patch.object(engine, "require_prepared"), patch.object(engine, "embed") as embed,
                  patch.object(subprocess, "run") as link):
                build.ios(stage, "device", embedded)
            clang, audio, args = (call.args[0] for call in link.call_args_list)
            self.assertIn(engine.RUNNER / "DshAudioSafe.m", audio)
            self.assertIn(stage / "DshAudioSafe.o", args)
            self.assertIn(HERE / "iosDictation.swift", args)
            self.assertIn(("-framework", "Speech"), zip(args, args[1:]))
            self.assertIn("DSH_WAILS_SPEECH", args)
            self.assertIn(HERE / "iosSpeech.swift", args)
            self.assertIn(engine.RUNNER / "IOSCompanionVoice.swift", args)
            self.assertIn("DSH_WAILS_RECORDER", args)
            self.assertIn(HERE / "iosRecorder.h", args)
            self.assertIn(HERE / "iosRecorder.swift", args)
            self.assertIn(HERE / "iosVoiceCall.swift", args)
            self.assertIn(HERE / "iosVoiceHost.swift", args)
            self.assertIn(engine.RUNNER / "VoiceChannel.swift", args)
            self.assertIn(engine.RUNNER / "IOSAudioSessionCoordinator.swift", args)
            self.assertIn(engine.RUNNER / "PetOverlay/PetOverlayState.swift", args)
            self.assertIn(("-framework", "AVFoundation"), zip(args, args[1:]))
            self.assertIn(stage / "replay_main.m", clang)
            self.assertIn("swiftc", args)
            self.assertIn(("-framework", "QuickLook"), zip(args, args[1:]))
            self.assertIn(("-framework", "WidgetKit"), zip(args, args[1:]))
            self.assertIn(HERE / "iosWidget.swift", args)
            self.assertIn(("-framework", "UserNotifications"), zip(args, args[1:]))
            self.assertIn(HERE / "iosChatAlerts.swift", args)
            self.assertIn(HERE / "iosLive.swift", args)
            self.assertIn(HERE / "iosLiveHost.swift", args)
            self.assertIn(("-framework", "ActivityKit"), zip(args, args[1:]))
            self.assertEqual("DSH_WAILS_ENGINE" in args, embedded)
            self.assertEqual(embed.called, embedded)
            product = "dsh-go-engine" if embedded else "dsh-go"
            bundle = self.root / f"{product}-device.app"
            host = plistlib.loads((bundle / "Info.plist").read_bytes())
            self.assertTrue((bundle / "zh-Hans.lproj/ChatAlerts.strings").is_file())
            group = "group.io.example.dsh"
            self.assertEqual(host["DSHShareGroup"], group)
            self.assertTrue(host["NSSupportsLiveActivities"])
            self.assertEqual(plistlib.loads(bundle.with_suffix(".entitlements").read_bytes()),
                             {"com.apple.security.application-groups": [group]})
            self.assertTrue((bundle / "PlugIns/CompanionWidget.appex/Info.plist").is_file())
            extension = bundle / "PlugIns/Share.appex"
            props = plistlib.loads((extension / "Info.plist").read_bytes())
            self.assertNotIn("$(", str(props))
            for key in ("DSHShareGroup", "MinimumOSVersion", "CFBundleVersion", "CFBundleShortVersionString"):
                self.assertEqual(props[key], host[key])
            self.assertEqual(props["CFBundleIdentifier"], "io.example.dsh.share")
            self.assertNotIn("DSHLiveURL", props)
            config = props["NSExtension"]
            self.assertEqual(config["NSExtensionPrincipalClass"], "ShareViewController")
            self.assertEqual(config["NSExtensionPointIdentifier"], "com.apple.share-services")
            rules = config["NSExtensionAttributes"]["NSExtensionActivationRule"]
            self.assertNotIn("NSExtensionActivationSupportsMovieWithMaxCount", rules)
            self.assertEqual(rules["NSExtensionActivationSupportsFileWithMaxCount"], 9)
            for lang in ("en", "zh-Hans", "es", "ja", "ko", "ru"):
                strings = extension / (lang + ".lproj") / "Localizable.strings"
                self.assertEqual(set(plistlib.loads(strings.read_bytes())), {"share.saved", "share.failed", "share.done"})
            invocation, = (c.args for c in run.call_args_list if "DSH_WAILS_SHARE" in c.args)
            self.assertIn("-application-extension", invocation)
            self.assertIn("_NSExtensionMain", invocation)
            self.assertEqual(invocation[-1], stage / bundle.name / "PlugIns/Share.appex/Share")

    def test_share_simulator_signing(self):
        bundle = self.root / "client.app"
        info = dict(CFBundleIdentifier="io.example.client", MinimumOSVersion="16.4",
                    CFBundleVersion="23", CFBundleShortVersionString="1.2.3")
        entitlements = build.ios_share.prepare(info, self.root)
        with patch.object(build, "run") as run:
            build.ios_share.package(run, "iphonesimulator", "sdk", "triple", bundle, info, entitlements)
        self.assertEqual(run.call_args.args, ("codesign", "--force", "--sign", "-", "--entitlements",
                                              entitlements, bundle / "PlugIns/Share.appex"))

    @unittest.skipUnless(sys.platform == "linux" and shutil.which("swiftc"), "needs Linux Swift")
    def test_share_manifest(self):
        source = build.ios_share.SOURCES
        binary, manifest = self.root / "share-tests", self.root / "manifest.json"
        flags = ["-swift-version", "5", "-D", "DSH_WAILS_SHARE"]
        sources = [source / "ShareInbox.swift", HERE / "iosShare.swift"]
        subprocess.run(["swiftc", "-parse", *flags, *sources, source / "ShareViewController.swift"], check=True)
        subprocess.run(["swiftc", "-parse-as-library", *flags, *sources, HERE / "iosShareTests.swift",
                        "-o", binary], check=True)
        subprocess.run([binary, manifest], check=True)
        subprocess.run(["go", "test", "-count=1", "-run", "^TestIOSShare", "./internal/mobile"],
                       cwd=engine.ROOT, env=dict(os.environ, DSH_IOS_TEST_MANIFEST=str(manifest)), check=True)

    def test_bundle_layout(self):
        directory = self.root / "Engine"
        self.prepare(directory)
        for sdk, arch in engine.SLICES.items():
            stage = self.root / sdk
            bundle = stage / "app"
            bundle.mkdir(parents=True)
            node = directory / "NodeMobile.xcframework" / arch / "NodeMobile.framework"
            (node / "_CodeSignature").mkdir(parents=True)
            (node / "Headers").mkdir()
            (node / "NodeMobile").write_text(sdk)
            for name in engine.NATIVE:
                framework = stage / "ios-native" / (name + ".framework")
                framework.mkdir(parents=True)
                (framework / name).write_text(name)
            with patch.object(engine, "ENGINE", directory), patch.object(subprocess, "run") as run:
                engine.link(stage, stage, bundle, stage / "go.a", sdk, "sysroot", "triple", ["-framework", "UIKit"], embedded=True)
            commands = [call.args[0] for call in run.call_args_list]
            self.assertIn(stage / "replay_main.m", commands[0])
            self.assertIn("DSH_WAILS_ENGINE", commands[2])
            self.assertIn(engine.RUNNER / "EngineRuntime.swift", commands[2])
            self.assertIn(engine.RUNNER / "EngineChannel.swift", commands[2])
            self.assertIn(stage / "go.a", commands[2])
            self.assertEqual(commands[3][1:], [engine.ROOT / "tooling/ios/build-engine-native.sh", sdk, stage / "ios-native"])
            dst = bundle / "Frameworks"
            self.assertEqual({p.stem for p in dst.iterdir()}, {"NodeMobile", *engine.NATIVE})
            self.assertEqual((dst / "NodeMobile.framework/NodeMobile").read_text(), sdk)
            self.assertFalse((dst / "NodeMobile.framework/_CodeSignature").exists())
            self.assertFalse((dst / "NodeMobile.framework/Headers").exists())
            self.assertEqual((bundle / "dsh-runtime/runtime.zip").read_bytes(), (directory / "runtime.zip").read_bytes())
            signs = [cmd for cmd in commands if cmd[0] == "codesign"]
            self.assertEqual(len(signs), 4 if sdk == "iphonesimulator" else 0)
            for cmd in signs:
                self.assertEqual(cmd[2:4], ["--sign", "-"])

    @unittest.skipUnless(sys.platform == "linux" and shutil.which("swiftc"), "needs Linux Swift")
    def test_swift_adapter(self):
        channel = engine.RUNNER / "EngineChannel.swift"
        runtime = engine.RUNNER / "EngineRuntime.swift"
        swift = HERE / "iosEngine.swift"
        subprocess.run(["swiftc", "-parse", "-D", "DSH_WAILS_ENGINE", channel, runtime, swift], check=True)
        # Only system imports differ. Keep the real NativeEngine and
        # EngineLifecycle declarations so changing their ABI breaks this test.
        source = self.root / channel.name
        source.write_text(channel.read_text().replace("import Darwin", "import Glibc\nimport FoundationNetworking"))
        binary = self.root / "test"
        subprocess.run(["swiftc", "-swift-version", "5", "-parse-as-library", "-D", "DSH_WAILS_ENGINE",
                        "-module-cache-path", self.root / "modules", source, swift, HERE / "iosEngineTests.swift",
                        "-o", binary], check=True)
        subprocess.run([binary, self.root], env={"HOME": str(self.root), "PATH": os.getenv("PATH", "")},
                       cwd=self.root, timeout=15, check=True)


if __name__ == "__main__":
    unittest.main()
