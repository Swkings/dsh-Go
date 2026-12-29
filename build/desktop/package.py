"""Package the Wails executable and its Node runtime after the frontend build."""

import argparse
import hashlib
import json
import os
import plistlib
import re
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

if __package__:
    from . import dmg as disk_image
else:
    import dmg as disk_image

ROOT = Path(__file__).resolve().parents[2]
OUTPUT = ROOT / "dist/wails"
CACHE = ROOT / "tooling/.node-cache"
CLI = ROOT / "bin" / ("wails3.exe" if os.name == "nt" else "wails3")
if not CLI.is_file():
    CLI = "wails3"
NODE = "v24.22.3"
# https://nodejs.org/dist/v24.22.3/SHASUMS256.txt
RUNTIMES = {
    ("linux", "amd64"): ("linux-x64.tar.xz", "4f2b175a6d53a5c617a80dba2676238a0688cef28c6da4eba35c7d844e66fcfb"),
    ("windows", "amd64"): ("win-x64.zip", "e612af99f626ab415ea225af6bce5c971feb448cb5cae250bb1c3fa50c5f7d9f"),
    ("darwin", "amd64"): ("darwin-x64.tar.gz", "977614af0504c81045e7fd85596dbca0e5f951b96681516dadafedcca8c447f7"),
    ("darwin", "arm64"): ("darwin-arm64.tar.gz", "ff6e17d4874b76d272212b908cc020d6e815fba5a6c7eaaa06add725840307fd"),
}


