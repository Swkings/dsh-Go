"""Run with /usr/bin/python3 -B build/desktop/linux_tray_test.py <production binary>.

Requires xvfb, x11-utils, python3-dbus and python3-gi. The panel is a test
StatusNotifierWatcher. The window, menu, close hook and app are production.
"""

import ctypes as c
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time


def isolated(binary):
    with tempfile.TemporaryDirectory(prefix="") as home:
        # No activation directories or path to the desktop's system bus.
        config = Path(home, "session.conf")
        config.write_text(f"""<busconfig>
            <type>session</type><listen>unix:path={home}/bus</listen>
            <auth>EXTERNAL</auth><policy context="default">
            <allow user="*"/><allow own="*"/><allow send_destination="*"/>
            <allow receive_sender="*"/></policy></busconfig>""")
        env = dict(HOME=home, TMPDIR=home, XDG_RUNTIME_DIR=home, XDG_CONFIG_HOME=home + "/config",
                   PATH=os.environ["PATH"], GDK_BACKEND="x11", GTK_A11Y="none", XDG_SESSION_TYPE="x11",
                   LIBGL_ALWAYS_SOFTWARE="1", MESA_SHADER_CACHE_DISABLE="true",
                   DBUS_SYSTEM_BUS_ADDRESS="unix:path=" + home + "/none", LC_ALL="C.UTF-8")
        subprocess.run(["dbus-run-session", "--config-file=" + str(config), "--", "xvfb-run", "-a",
                        sys.executable, "-I", "-B", Path(__file__).resolve(), "--worker", binary],
                       cwd=home, env=env, check=True)


def close(window):
    # Send WM_DELETE_WINDOW, not XDestroyWindow, so Wails gets its close hook.
    class Message(c.Structure):
        _fields_ = [("type", c.c_int), ("serial", c.c_ulong), ("sent", c.c_int),
                    ("display", c.c_void_p), ("window", c.c_ulong), ("message", c.c_ulong),
                    ("format", c.c_int), ("data", c.c_long * 5)]

    x = c.CDLL("libX11.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(None))
    if not display:
        raise RuntimeError("Missing test display")
    try:
        wid = c.c_ulong(int(window, 16))
        event = Message(33, 0, 0, display, wid, x.XInternAtom(display, b"WM_PROTOCOLS", 0), 32)
        event.data[0] = x.XInternAtom(display, b"WM_DELETE_WINDOW", 0)
        if not x.XSendEvent(display, wid, 0, 0, c.byref(event)):
            raise RuntimeError("WM_DELETE_WINDOW failed")
        x.XSync(display, 0)
    finally:
        x.XCloseDisplay(display)


def exercise(binary):
    import dbus
    import dbus.service
    from dbus.mainloop.glib import DBusGMainLoop
    from gi.repository import GLib

    watcher = "org.kde.StatusNotifierWatcher"
    item = "org.kde.StatusNotifierItem"
    props = "org.freedesktop.DBus.Properties"

    class Panel(dbus.service.Object):
        active = True
        target = None

        @dbus.service.method(props, in_signature="ss", out_signature="v")
        def Get(self, interface, name):
            assert (interface, name) == (watcher, "IsStatusNotifierHostRegistered")
            return self.active

        @dbus.service.method(watcher, in_signature="s", sender_keyword="sender")
        def RegisterStatusNotifierItem(self, path, sender):
            self.target = (sender, path)

    DBusGMainLoop(set_as_default=True)
    bus = dbus.SessionBus()
    name = dbus.service.BusName(watcher, bus, do_not_queue=True)
    panel = Panel(name, "/StatusNotifierWatcher")
    context = GLib.MainContext.default()

    def wait(label, condition):
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            while context.pending():
                context.iteration(False)
            if condition():
                return
            if app.poll() is not None:
                raise RuntimeError(f"Premature exit during {label}")
            time.sleep(0.05)
        raise RuntimeError(f"Timeout during {label}")

    def windows():
        tree = subprocess.check_output(["xwininfo", "-root", "-tree"], text=True)
        return [line.split()[0] for line in tree.splitlines() if '"DSH Go"' in line]

    def visible(window):
        return "Map State: IsViewable" in subprocess.check_output(["xwininfo", "-id", window], text=True)

    for end in ("quit", "panel lost", "opt out"):
        if end == "opt out":
            setting = Path(os.environ["XDG_CONFIG_HOME"], "dsh-go", "close-to-tray")
            setting.parent.mkdir(parents=True, exist_ok=True)
            setting.write_text("false")
        panel.active, panel.target = True, None
        app = subprocess.Popen([binary, "--minimized"] if end == "quit" else [binary])
        try:
            wait("tray registration", lambda: panel.target)
            sender, path = panel.target
            daemon = bus.get_object("org.freedesktop.DBus", "/org/freedesktop/DBus")
            assert daemon.GetConnectionUnixProcessID(sender) == app.pid
            tray = bus.get_object(sender, path)
            assert tray.Get(item, "Status", dbus_interface=props) == "Active"
            menu = dbus.Interface(bus.get_object(sender, tray.Get(item, "Menu", dbus_interface=props)),
                                  "com.canonical.dbusmenu")

            def labels():
                _, (_, _, children) = menu.GetLayout(0, -1, ["label"])
                return {data["label"]: key for key, data, _ in children if "label" in data}

            def click(label):
                menu.Event(labels()[label], "clicked", dbus.Int32(0, variant_level=1), 0)

            def activate():
                tray.Activate(0, 0, dbus_interface=item)

            def relaunch():
                with subprocess.Popen([binary]) as second:
                    try:
                        wait("second instance", lambda: second.poll() is not None)
                        assert second.returncode == 0
                    finally:
                        if second.poll() is None:
                            second.terminate()

            if end == "quit":
                # The WebView sets its menu labels after startup, including while hidden.
                wait("English menu", lambda: "Open DSH Go" in labels())
                assert not any(visible(w) for w in windows())
                activate()
            wait("first window", windows)
            window, = windows()
            wait("visible window", lambda: visible(window))
            pid = subprocess.check_output(["xprop", "-id", window, "_NET_WM_PID"], text=True)
            assert pid.strip().endswith(f"= {app.pid}")
            if end == "quit":
                for restore in (activate, lambda: click("Open DSH Go"), relaunch):
                    close(window)
                    wait("hide on close", lambda: not visible(window))
                    restore()
                    wait("restore original window", lambda: visible(window))
                    assert windows() == [window]
                click("Quit")
            else:
                panel.active = end != "panel lost"
                close(window)
            wait(end, lambda: app.poll() is not None)
            assert app.returncode == 0
            print(f"Linux production tray ({end}) OK")
        finally:
            if app.poll() is None:
                app.terminate()
            app.wait(timeout=10)


if __name__ == "__main__":
    if len(sys.argv) == 2:
        isolated(Path(sys.argv[1]).resolve(strict=True))
    elif (sys.argv[1:2] == ["--worker"] and os.environ["DBUS_SESSION_BUS_ADDRESS"].startswith(
            f"unix:path={Path.cwd()}/bus,") and os.environ["XAUTHORITY"].startswith(f"{Path.cwd()}/")):
        exercise(sys.argv[2])
    else:
        sys.exit(__doc__)
