"""Stage the Android engine and its foreground-only native draft tools without Flutter."""

import hashlib
import json
import os
import re
import shutil
import subprocess
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MAIN = ROOT / "app/android/app/src/main"
KOTLIN = MAIN / "kotlin/io/github/ccch1mneyyy/dsh_app"
SOURCES = """
AndroidGroupNames AppAuthGuest AssetSeekableInputStream CrashClassifier DirectLaunch DnsConfigLog DshProcess
EngineUpgrade GuestSetup L2sMigration LastKnownGood LaunchDiagnostics LogRedactor ParallelXZInputStream
PhoneStorage ProfilePatchMigration ProotTempFiles RuntimeInstaller RuntimeManifest RuntimeProcessOwnership
RuntimeUpgradeCompatibility SafeMode SessionSearchGuest SpeechGuest TarExtractor TawcrootLaunch TawcrootLinks
""".split()
LIBRARIES = ("libproot.so", "libproot-loader.so", "libandroid-shmem.so", "libtalloc.so")
NOTICES = ("proot-COPYING.txt", "libandroid-shmem-copyright.txt", "libtalloc-notice.txt")

# PhoneCore shares the parser and safety model with other tools. No automation
# driver, service, shell backend, accessibility permission or Flutter plugin is staged.
PHONE_SOURCES = {
    "phone": """
        DiagnosticsTool FocusInput McpServer PhoneAndroidShell PhoneBridge PhoneCallWork PhoneContracts
        PhoneCore PhoneGuest PhoneProbeCommands PhonePrompt PhonePromptUi PhoneReplyCommit PhoneTasks PhoneTaskDriver
        PhoneToolCatalog SafetyGate SensitiveWords SerialWorker SkillReplayStep SystemApi VisualTargets
    """,
    "phone/a11y": "DispatchTargetMatch InjectionWindow NativeReadObservation ScreenFormat ScreenMask ScreenTextPrefix UiTree",
    "phone/background": "BackgroundTree",
    "phone/runtime": """
        LocalDismissCandidates NativeGoneConditions PhoneInterpreter PhonePlan PhonePlanParser
        PhonePlanResult PhoneSelector PlanInvocation RuntimeConditions RuntimeDriverWait RuntimeHost RuntimeWaiter
    """,
    "phone/shell": "ShellProtocol",
    "phone/skills": """
        PhoneSkillCatalogFrames PhoneSkillClippedSources
        PhoneSkillDrafts PhoneSkillNavigationWitness PhoneSkillOutcomes PhoneSkillPageKnowledge
        PhoneSkillPostconditions PhoneSkillReplaySelections PhoneSkillRoute PhoneSkillSelectorProjection PhoneTaskTrace
    """,
    "runtime": "PhoneSkillBundleReader",
}


