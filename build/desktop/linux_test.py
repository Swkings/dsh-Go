"""Run the packaged app on a private X11 display and D-Bus session without a tray."""

import ctypes
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time

if __package__:
    from . import deb
else:
    import deb


def windows():
    tree = subprocess.check_output(["xwininfo", "-root", "-tree"], text=True)
    return [line.split()[0] for line in tree.splitlines() if '"DSH Go"' in line]


def geometry(info):
    fields = ("Absolute upper-left X", "Absolute upper-left Y", "Width", "Height")
    return [int(re.search(field + r":\s+(-?\d+)", info)[1]) for field in fields]


def check_move(window, path):
    # Xvfb has no window manager to drag the title bar for us.
    display = ctypes.CDLL("libX11.so.6")
    display.XOpenDisplay.restype = ctypes.c_void_p
    connection = ctypes.c_void_p(display.XOpenDisplay(None))
    if not connection:
        raise RuntimeError("Cannot open the test display")
    target = dict(X=54, Y=36, Width=1000, Height=680)
    try:
        display.XMoveResizeWindow(connection, ctypes.c_ulong(int(window, 16)), *target.values())
        display.XSync(connection, 0)
    finally:
        display.XCloseDisplay(connection)
    for _ in range(50):
        if json.loads(path.read_text())["normal"] == target:
            return
        time.sleep(0.1)
    raise RuntimeError("The packaged app did not persist the moved window")


def launch(root):
    version = deb.metadata()["version"]
    archive = deb.OUTPUT / f"dsh-go_{version}_amd64.deb"
    subprocess.run(["dpkg-deb", "-x", archive, root], check=True)
    binary = root / "usr/bin/dsh-go"
    check_window(root, archive.name, binary, os.environ)


def check_window(root, name, binary, env, *, image=None):
    config = root / "config"
    path = config / "dsh-go/window.json"
    path.parent.mkdir(parents=True)
    initial = dict(X=35, Y=26, Width=960, Height=640)
    path.write_text(json.dumps({"normal": initial}))
    env = dict(env, XDG_CONFIG_HOME=str(config), GDK_SCALE="1", LC_ALL="C.UTF-8")
    first = dict(env, APPIMAGE=str(image), APPDIR=str(binary.parent)) if image else env
    second = [image, "--appimage-extract-and-run"] if image else [binary]
    # With no panel, --minimized must not leave the user with an invisible app.
    app = subprocess.Popen([binary, "--minimized"], cwd=root, env=first)
    try:
        for _ in range(120):
            if app.poll() is not None:
                raise RuntimeError("DSH Go exited during startup")
            current = windows()
            if current:
                info = subprocess.check_output(["xwininfo", "-id", current[0]], text=True, env=env)
                if "Map State: IsViewable" in info and geometry(info) == list(initial.values()):
                    break
            time.sleep(0.25)
        else:
            raise RuntimeError("DSH Go did not restore a visible main window")
        owner = subprocess.check_output(["xprop", "-id", current[0], "_NET_WM_PID"], text=True)
        if len(current) != 1 or not owner.strip().endswith(f"= {app.pid}"):
            raise RuntimeError("Expected a single window owned by the first launch")
        subprocess.run(second, check=True, cwd=root, timeout=20, env=env)
        if app.poll() is not None or windows() != current:
            raise RuntimeError("Second launch did not reuse the original window")
        check_move(current[0], path)
        print(name, "native launch, single instance and window placement OK")
    finally:
        if app.poll() is None:
            app.terminate()
        app.wait(timeout=10)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="DSH Go ") as work:
        launch(Path(work))
