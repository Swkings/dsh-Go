"""Install only in a disposable root. No sudo, maintainer scripts or system writes."""

from contextlib import chdir
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest

if __package__:
    from . import deb, package
else:
    import deb
    import package


class DebianPackageTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="deb test ")
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)
        self.root = self.work / "root"
        self.db = self.root / "var/lib/dpkg"
        self.db.mkdir(parents=True)
        self.home = self.root / "home/test"
        self.home.mkdir(parents=True)
        self.env = {
            "HOME": str(self.home), "PATH": "/usr/sbin:/usr/bin:/sbin:/bin",
            "LC_ALL": "C.UTF-8", "TMPDIR": str(self.work), "GOMAXPROCS": "2",
            "npm_config_offline": "true", "npm_config_update_notifier": "false",
            "npm_config_globalconfig": str(self.home / "npmrc"),
        }

    def execute(self, *args):
        return subprocess.run(args, cwd=self.work, check=True, env=self.env,
                              text=True, stdout=subprocess.PIPE).stdout.strip()

    def dpkg(self, *args):
        return self.execute("dpkg", "--force-not-root", "--no-triggers", f"--root={self.root}",
                            f"--admindir={self.db}", f"--log={self.work / 'dpkg.log'}", *args)

    def installed(self, version):
        status = self.execute("dpkg-query", f"--admindir={self.db}", "-W",
                              "-f=${Status} ${Version}", "dsh-go")
        self.assertEqual(status, "install ok installed " + version)
        self.assertEqual(self.dpkg("--verify", "dsh-go"), "")

    def test_portable_launcher_ownership(self):
        data = self.home / "XDG data"
        self.env["XDG_DATA_HOME"] = str(data)
        for app_id, executable in (("io.github.ccch1mneyyy.dsh_go", "dsh_go"),
                                   (deb.metadata()["productIdentifier"], "dsh-go")):
            with self.subTest(executable=executable):
                desktop = data / "applications" / f"{app_id}.desktop"
                icon = data / "icons/hicolor/256x256/apps" / f"{app_id}.png"
                bundles = []
                for version in ("A", "B"):
                    bundle = self.work / executable / f'版本 {version} [1] 50% "a" $b `c` \\d'
                    (bundle / "data").mkdir(parents=True)
                    if executable == "dsh_go":
                        for name in ("install-linux.sh", "dsh-go.desktop"):
                            shutil.copyfile(package.ROOT / "tooling/desktop" / name, bundle / name)
                        assets = bundle / "data/flutter_assets/desktop"
                        assets.mkdir(parents=True)
                        (assets / "app_icon.png").write_bytes(b"icon")
                    else:
                        with chdir(package.ROOT):
                            package.linux_resources(bundle, app_id)
                    (bundle / executable).touch(mode=0o755)
                    script = bundle / "install-linux.sh"
                    bundles.append(script)
                    self.execute("bash", script)
                    self.assertIn(f"版本 {version} [1] 50%%", desktop.read_text())
                current = desktop.read_bytes(), icon.read_bytes()
                self.execute("bash", bundles[0], "--uninstall")
                self.assertEqual((desktop.read_bytes(), icon.read_bytes()), current)
                self.execute("bash", bundles[1], "--uninstall")
                self.assertFalse(desktop.exists())
                self.assertFalse(icon.exists())
                self.execute("bash", bundles[1])
                icon.write_bytes(b"custom")
                self.execute("bash", bundles[1], "--uninstall")
                self.assertFalse(desktop.exists())
                self.assertEqual(icon.read_bytes(), b"custom")

    def test_install_upgrade_remove(self):
        # Mirror only the dependency names and versions. dpkg's dependency
        # resolver still checks the actual package, without --force-depends.
        packages = [dep.split()[0] for dep in deb.DEPENDS.split(",")]
        fields = "Package: ${Package}\nStatus: ${Status}\nArchitecture: ${Architecture}\nVersion: ${Version}\n"
        status = self.execute("dpkg-query", "-W", "-f=" + fields + "Maintainer: Test\nDescription: Test\n\n",
                              *packages)
        (self.db / "status").write_text(status + "\n\n")
        (self.db / "info").mkdir()
        for name in packages:
            (self.db / "info" / f"{name}.list").touch()
        user_files = [self.home / p for p in (".config/dsh-go/settings", ".dsh-go/agents/state",
                                             ".dsh/sessions/example", ".local/bin/dsh")]
        for file in user_files:
            file.parent.mkdir(parents=True)
            file.write_bytes(b"keep")
        meta = deb.metadata()
        version, app_id = meta["version"], meta["productIdentifier"]
        package = Path(self.execute(sys.executable, "-B", Path(deb.__file__).resolve(),
                                    "amd64", "--output", self.work))
        self.assertEqual(package, self.work / f"dsh-go_{version}_amd64.deb")
        self.assertEqual(package.stat().st_mode & 0o777, 0o644)
        self.assertEqual(self.execute("sha256sum", "--check", package.name + ".sha256"), package.name + ": OK")
        self.assertEqual(self.execute("dpkg-deb", "-f", package, "Architecture"), "amd64")
        controls = self.work / "control"
        self.execute("dpkg-deb", "-e", package, controls)
        self.assertEqual({f.name for f in controls.iterdir()}, {"control", "md5sums"})
        self.assertTrue(all(line.split()[1] == "root/root"
                            for line in self.execute("dpkg-deb", "-c", package).splitlines()))

        # Use a tiny predecessor to verify a real package upgrade and removal
        # of obsolete files without keeping two copies of Node on disk.
        old = self.work / "old"
        (old / deb.APP).mkdir(parents=True)
        (old / deb.APP / "obsolete").write_text("old")
        (old / deb.APP / "dsh-go").write_text("old")
        deb.control(old, "0~test", "amd64")
        previous = self.work / "old.deb"
        self.execute("dpkg-deb", "--root-owner-group", "-b", old, previous)
        self.dpkg("--install", previous)
        self.installed("0~test")
        self.dpkg("--install", package)
        self.installed(version)
        app = self.root / deb.APP
        self.assertFalse((app / "obsolete").exists())
        launcher = self.root / "usr/bin/dsh-go"
        self.assertEqual(launcher.resolve(), app / "dsh-go")
        archive = deb.OUTPUT / f"dsh-go-{version}-linux-amd64.tar.gz"
        check = subprocess.check_output(["sha256sum", "--check", archive.name + ".sha256"], cwd=archive.parent,
                                        env=self.env)
        self.assertEqual(check, f"{archive.name}: OK\n".encode())
        with tarfile.open(archive, "r|gz") as tar:
            for item in tar:
                path = item.name.partition("/")[2]
                if path in ("dsh-go", "data/node/node"):
                    exe = app / path
                    self.assertEqual(exe.stat().st_mode & 0o777, 0o755)
                    with tar.extractfile(item) as src, exe.open("rb") as dest:
                        for chunk in iter(lambda: src.read(1024 * 1024), b""):
                            self.assertTrue(dest.read(len(chunk)) == chunk, f"{path} changed")
                        self.assertFalse(dest.read(1))
        desktop = self.root / f"usr/share/applications/{app_id}.desktop"
        icon = self.root / f"usr/share/icons/hicolor/256x256/apps/{app_id}.png"
        entries = desktop.read_text().splitlines()
        self.assertIn("Exec=/usr/bin/dsh-go", entries)
        self.assertIn("Icon=" + app_id, entries)
        self.assertTrue(icon.is_file())
        self.assertTrue((self.root / deb.DOC / "copyright").is_file())
        if shutil.which("desktop-file-validate", path=self.env["PATH"]):
            self.execute("desktop-file-validate", desktop)
        node = launcher.resolve().parent / "data/node/node"
        self.assertEqual(self.execute(node, "--version"), deb.NODE)
        npm = node.parent / "node_modules/npm/bin/npm-cli.js"
        self.assertEqual(self.execute(node, npm, "prefix", "--global"), str(self.home / ".local"))

        self.dpkg("--remove", "dsh-go")
        for path in (app, launcher, desktop, icon, self.root / deb.DOC):
            self.assertFalse(os.path.lexists(path), path)
        self.dpkg("--install", package)
        self.installed(version)
        self.dpkg("--purge", "dsh-go")
        self.assertNotIn("Package: dsh-go\n", (self.db / "status").read_text())
        for file in user_files:
            self.assertEqual(file.read_bytes(), b"keep")

    def test_rejects_archive_links_and_traversal(self):
        for name, kind in (("pkg/data/node/../../../escape", tarfile.REGTYPE),
                           ("pkg/data/node/node", tarfile.SYMTYPE),
                           ("other/data/node/node", tarfile.REGTYPE)):
            archive = self.work / "input.tar.gz"
            with tarfile.open(archive, "w:gz") as tar:
                member = tarfile.TarInfo(name)
                member.type = kind
                tar.addfile(member)
            with self.assertRaises(SystemExit):
                deb.payload(self.root, archive, "pkg", "id")


if __name__ == "__main__":
    unittest.main()