def phone_sources(src):
    for folder, names in PHONE_SOURCES.items():
        for name in names.split():
            path = KOTLIN / folder / (name + ".kt")
            text = path.read_text()
            if name == "PhoneBridge":
                # On a device without abstract sockets fail closed. Never enable the TCP fallback.
                start = text.index("        if (name == null) log(")
                end = text.index("        running = true", start)
                text = text[:start] + '        check(name != null && !withTcp)\n        val port: Int? = null\n' + text[end:]
                start = text.index("    /** Adds the loopback TCP listener")
                end = text.index("    @Synchronized\n    fun stop()", start)
                text = text[:start] + '    val connected get() = catalogClients.isNotEmpty()\n\n' + text[end:]
                # Scope pending confirmations to the actual relay socket that admitted them.
                start = text.index("    private val admit:")
                end = text.index("    private val admitEnd:", start)
                text = (text[:start] + "    private val admit: (McpServer.Dispatch.Call, Any) -> PhoneCallWork,\n"
                        "    private val disconnected: (Any) -> Unit,\n" + text[end:])
                text = text.replace("admit(d) else null", "admit(d, sock) else null")
                text = text.replace("catalogClients.remove(sock)", "catalogClients.remove(sock)\n                disconnected(sock)")
            elif name == "PhoneGuest":
                # No skill catalog or legacy callers in the Wails engine.
                start = text.index("        return PATCH_YAML + (if (supported)")
                end = text.index("\n    }", start)
                text = (text[:start] + '        check(supported)\n'
                        '        return PATCH_YAML + "        dshGoPhoneCaller: true\\n" + diagnosticsPresetYaml(rootfs)' + text[end:])
            elif name == "PhoneSkillDrafts":
                # The shared Core references only the client identity. Keep skill writes out.
                text = text[:text.index("    enum class Code")] + "}\n"
                text = re.sub(r"^import io\.github\..*\n", "", text, flags=re.M)
            elif name == "InjectionWindow":
                text += "\ninternal val injectGuard = InjectionWindow(android.os.SystemClock::uptimeMillis)\n"
            elif name == "PhonePromptUi":
                # Retain the original dialog, secure window, input guard and one-shot buttons.
                # Background-display takeover has no implementation in this host.
                start = text.index("        fun outlined(")
                end = text.index("        for (choice in", start)
                text = text[:start] + text[end:]
                start = text.rindex("    /**", 0, text.index("    private fun takeOverButton("))
                end = text.index("    private fun dp(", start)
                text = text[:start] + text[end:]
                text = text.replace("import io.github.ccch1mneyyy.dsh_app.i18n.AppStrings", "")
                text = text.replace("import io.github.ccch1mneyyy.dsh_app.R", "import com.wails.app.R")
                text = text.replace("AppStrings.get(ctx, ", "ctx.getString(")
            (src / path.name).write_text(text)

    # Only the plain reason strings are needed, not the privileged transport.
    protocol = (KOTLIN / "phone/background/PrivilegedProtocol.kt").read_text()
    start = protocol.index("object Reasons {")
    end = protocol.index("\n}", start) + 2
    (src / "Reasons.kt").write_text("package io.github.ccch1mneyyy.dsh_app.phone.background\n" + protocol[start:end])


def verified_copy(source, target, metadata):
    if source.stat().st_size != metadata["bytes"]:
        raise SystemExit(f"Wrong runtime size: {source}")
    digest = hashlib.sha256()
    with source.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            digest.update(chunk)
    if digest.hexdigest() != metadata["sha256"]:
        raise SystemExit(f"Wrong runtime SHA-256: {source}")
    target.parent.mkdir(parents=True, exist_ok=True)
    # The runtime can be hundreds of MB. Stage read-only input on the same
    # volume without a second archive-sized allocation.
    try:
        os.link(source, target)
    except OSError:
        shutil.copyfile(source, target)


def runtime_assets(source, abi, base):
    bundle = base / abi
    runtime = bundle / "assets/runtime"
    manifest = runtime / "manifest.json"
    if not manifest.is_file():
        raise SystemExit(f"Missing {manifest}. Run runtime/build-runtime.sh {abi} or set RUNTIME_OUT.")
    data = json.loads(manifest.read_bytes())
    if data["abi"] != abi:
        raise SystemExit("Wrong runtime ABI")
    if data["schema"] == 2:
        layers = [data["layers"][name] for name in ("base", "engine")]
    elif data["schema"] == 1:
        layers = [dict(asset=data["rootfs"], bytes=data["rootfsBytes"], sha256=data["rootfsSha256"])]
    else:
        raise SystemExit("Unsupported runtime schema")
    for layer in layers:
        name = layer["asset"]
        if Path(name).name != name or not name.endswith((".tar.gz", ".tar.xz")):
            raise SystemExit("Invalid runtime archive name")
        verified_copy(runtime / name, source / "assets/runtime" / name, layer)
    for name in LIBRARIES:
        path = Path("jniLibs") / abi / name
        verified_copy(bundle / path, source / path, data["jniLibs"][name])
    notices = runtime / "licenses"
    for name in NOTICES:
        if not (notices / name).is_file() or (notices / name).stat().st_size == 0:
            raise SystemExit(f"Missing runtime license: {name}")
    shutil.copytree(notices, source / "assets/runtime/licenses")
    shutil.copyfile(manifest, source / "assets/runtime/manifest.json")


