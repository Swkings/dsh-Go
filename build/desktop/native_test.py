"""Check a trusted desktop ZIP. Native runs must open the packaged window."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import struct
import subprocess
import tempfile
import zipfile

if __package__:
    from .package import NODE, OUTPUT, ROOT, product_info
else:
    from package import NODE, OUTPUT, ROOT, product_info


def check(ok, message):
    if not ok:
        raise SystemExit(message)


def inspect_executable(path, platform, arch, node=False):
    with path.open("rb") as file:
        if platform == "windows":
            check(file.read(2) == b"MZ", f"Missing DOS header in {path}")
            file.seek(60)
            file.seek(struct.unpack("<I", file.read(4))[0])
            header = file.read(94)
            check(header[:6] == b"PE\0\0\x64\x86" and header[24:26] == b"\x0b\x02",
                  f"Expected x64 PE32+ in {path}")
            check(struct.unpack_from("<H", header, 92)[0] == (3 if node else 2), f"Wrong PE subsystem in {path}")
        else:
            magic, cpu, _, kind = struct.unpack("<IIII", file.read(16))
            expected = {"amd64": 0x01000007, "arm64": 0x0100000C}[arch]
            check((magic, cpu, kind) == (0xFEEDFACF, expected, 2), f"Expected {arch} Mach-O executable in {path}")


def launch(binary, node, npm, work, platform):
    home = work / "profile"
    home.mkdir()
    keep = {"PATH", "SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "COMSPEC", "PATHEXT", "PROGRAMFILES",
            "PROGRAMFILES(X86)", "PROGRAMW6432", "PROGRAMDATA", "LANG"}
    env = {k: v for k, v in os.environ.items() if k.upper() in keep}
    env.update(HOME=str(home), USERPROFILE=str(home), CFFIXED_USER_HOME=str(home), TMPDIR=str(work),
               TEMP=str(work), TMP=str(work), APPDATA=str(home / "Roaming"), LOCALAPPDATA=str(home / "Local"),
               WEBVIEW2_USER_DATA_FOLDER=str(home / "WebView2"), npm_config_offline="true",
               npm_config_update_notifier="false", npm_config_globalconfig=str(home / "npmrc"))
    if platform == "windows":
        (home / "Roaming").mkdir()
        (home / "Local").mkdir()
    actual = subprocess.check_output([node, "--version"], cwd=work, env=env, text=True, timeout=20)
    check(actual.strip() == NODE, "Bundled Node version mismatch")
    actual = subprocess.check_output([node, npm / "bin/npm-cli.js", "--version"],
                                     cwd=work, env=env, text=True, timeout=20)
    expected = json.loads((npm / "package.json").read_text(encoding="utf-8"))["version"]
    check(actual.strip() == expected, "Bundled npm version mismatch")
    process = subprocess.Popen([binary], cwd=work, env=env)
    try:
        if platform == "windows":
            probe = f"""
                $app = Get-Process -Id {process.pid} -ErrorAction Stop
                for ($i = 0; $i -lt 160 -and !$app.HasExited; $i++) {{
                    $app.Refresh()
                    if ($app.MainWindowTitle -eq 'DSH Go' -and $app.Responding -and
                        (Test-Path -LiteralPath 'WebView2' -PathType Container)) {{ exit 0 }}
                    Start-Sleep -Milliseconds 250
                }}
                throw 'The DSH Go main window or its isolated WebView2 profile did not start'
            """
            subprocess.run(["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", probe],
                           cwd=home, check=True, timeout=60)
        else:
            subprocess.run(["swift", ROOT / "build/desktop/window.swift", str(process.pid)],
                           check=True, timeout=90)
        check(process.poll() is None, "App exited during startup")
    finally:
        if process.poll() is None:
            if platform == "windows":
                subprocess.run(["taskkill.exe", "/T", "/F", "/PID", str(process.pid)], check=True, timeout=15)
            else:
                process.terminate()
            process.wait(timeout=10)


def verify(work, platform, arch, native):
    info = product_info()
    name = f"dsh-go-{info['version']}-{platform}-{arch}"
    archive = OUTPUT / f"{name}.zip"
    checksum = archive.with_suffix(".zip.sha256")
    check(checksum.read_bytes() == f"{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}\n".encode(),
          "Invalid ZIP checksum")
    mac = platform == "darwin"
    bundle = work / (info["productName"] + " (Wails).app" if mac else name)
    resources = bundle / "Contents/Resources" if mac else bundle
    binary = bundle / ("Contents/MacOS/dsh-go" if mac else "dsh-go.exe")
    runtime = resources / ("node" if mac else "data/node")
    node = runtime / ("bin/node" if mac else "node.exe")
    npm = runtime / ("lib/node_modules/npm" if mac else "node_modules/npm")
    if mac and native:
        subprocess.run(["ditto", "-x", "-k", archive, work], check=True)
        subprocess.run(["codesign", "--verify", "--strict", "--deep", bundle], check=True)
        check(os.access(binary, os.X_OK) and os.access(node, os.X_OK), "Missing executable permissions")
    else:
        with zipfile.ZipFile(archive) as z:
            if mac:
                for item in (binary, node):
                    mode = z.getinfo(item.relative_to(work).as_posix()).external_attr >> 16
                    check(mode & 0o111, f"Missing executable permissions for {item}")
            z.extractall(work)
    for file in (resources / "LICENSE", resources / "ASSETS.md", resources / "THIRD_PARTY_NOTICES.md",
                 runtime / "LICENSE", npm / "bin/npm-cli.js", npm / "package.json"):
        check(file.stat().st_size, f"Empty file {file}")
    check((runtime / "VERSION").read_text().strip() == NODE, "Wrong Node VERSION file")
    inspect_executable(binary, platform, arch)
    inspect_executable(node, platform, arch, node=True)
    metadata = subprocess.check_output(["go", "version", "-m", binary], text=True)
    settings = {line.split("\t", 2)[2] for line in metadata.splitlines() if line.startswith("\tbuild\t")}
    tags = "production,purego" if mac and "CGO_ENABLED=0" in settings else "production"
    check({f"GOOS={platform}", f"GOARCH={arch}", f"-tags={tags}"} <= settings, "Wrong Go build settings")
    check("\tdep\tgithub.com/wailsapp/wails/v3\tv3.2.0\t" in metadata, "Wrong Wails version")
    if mac:
        plist = plistlib.loads((bundle / "Contents/Info.plist").read_bytes())
        check(plist["CFBundleName"] == bundle.stem and
              plist["CFBundleIdentifier"] == info["productIdentifier"] and
              plist["CFBundleVersion"] == plist["CFBundleShortVersionString"] == info["version"] and
              plist["CFBundleExecutable"] == binary.name and
              (resources / plist["CFBundleIconFile"]).is_file(), "Bundle metadata mismatch")
        if native:
            check("CGO_ENABLED=1" in settings, "Expected native macOS CGO build")
    else:
        check((npm / "npmrc").read_text().strip() == "prefix=${APPDATA}/npm", "Missing npm install prefix")
    if native:
        launch(binary, node, npm, work, platform)
    print(archive.name, "native launch OK" if native else "archive inspection OK (not launched)")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inspect", nargs=2, metavar=("GOOS", "GOARCH"), help="Check a cross-build without executing it")
    args = parser.parse_args()
    target = args.inspect or subprocess.check_output(["go", "env", "GOHOSTOS", "GOHOSTARCH"], text=True).split()
    check(target[0] in ("darwin", "windows"), "Use --inspect GOOS GOARCH to check a cross-build")
    with tempfile.TemporaryDirectory(prefix="DSH Go ") as temp:
        verify(Path(temp), *target, native=not args.inspect)