def product_info():
    config = (ROOT / "build/config.yml").read_text(encoding="utf-8")
    return dict(re.findall(r'^  (\w+): "([^"]+)"$', config, flags=re.M))


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as file:
        for chunk in iter(lambda: file.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def runtime_archive(target, stage):
    suffix, expected = RUNTIMES[target]
    name = f"node-{NODE}-{suffix}"
    return verified_download(name, f"https://nodejs.org/dist/{NODE}/{name}", expected, stage)


def verified_download(name, url, expected, stage):
    CACHE.mkdir(parents=True, exist_ok=True)
    archive = CACHE / name
    source = archive
    if not archive.exists():
        source = stage / archive.name
        with urllib.request.urlopen(url, timeout=90) as response:
            with source.open("wb") as out:
                shutil.copyfileobj(response, out)
    if sha256(source) != expected:
        raise SystemExit(f"Invalid SHA-256 for {archive.name}, check {CACHE}")
    if source != archive:
        source.replace(archive)
    return archive


def install_node(archive, directory, platform):
    # Match host.nodeExecutable and the Host installer's adjacent npm-cli.js lookup.
    directory.mkdir(parents=True)
    if platform == "windows":
        with zipfile.ZipFile(archive) as package:
            for name in package.namelist():
                path = name.partition("/")[2]
                if not name.endswith("/") and (path in ("LICENSE", "node.exe") or path.startswith("node_modules/npm/")):
                    dest = directory / path
                    dest.parent.mkdir(parents=True, exist_ok=True)
                    dest.write_bytes(package.read(name))
    else:
        with tarfile.open(archive) as package:
            for item in package:
                path = item.name.partition("/")[2]
                if not item.isfile() or not (path in ("LICENSE", "bin/node") or path.startswith("lib/node_modules/npm/")):
                    continue
                if platform == "linux":
                    path = path.removeprefix("bin/").removeprefix("lib/")
                dest = directory / path
                dest.parent.mkdir(parents=True, exist_ok=True)
                with package.extractfile(item) as src, dest.open("wb") as out:
                    shutil.copyfileobj(src, out)
                dest.chmod(item.mode & 0o777)
    if platform != "darwin":
        # Keep global CLI installs across app upgrades. These are Host search
        # paths. npm's user config can still override these built-in defaults.
        prefix = "${APPDATA}/npm" if platform == "windows" else "${HOME}/.local"
        (directory / "node_modules/npm/npmrc").write_text(f"prefix={prefix}\n", encoding="utf-8")
    (directory / "VERSION").write_text(NODE + "\n", encoding="utf-8")


def windows_resources(stage, arch, info):
    version = info["version"]
    metadata = {
        "fixed": {"file_version": version, "product_version": version},
        "info": {"0000": {"ProductName": info["productName"], "ProductVersion": version,
                          "CompanyName": info["companyName"], "FileDescription": info["description"],
                          "LegalCopyright": info["copyright"]}},
    }
    (stage / "info.json").write_text(json.dumps(metadata), encoding="utf-8")
    syso = stage / f"rsrc_windows_{arch}.syso"
    subprocess.run([CLI, "generate", "syso", "-arch", arch,
                    "-manifest", "app/windows/runner/runner.exe.manifest",
                    "-icon", "app/windows/runner/resources/app_icon.ico",
                    "-info", stage / "info.json", "-out", syso], check=True)
    # Go's packer reads .syso from disk, bypassing -overlay. Stage only the
    # main package and its embedded assets, so simultaneous builds stay isolated.
    source = stage / "main"
    for folder in ("frontend/dist", "app/assets/pets"):
        shutil.copytree(folder, source / folder)
    companion = Path("app/assets/companion")
    (source / companion).mkdir(parents=True)
    for file in (companion / "index.html", companion / "stage.css", *companion.glob("*.js")):
        shutil.copyfile(file, source / file)
    for icon in ("app/linux/runner/resources/app_icon.png", "app/assets/brand/menu_bar.png"):
        (source / icon).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(icon, source / icon)
    for file in ROOT.glob("*.go"):
        if not file.name.endswith("_test.go"):
            shutil.copyfile(file, source / file.name)
    syso.rename(source / syso.name)
    return "./" + source.relative_to(ROOT).as_posix()


def mac_resources(contents, info):
    plist = {
        "CFBundleName": contents.parent.stem, "CFBundleIdentifier": info["productIdentifier"],
        "CFBundleShortVersionString": info["version"], "CFBundleVersion": info["version"],
        "CFBundleExecutable": "dsh-go", "CFBundleIconFile": "app.icns", "CFBundlePackageType": "APPL",
        # The bundled Node binaries both declare macOS 13.5 in LC_BUILD_VERSION.
        "LSMinimumSystemVersion": "13.5", "NSHighResolutionCapable": True,
        "LSApplicationCategoryType": "public.app-category.developer-tools",
    }
    runner = plistlib.loads((ROOT / "app/macos/Runner/Info.plist").read_bytes())
    for key in ("NSLocalNetworkUsageDescription", "NSDesktopFolderUsageDescription",
                "NSDocumentsFolderUsageDescription", "NSDownloadsFolderUsageDescription",
                "NSAppleEventsUsageDescription", "NSCameraUsageDescription", "NSMicrophoneUsageDescription"):
        plist[key] = runner[key]
    (contents / "Info.plist").write_bytes(plistlib.dumps(plist))
    subprocess.run([CLI, "generate", "icons",
                    "-input", "app/macos/Runner/Assets.xcassets/AppIcon.appiconset/app_icon_1024.png",
                    "-windowsfilename=", "-macfilename", contents / "Resources/app.icns"], check=True)
    if sys.platform == "darwin":
        subprocess.run(["codesign", "--force", "--sign", "-", "--entitlements",
                        "tooling/desktop/macos/node.entitlements", contents / "Resources/node/bin/node"], check=True)
        subprocess.run(["codesign", "--force", "--sign", "-", contents.parent], check=True)
        subprocess.run(["codesign", "--verify", "--strict", "--deep", contents.parent], check=True)


def linux_resources(bundle, app_id):
    shutil.copyfile("app/linux/runner/resources/app_icon.png", bundle / "data/app_icon.png")
    for name in ("dsh-go.desktop", "install-linux.sh"):
        template = (ROOT / "tooling/desktop" / name).read_text(encoding="utf-8")
        template = template.replace("io.github.ccch1mneyyy.dsh_go", app_id)
        template = template.replace("dsh_go", "dsh-go").replace("data/flutter_assets/desktop/", "data/")
        (bundle / name).write_text(template, encoding="utf-8")
    (bundle / "install-linux.sh").chmod(0o755)


def windows_installer(stage, bundle, info):
    compiler = shutil.which("makensis")
    if not compiler:
        raise SystemExit("Install NSIS 3.09 or later and put makensis on PATH.")
    generated = stage / "templates"
    subprocess.run([CLI, "generate", "build-assets", "-silent", "-dir", generated, "-name", "dsh-go",
                    "-binaryname", "dsh-go", "-productname", info["productName"], "-productversion", info["version"],
                    "-productcompany", info["companyName"], "-productcopyright", info["copyright"],
                    "-productidentifier", info["productIdentifier"]], check=True)
    shutil.copyfile(generated / "windows/nsis/wails_tools.nsh", stage / "wails_tools.nsh")
    shutil.copyfile(ROOT / "app/windows/runner/resources/app_icon.ico", stage / "icon.ico")
    for script in ("windows.nsi", "windows_guard.nsh"):
        shutil.copyfile(ROOT / "build/desktop" / script, stage / script)
    # The trusted packaging tree supplies the uninstall list as well as the
    # installer payload. Reverse ordering removes children before directories.
    with (stage / "remove.nsh").open("w", encoding="utf-8-sig") as file:
        for item in sorted(bundle.rglob("*"), reverse=True):
            command = "RMDir" if item.is_dir() else "Delete"
            name = item.relative_to(bundle).as_posix().replace("/", "\\").replace("$", "$$")
            file.write(f'{command} "$INSTDIR\\{name}"\n')
    flag = "/" if os.name == "nt" else "-"
    subprocess.run([compiler, f"{flag}V2", f"{flag}INPUTCHARSET", "UTF8", f"{flag}DPAYLOAD={bundle.name}",
                    f"{flag}DUNINST_KEY_NAME={info['productIdentifier']}", "windows.nsi"], cwd=stage, check=True)
    return stage / f"{bundle.name}-setup.exe"


def finish_package(source, output):
    checksum = source.with_name(source.name + ".sha256")
    checksum.write_bytes(f"{sha256(source)}  {source.name}\n".encode("ascii"))
    artifact = source.replace(output / source.name)
    checksum.replace(output / checksum.name)
    return artifact


def package(platform, arch, installer=False, dmg=False):
    target = (platform, arch)
    if dmg and (platform != "darwin" or sys.platform != "darwin" or
                arch != subprocess.check_output(["go", "env", "GOHOSTARCH"], text=True).strip()):
        raise SystemExit("The disk image requires a native macOS build.")
    if installer and target != ("windows", "amd64"):
        raise SystemExit("The NSIS setup targets windows/amd64.")
    if target not in RUNTIMES:
        raise SystemExit(f"No pinned Node distribution for {platform}/{arch}")
    os.chdir(ROOT)
    info = product_info()
    name = f"dsh-go-{info['version']}-{platform}-{arch}"
    OUTPUT.mkdir(parents=True, exist_ok=True)
    # Keep the staged Windows main and Wails templates out of Go's wildcard package scans.
    with tempfile.TemporaryDirectory(dir=OUTPUT, prefix=".stage-") as temp:
        stage = Path(temp)
        bundle = stage / (info["productName"] + " (Wails).app" if platform == "darwin" else name)
        resources = bundle / "Contents/Resources" if platform == "darwin" else bundle
        binary = bundle / {"darwin": "Contents/MacOS/dsh-go", "windows": "dsh-go.exe", "linux": "dsh-go"}[platform]
        binary.parent.mkdir(parents=True)
        node = resources / ("node" if platform == "darwin" else "data/node")
        install_node(runtime_archive(target, stage), node, platform)
        for notice in ("LICENSE", "ASSETS.md", "THIRD_PARTY_NOTICES.md"):
            shutil.copyfile(notice, resources / notice)

        source = "."
        tags = "production"
        ldflags = "-s -w"
        cgo = platform == "linux" or (platform == "darwin" and sys.platform == "darwin")
        if platform == "windows":
            source = windows_resources(stage, arch, info)
            ldflags += " -H windowsgui"
        elif platform == "darwin" and not cgo:
            tags += ",purego"
        subprocess.run(["go", "build", "-trimpath", "-tags", tags, "-ldflags", ldflags, "-o", binary, source], check=True,
                       env=dict(os.environ, GOOS=platform, GOARCH=arch, CGO_ENABLED="1" if cgo else "0"))
        if platform == "linux":
            linux_resources(bundle, info["productIdentifier"])
        elif platform == "darwin":
            mac_resources(bundle / "Contents", info)

        fmt = "gztar" if platform == "linux" else "zip"
        archive = Path(shutil.make_archive(str(stage / name), fmt, stage, bundle.name))
        if dmg:
            image = disk_image.build(bundle, stage / f"{name}.dmg")
        print(finish_package(archive, OUTPUT))
        if dmg:
            print(finish_package(image, OUTPUT))
        if installer:
            setup = windows_installer(stage, bundle, info)
            print(finish_package(setup, OUTPUT))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("platform")
    parser.add_argument("arch")
    parser.add_argument("--installer", action="store_true")
    parser.add_argument("--dmg", action="store_true")
    args = parser.parse_args()
    if args.dmg:
        # Let the mount and staging context managers run when the build is cancelled.
        signal.signal(signal.SIGTERM, lambda number, frame: sys.exit(128 + number))
    package(**vars(args))