def check_package(apk, abi, target, readelf):
    with zipfile.ZipFile(apk) as archive:
        names = set(archive.namelist())
        # JNI uses name lookup. A successful link alone won't detect a missing
        # Java class or an export stripped from the final APK.
        classes = ["com/wails/app/DocumentExport", "com/wails/app/CompanionWidget",
                   "com/wails/app/HomeShortcutEntry", "com/wails/app/HomeShortcuts",
                   "com/wails/app/VoiceBackground", "com/wails/app/VoiceCallService", "com/wails/app/VoiceMicrophone",
                   "com/wails/app/PetOverlay", "com/wails/app/PetOverlayService", "com/wails/app/PetSprite",
                   "com/wails/app/PetAsk", "com/wails/app/PetReplyBubble", "com/wails/app/PetReplyPolicy"]
        exports = ["DocumentExport_bind", "DocumentExport_complete", "CompanionWidget_bind", "PetOverlay_bind",
                   "HomeShortcuts_bind", "PetAsk_exchange"]
        if target != "android":
            classes.extend(["com/wails/app/EngineService", "com/wails/app/RuntimeBridge",
                            "io/github/ccch1mneyyy/dsh_app/phone/ForegroundPhone"])
            exports.append("RuntimeBridge_bind")
        dex = [archive.read(name) for name in names if name.endswith(".dex")]
        for name in classes:
            if not any(f"L{name};".encode() in data for data in dex):
                raise SystemExit(f"Missing Android class: {name}")
        symbols = subprocess.check_output([readelf, "--dyn-syms", "--wide", "-"],
                                          input=archive.read(f"lib/{abi}/libwails.so"))
        functions = {row.split()[-1] for row in symbols.splitlines() if b" FUNC " in row and b" UND " not in row}
        for name in exports:
            if f"Java_com_wails_app_{name}".encode() not in functions:
                raise SystemExit(f"Missing JNI export: {name}")
        libs = {f"lib/{abi}/{name}" for name in LIBRARIES}
        if target != "engine":
            if names & libs or any(n.startswith("assets/runtime/") for n in names):
                raise SystemExit("Unexpected local engine in remote APK")
            return
        manifest = json.loads(archive.read("assets/runtime/manifest.json"))
        notices = {"assets/runtime/licenses/" + item for item in NOTICES}
        if not (notices | libs) <= names:
            raise SystemExit("The APK lacks runtime dependencies or their licenses")
        for name in LIBRARIES:
            data = archive.read(f"lib/{abi}/{name}")
            if hashlib.sha256(data).hexdigest() != manifest["jniLibs"][name]["sha256"]:
                raise SystemExit(f"Android packaging modified {name}")
        assets = [v["asset"] for v in manifest["layers"].values()] if "layers" in manifest else [manifest["rootfs"]]
        for name in assets:
            if archive.getinfo("assets/runtime/" + name).compress_type != zipfile.ZIP_STORED:
                raise SystemExit(f"Runtime archive must be seekable: {name}")


