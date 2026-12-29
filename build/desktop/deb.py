"""Build a native Debian package from the current Wails Linux portable archive."""

import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile

if __package__:
    from .package import NODE, OUTPUT, ROOT, finish_package
else:
    from package import NODE, OUTPUT, ROOT, finish_package

APP = Path("usr/lib/dsh-go")
DOC = Path("usr/share/doc/dsh-go")
# Minimums from dpkg-shlibdeps for the GTK4/WebKit 6 Wails build and pinned Node.
DEPENDS = ("libc6 (>= 2.34), libgcc-s1 (>= 3.4), libglib2.0-0t64 (>= 2.79.0), "
           "libgtk-4-1 (>= 4.13.8), libjavascriptcoregtk-6.0-1, libsoup-3.0-0 (>= 2.4.0), "
           "libstdc++6 (>= 10.2), libwebkitgtk-6.0-4 (>= 2.39.91), libx11-6")


def metadata():
    config = (ROOT / "build/config.yml").read_text(encoding="utf-8")
    return dict(re.findall(r'^  (version|productIdentifier): "([^"]+)"$', config, flags=re.M))


def payload(root, archive, name, app_id, *, command="/usr/bin/dsh-go"):
    launcher = Path(f"usr/share/applications/{app_id}.desktop")
    destinations = {
        "LICENSE": DOC / "copyright",
        "ASSETS.md": DOC / "ASSETS.md",
        "THIRD_PARTY_NOTICES.md": DOC / "THIRD_PARTY_NOTICES.md",
        "dsh-go": APP / "dsh-go",
        "dsh-go.desktop": launcher,
        "data/app_icon.png": Path(f"usr/share/icons/hicolor/256x256/apps/{app_id}.png"),
    }
    # Never unpack links, special files or the portable per-user installer.
    with tarfile.open(archive, "r|gz") as tar:
        for item in tar:
            directory, _, relative = item.name.partition("/")
            if directory != name or ".." in relative.split("/") or relative.startswith("/"):
                raise SystemExit("Unexpected portable archive path")
            if item.isdir():
                continue
            if not item.isfile() or "\n" in relative:
                raise SystemExit("Unexpected portable archive entry")
            if relative == "install-linux.sh":
                continue
            path = APP / relative if relative.startswith("data/node/") else destinations.get(relative)
            if not path:
                raise SystemExit(f"Unrecognized portable archive member: {relative}")
            target = root / path
            target.parent.mkdir(parents=True, exist_ok=True)
            with tar.extractfile(item) as src, target.open("xb") as out:
                shutil.copyfileobj(src, out)
            target.chmod(0o755 if item.mode & 0o111 else 0o644)

    node = root / APP / "data/node"
    required = [*(root / path for path in destinations.values()), node / "LICENSE", node / "VERSION", node / "node",
                node / "node_modules/npm/bin/npm-cli.js", node / "node_modules/npm/npmrc"]
    for file in required:
        if not file.is_file():
            raise SystemExit(f"Portable archive is missing {file.name}")
    if (node / "VERSION").read_text().strip() != NODE:
        raise SystemExit("Portable archive uses a different Node release")
    for exe in (root / APP / "dsh-go", node / "node"):
        with exe.open("rb") as stream:
            elf = stream.read(20)
        if not (exe.stat().st_mode & 0o111 and elf[:6] == b"\x7fELF\x02\x01" and elf[18:20] == b"\x3e\0"):
            raise SystemExit(f"Expected amd64 Linux executable: {exe.name}")

    # Linux os.Executable resolves this link before looking for data/node/node.
    (root / "usr/bin").mkdir()
    (root / "usr/bin/dsh-go").symlink_to("../lib/dsh-go/dsh-go")
    desktop = root / launcher
    text = desktop.read_text(encoding="utf-8")
    if not {"Exec=dsh-go", "Icon=dsh-go", f"StartupWMClass={app_id}"}.issubset(text.splitlines()):
        raise SystemExit("Unexpected portable desktop entry")
    desktop.write_text(text.replace("Exec=dsh-go\n", f"Exec={command}\n")
                       .replace("Icon=dsh-go\n", f"Icon={app_id}\n"), encoding="utf-8")


def control(root, version, arch):
    size = 0
    hashes = []
    for path in sorted(root.rglob("*")):
        if path.is_symlink():
            continue
        if path.is_dir():
            path.chmod(0o755)
        else:
            size += (path.stat().st_size + 1023) // 1024
            # Debian's md5sums describes the installed payload for dpkg --verify.
            digest = hashlib.md5(usedforsecurity=False)
            with path.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
            hashes.append(f"{digest.hexdigest()}  {path.relative_to(root)}\n")
    meta = root / "DEBIAN"
    meta.mkdir()
    meta.chmod(0o755)
    (meta / "md5sums").write_text("".join(hashes), encoding="utf-8")
    (meta / "control").write_text(f"""Package: dsh-go
Version: {version}
Architecture: {arch}
Section: devel
Priority: optional
Maintainer: DSH Go contributors <Swkings@users.noreply.github.com>
Installed-Size: {size}
Depends: {DEPENDS}
Description: DSH Go desktop client
 Manage local and remote DSH sessions and Agent hosts.
 Includes a private Node.js runtime and npm.
""", encoding="utf-8")
    for file in meta.iterdir():
        file.chmod(0o644)


def build(arch, output):
    info = metadata()
    version = info["version"]
    name = f"dsh-go-{version}-linux-{arch}"
    archive = OUTPUT / f"{name}.tar.gz"
    if not archive.is_file():
        raise SystemExit(f"Build the Linux portable archive first: {archive.name}")
    output.mkdir(parents=True, exist_ok=True)
    dest = output / f"dsh-go_{version}_{arch}.deb"
    with tempfile.TemporaryDirectory(dir=output) as directory:
        stage = Path(directory)
        root = stage / "root"
        root.mkdir()
        root.chmod(0o755)
        payload(root, archive, name, info["productIdentifier"])
        control(root, version, arch)
        env = dict(os.environ)
        env.setdefault("SOURCE_DATE_EPOCH", "0")
        subprocess.run(["dpkg-deb", "--root-owner-group", "-Zgzip", "-z6", "--build", root,
                        stage / dest.name], check=True, env=env, stdout=subprocess.DEVNULL)
        built = stage / dest.name
        built.chmod(0o644)
        return finish_package(built, output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("arch", nargs="?", choices=["amd64"], default="amd64")
    parser.add_argument("--output", type=Path, default=OUTPUT)
    args = parser.parse_args()
    print(build(args.arch, args.output))
