"""Compare the complete NSIS payload with its portable build, without installing."""

import hashlib
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
import zipfile

if __package__:
    from .package import OUTPUT, product_info
else:
    from package import OUTPUT, product_info


class WindowsSetup(unittest.TestCase):
    def test_installer_payload(self):
        name = f"dsh-go-{product_info()['version']}-windows-amd64"
        setup = OUTPUT / f"{name}-setup.exe"
        with tempfile.TemporaryDirectory() as temp, zipfile.ZipFile(OUTPUT / f"{name}.zip") as portable:
            directory = Path(temp)
            subprocess.run([shutil.which("7z") or "7z", "x", "-bd", "-y", setup], cwd=directory,
                           stdout=subprocess.DEVNULL, check=True)
            self.assertTrue((directory / "uninstall.exe").is_file())
            files = {p.relative_to(directory).as_posix() for p in directory.rglob("*") if p.is_file()}
            files = {f for f in files if f != "uninstall.exe" and not f.startswith("$PLUGINSDIR/")}
            expected = {i.filename.removeprefix(name + "/") for i in portable.infolist() if not i.is_dir()}
            self.assertEqual(files, expected)
            self.assertTrue({"dsh-go.exe", "data/node/node.exe", "data/node/node_modules/npm/bin/npm-cli.js"} <= files)
            for file in files:
                with portable.open(f"{name}/{file}") as source, (directory / file).open("rb") as installed:
                    self.assertEqual(hashlib.file_digest(source, "sha256").digest(),
                                     hashlib.file_digest(installed, "sha256").digest(), file)


if __name__ == "__main__":
    unittest.main()