def configure(project, abi, *, check_only=False):
    source = project / "app/src/main"
    if not check_only:
        runtime_assets(source, abi, Path(os.environ.get("RUNTIME_OUT", ROOT / "runtime/out")))
    # Keep the target-28 executable rootfs exception in a separate, sideload-only app.
    gradle = project / "app/build.gradle"
    text = gradle.read_text()
    text = re.sub(r'(applicationId = "[^"]+)"', r'\1.engine"', text)
    text = text.replace("targetSdk = 36", "targetSdk = 28").replace("VERSION_11", "VERSION_17")
    text = text.replace("abiFilters 'arm64-v8a', 'x86_64'", f"abiFilters '{abi}'")
    gradle.write_text(text + """
dependencies {
    implementation 'org.tukaani:xz:1.10'
    testImplementation 'junit:junit:4.13.2'
    testImplementation 'org.json:json:20240303'
}
android {
    packaging.jniLibs {
        useLegacyPackaging = true
        keepDebugSymbols += ['**/lib*.so']
    }
    androidResources { noCompress += ['gz', 'xz', 'tar'] }
    lint { disable += 'ExpiredTargetSdkVersion' }
}
""")
    path = source / "AndroidManifest.xml"
    tree = ET.parse(path)
    root = tree.getroot()
    ns = "{http://schemas.android.com/apk/res/android}"
    # Resource XML does not expand Gradle's applicationId. The sideloaded
    # launcher must always open its own task, even if both apps are installed.
    menu = source / "res/xml/shortcuts.xml"
    actions = ET.parse(menu)
    for intent in actions.findall("shortcut/intent"):
        intent.set(ns + "targetPackage", intent.get(ns + "targetPackage") + ".engine")
    actions.write(menu, encoding="utf-8", xml_declaration=True)
    ET.SubElement(root.find("application"), "service", {
        ns + "name": "com.wails.app.EngineService", ns + "exported": "false",
    })
    tree.write(path, encoding="utf-8", xml_declaration=True)
    strings = source / "res/values/strings.xml"
    labels = ET.parse(strings)
    labels.find("string[@name='app_name']").text += " · 本机"
    labels.write(strings, encoding="utf-8", xml_declaration=True)

    src = source / "kotlin"
    src.mkdir(exist_ok=True)
    for file in [KOTLIN / "runtime" / (name + ".kt") for name in SOURCES] + [
        KOTLIN / "phone/Json.kt", KOTLIN / "files/GuestFiles.kt",
    ]:
        text = file.read_text()
        if file.name == "RuntimeInstaller.kt":
            # The Flutter locale store isn't part of this app. Use system resources.
            text = text.replace("import io.github.ccch1mneyyy.dsh_app.i18n.AppStrings", "")
            text = text.replace("import io.github.ccch1mneyyy.dsh_app.R", "import com.wails.app.R")
            text = text.replace("AppStrings.get(context, ", "context.getString(")
        (src / file.name).write_text(text)
    phone_sources(src)
    for lang in ("values", "values-zh", "values-ja", "values-ko", "values-es", "values-ru"):
        strings = ET.parse(MAIN / f"res/{lang}/i18n_strings.xml")
        resources = ET.Element("resources")
        for name in ("service_package_checksum_failed", "service_storage_insufficient",
                     "overlay_handoff_secret", "overlay_handoff_system", "overlay_handoff_deny_list"):
            resources.append(strings.find(f"string[@name='{name}']"))
        folder = source / "res" / lang
        folder.mkdir(exist_ok=True)
        shutil.copyfile(MAIN / f"res/{lang}/phone_prompt_strings.xml", folder / "phone_prompt_strings.xml")
        strings = ET.parse(MAIN / f"res/{lang}/phone_visual_permission_strings.xml")
        resources.append(strings.find("string[@name='phone_prompt_allow_visual']"))
        shutil.copyfile(Path(__file__).parent / "res" / lang / "foreground.xml", folder / "foreground.xml")
        ET.ElementTree(resources).write(folder / "engine.xml", encoding="utf-8")
    for file in Path(__file__).parent.glob("*.kt"):
        shutil.copyfile(file, src / file.name)
    if check_only:
        tests = source.parent / "test/kotlin"
        tests.mkdir(parents=True, exist_ok=True)
        originals = MAIN.parent / "test" / KOTLIN.relative_to(MAIN) / "runtime"
        for name in ("RuntimeManifest", "RuntimeProcessOwnership", "DirectLaunch", "ProotTempFiles",
                     "EngineUpgrade", "RuntimeInstallerRecovery", "TarExtractor", "GuestDns"):
            original = originals / f"{name}Test.kt"
            shutil.copyfile(original, tests / original.name)
        for name in ("PhonePrompt", "PhoneCorePromptOwner", "SafetyGate", "SafetyGateActionLabels",
                     "SafetyGateImageSources", "SafetyGateOnce", "SafetyGateSearchSubmit", "SafetyGateEnglish",
                     "SafetyGateTimeout", "PhoneTasksFinish", "PhoneTasksIdle", "PhoneTasksInterrupted", "PhoneTasksPause"):
            original = originals.parent / "phone" / f"{name}Test.kt"
            shutil.copyfile(original, tests / original.name)
        shutil.copyfile(originals.parent / "phone/TestSystemLaunch.kt", tests / "TestSystemLaunch.kt")
        for file in (Path(__file__).parent / "test").glob("*.kt"):
            shutil.copyfile(file, tests / file.name)
    activity = source / "java/com/wails/app/MainActivity.java"
    activity.write_text(activity.read_text().replace("bridge.initialize();",
        "RuntimeBridge.bindApplication(getApplicationContext());\n"
        "        PetAsk.setInjectionGuard(() -> "
        "io.github.ccch1mneyyy.dsh_app.phone.a11y.InjectionWindowKt.getInjectGuard().active());\n"
        "        bridge.initialize();"))
