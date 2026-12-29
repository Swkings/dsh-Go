"""Create a drag-install image from the macOS bundle just archived by package.py."""

from contextlib import contextmanager
import os
import subprocess


@contextmanager
def mounted(image, volume):
    # A private mount point avoids trusting Finder's volume name or detaching another copy.
    volume.mkdir()
    try:
        subprocess.run(["hdiutil", "attach", "-quiet", "-readonly", "-nobrowse", "-noautoopen",
                        "-mountpoint", volume, image], check=True)
        yield volume
    finally:
        if volume.is_mount():
            subprocess.run(["hdiutil", "detach", "-quiet", "-force", volume], check=True)


def check_layout(volume, app_name):
    link = volume / "Applications"
    if not link.is_symlink() or os.readlink(link) != "/Applications":
        raise SystemExit("Missing or invalid Applications link in disk image")
    app = volume / app_name
    visible = {item.name for item in volume.iterdir() if not item.name.startswith(".")}
    if visible != {app_name, link.name} or app.is_symlink() or not app.is_dir():
        raise SystemExit("Unexpected disk image contents")
    return app


def check_bundle(original, copy):
    subprocess.run(["diff", "-qr", original, copy], check=True)
    node = copy / "Contents/Resources/node/bin/node"
    if not all(os.access(path, os.X_OK) for path in (node, copy / "Contents/MacOS/dsh-go")):
        raise SystemExit("Missing executable permissions in disk image")
    subprocess.run(["codesign", "--verify", "--strict", node], check=True)
    subprocess.run(["codesign", "--verify", "--strict", "--deep", copy], check=True)


def build(bundle, image):
    # Move the signed bundle itself. The staging directory also holds the ZIP and may
    # contain the Node download, neither of which belongs on the volume.
    source = image.parent / "payload"
    source.mkdir()
    app = bundle.rename(source / bundle.name)
    (source / "Applications").symlink_to("/Applications")
    subprocess.run(["hdiutil", "create", "-quiet", "-volname", app.stem, "-srcfolder", source,
                    "-fs", "HFS+", "-format", "UDZO", image], check=True)
    subprocess.run(["hdiutil", "verify", "-quiet", image], check=True)
    with mounted(image, image.parent / "volume") as volume:
        check_bundle(app, check_layout(volume, app.name))
    return image
