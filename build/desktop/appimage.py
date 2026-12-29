"""Assemble the Wails Linux distribution and a pinned Type 2 runtime."""

import shutil
import subprocess
import tempfile
from pathlib import Path

if __package__:
    from . import deb, package
else:
    import deb
    import package

RUNTIME = "20251108"
RUNTIME_SHA256 = "2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d"


def appdir(root, archive, name, app_id):
    # Reuse the validated Linux payload, including the Node/npm layout,
    # notices and icons. Exec in an AppDir must not point at a system install.
    deb.payload(root, archive, name, app_id, command="dsh-go")
    entry = root / f"usr/share/applications/{app_id}.desktop"
    shutil.copyfile(entry, root / entry.name)
    icon = root / f"usr/share/icons/hicolor/256x256/apps/{app_id}.png"
    shutil.copyfile(icon, root / icon.name)
    (root / ".DirIcon").symlink_to(icon.name)
    shutil.copyfile(Path(__file__).with_name("AppRun"), root / "AppRun")
    (root / "AppRun").chmod(0o755)


def build():
    info = package.product_info()
    name = f"dsh-go-{info['version']}-linux-amd64"
    archive = package.OUTPUT / f"{name}.tar.gz"
    if not archive.is_file():
        raise SystemExit(f"Build the Linux portable archive first: {archive.name}")
    with tempfile.TemporaryDirectory(dir=package.OUTPUT, prefix=".stage-") as tmp:
        stage = Path(tmp)
        runtime = package.verified_download(
            f"runtime-x86_64-{RUNTIME}",
            f"https://github.com/AppImage/type2-runtime/releases/download/{RUNTIME}/runtime-x86_64",
            RUNTIME_SHA256, stage)
        root = stage / "AppDir"
        appdir(root, archive, name, info["productIdentifier"])
        image = stage / f"{name}.AppImage"
        filesystem = stage / "AppDir.squashfs"
        subprocess.run(["mksquashfs", root, filesystem, "-root-owned", "-noappend",
                        "-comp", "zstd", "-Xcompression-level", "15", "-b", "1M", "-no-progress"],
                       check=True, stdout=subprocess.DEVNULL)
        with image.open("wb") as out, runtime.open("rb") as header, filesystem.open("rb") as payload:
            shutil.copyfileobj(header, out)
            offset = out.tell()
            shutil.copyfileobj(payload, out)
        image.chmod(0o755)
        if int(subprocess.check_output([image, "--appimage-offset"])) != offset:
            raise SystemExit("AppImage payload offset mismatch")
        return package.finish_package(image, package.OUTPUT)


if __name__ == "__main__":
    print(build())
