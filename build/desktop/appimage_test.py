"""Verify a locally built AppImage on a private X11 display without requiring FUSE."""

import os
from pathlib import Path
import subprocess
import tempfile

if __package__:
    from . import linux_test, package
else:
    import linux_test
    import package


def verify(home):
    info = package.product_info()
    image = package.OUTPUT / f"dsh-go-{info['version']}-linux-amd64.AppImage"
    subprocess.run(["sha256sum", "--check", image.name + ".sha256"], check=True, cwd=image.parent)
    app_id = info["productIdentifier"]
    env = dict(os.environ, HOME=str(home), XDG_DATA_HOME=str(home / "data"),
               XDG_CACHE_HOME=str(home / "cache"), npm_config_offline="true")
    env.pop("DSH_GO_HOST_HOME", None)
    env.pop("DSH_BUNDLED_NODE", None)
    with tempfile.TemporaryDirectory(prefix="AppDir ", dir=home) as temp:
        root = Path(temp) / "squashfs-root"
        subprocess.run([image, "--appimage-extract"], check=True, cwd=temp, env=env, stdout=subprocess.DEVNULL)
        subprocess.run(["desktop-file-validate", root / f"{app_id}.desktop"], check=True)
        if not (root / ".DirIcon").samefile(root / f"{app_id}.png"):
            raise RuntimeError("Incorrect AppImage icon")
        # Start the extracted AppRun directly so we can verify X11 ownership.
        # The second launch exercises the real Type 2 runtime and argument forwarding.
        linux_test.check_window(home, image.name, root / "AppRun", env, image=image)

    # The detached Host must still have both node and npm after the mount is gone.
    node = home / ".dsh-go/runtime" / f"wails-node-{package.NODE}" / "node"
    version = subprocess.check_output([node, "--version"], text=True, env=env).strip()
    npm = node.parent / "node_modules/npm/bin/npm-cli.js"
    if version != package.NODE or not subprocess.check_output([node, npm, "--version"], env=env).strip():
        raise RuntimeError("Missing persistent Node or npm")
    print(image.name, "persistent Node and npm OK")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="DSH Go AppImage ") as work:
        verify(Path(work))
