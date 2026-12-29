"""Check staging and cleanup anywhere. Only the Mac runners mount an actual image."""

from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

if __package__:
    from . import dmg, package
else:
    import dmg
    import package


class DiskImageStaging(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="DSH Go ")
        self.addCleanup(temp.cleanup)
        self.stage = Path(temp.name)
        self.bundle = self.stage / "DSH Go (Wails).app"
        self.bundle.mkdir()
        self.image = self.stage / "fixture.dmg"

    def test_cross_build_refused_before_download(self):
        with patch.object(sys, "platform", "linux"), patch.object(package, "runtime_archive") as node:
            with self.assertRaisesRegex(SystemExit, "native macOS"):
                package.package("darwin", "arm64", dmg=True)
            node.assert_not_called()

    def test_input_contains_only_the_new_app_and_absolute_link(self):
        (self.stage / "unrelated.zip").touch()
        (self.stage / "DSH Go.app").mkdir()
        (self.bundle / "fixture").write_bytes(b"current")
        with patch.object(subprocess, "run", side_effect=subprocess.CalledProcessError(1, "create")) as run:
            with self.assertRaises(subprocess.CalledProcessError):
                dmg.build(self.bundle, self.image)
        command = run.call_args.args[0]
        self.assertEqual(command[:2], ["hdiutil", "create"])
        source = command[command.index("-srcfolder") + 1]
        self.assertEqual({p.name for p in source.iterdir()}, {self.bundle.name, "Applications"})
        app = dmg.check_layout(source, self.bundle.name)
        self.assertEqual((app / "fixture").read_bytes(), b"current")
        self.assertFalse(self.image.exists())

    def test_wrong_link_or_extra_application_rejected(self):
        link = self.stage / "Applications"
        link.symlink_to("./Applications")
        with self.assertRaisesRegex(SystemExit, "Applications link"):
            dmg.check_layout(self.stage, self.bundle.name)
        link.unlink()
        link.symlink_to("/Applications")
        (self.stage / "Another.app").mkdir()
        with self.assertRaisesRegex(SystemExit, "contents"):
            dmg.check_layout(self.stage, self.bundle.name)

    def test_bad_payload_is_detached_before_failure_escapes(self):
        mount = self.stage / "mount"
        with patch.object(subprocess, "run") as run, patch.object(Path, "is_mount", return_value=True):
            with self.assertRaisesRegex(SystemExit, "Applications link"):
                with dmg.mounted(self.image, mount) as volume:
                    dmg.check_layout(volume, self.bundle.name)
        attach, detach = (c.args[0] for c in run.call_args_list)
        self.assertIn("-readonly", attach)
        self.assertEqual(attach[attach.index("-mountpoint") + 1], mount)
        self.assertEqual(detach[:2], ["hdiutil", "detach"])
        self.assertEqual(detach[-1], mount)

    def test_failed_attach_does_not_detach_a_different_disk(self):
        with patch.object(subprocess, "run", side_effect=subprocess.CalledProcessError(1, "attach")) as run:
            with self.assertRaises(subprocess.CalledProcessError):
                with dmg.mounted(self.image, self.stage / "mount"):
                    self.fail("Unexpected mount")
        run.assert_called_once()

    def test_changed_app_fails_before_signature_checks(self):
        original = self.bundle / "fixture"
        original.write_bytes(b"current")
        copy = self.stage / "copy"
        shutil.copytree(self.bundle, copy)
        (copy / original.name).write_bytes(b"changed")
        with self.assertRaises(subprocess.CalledProcessError) as failure:
            dmg.check_bundle(self.bundle, copy)
        self.assertEqual(failure.exception.cmd[0], "diff")

    def test_missing_executable_bit_rejected(self):
        for path in ("Contents/MacOS/dsh-go", "Contents/Resources/node/bin/node"):
            binary = self.bundle / path
            binary.parent.mkdir(parents=True)
            binary.touch(mode=0o755)
        copy = self.stage / "copy"
        shutil.copytree(self.bundle, copy)
        (copy / "Contents/Resources/node/bin/node").chmod(0o644)
        with self.assertRaisesRegex(SystemExit, "permissions"):
            dmg.check_bundle(self.bundle, copy)


@unittest.skipUnless(sys.platform == "darwin", "Requires the native macOS desktop:dmg build")
class NativeDiskImage(unittest.TestCase):
    def test_drag_copy_matches_signed_zip_after_unmount(self):
        arch = subprocess.check_output(["go", "env", "GOHOSTARCH"], text=True).strip()
        info = package.product_info()
        name = f"dsh-go-{info['version']}-darwin-{arch}"
        image = package.OUTPUT / f"{name}.dmg"
        expected = f"{package.sha256(image)}  {image.name}\n"
        self.assertEqual(image.with_suffix(".dmg.sha256").read_bytes(), expected.encode("ascii"))
        with tempfile.TemporaryDirectory(prefix="DSH Go ") as temp:
            work = Path(temp)
            app = work / (info["productName"] + " (Wails).app")
            subprocess.run(["ditto", "-x", "-k", package.OUTPUT / f"{name}.zip", work], check=True)
            copied = work / "Applications" / app.name
            copied.parent.mkdir()
            with dmg.mounted(image, work / "volume") as volume:
                subprocess.run(["ditto", dmg.check_layout(volume, app.name), copied], check=True)
            dmg.check_bundle(app, copied)


if __name__ == "__main__":
    unittest.main()
