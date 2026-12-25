"""Run the packaged app on a private X11 display and D-Bus session without a tray."""

from pathlib import Path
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


def launch(root):
    version = deb.metadata()["version"]
    archive = deb.OUTPUT / f"dsh-go_{version}_amd64.deb"
    subprocess.run(["dpkg-deb", "-x", archive, root], check=True)
    binary = root / "usr/bin/dsh-go"
    # With no panel, --minimized must not leave the user with an invisible app.
    app = subprocess.Popen([binary, "--minimized"], cwd=root)
    try:
        for _ in range(120):
            if app.poll() is not None:
                raise RuntimeError("DSH Go exited during startup")
            current = windows()
            if current:
                info = subprocess.check_output(["xwininfo", "-id", current[0]], text=True)
                if "Map State: IsViewable" in info:
                    break
            time.sleep(0.25)
        else:
            raise RuntimeError("DSH Go did not show its main window")
        owner = subprocess.check_output(["xprop", "-id", current[0], "_NET_WM_PID"], text=True)
        if len(current) != 1 or not owner.strip().endswith(f"= {app.pid}"):
            raise RuntimeError("Expected a single window owned by the first launch")
        subprocess.run([binary], check=True, cwd=root, timeout=15)
        if app.poll() is not None or windows() != current:
            raise RuntimeError("Second launch did not reuse the original window")
        print(archive.name, "native launch and single instance OK")
    finally:
        if app.poll() is None:
            app.terminate()
        app.wait(timeout=10)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="DSH Go ") as work:
        launch(Path(work))
