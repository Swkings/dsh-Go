"""Check the NSIS payload and file-in-use preflight without installing anything."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
import zipfile

if __package__:
    from .package import OUTPUT, product_info, windows_installer
else:
    from package import OUTPUT, product_info, windows_installer


class InstallerGuard(unittest.TestCase):
    def test_guard(self):
        with tempfile.TemporaryDirectory(prefix="DSH Go ") as temp:
            stage = Path(temp)
            bundle = stage / "fixture"
            images = [bundle / "dsh-go.exe", bundle / "data/node/node.exe"]
            for path in images:
                path.parent.mkdir(parents=True)
                path.write_bytes(b"original")
            self.assertTrue(windows_installer(stage, bundle, product_info()).is_file())
            flag = "/" if os.name == "nt" else "-"
            compiler = [shutil.which("makensis"), flag + "V1", flag + "INPUTCHARSET", "UTF8",
                        flag + "DPAYLOAD=fixture"]
            expanded = subprocess.check_output([*compiler, flag + "OUTPUTCHARSET", "UTF8", flag + "PPO", "windows.nsi"], cwd=stage,
                                               encoding="utf-8", errors="replace")
            for label, first_change in (("DSH Go (Wails)", "SetOutPath"), ("Uninstall", "Delete ")):
                section = expanded.split(f'Section "{label}"', 1)[1].split("SectionEnd", 1)[0]
                self.assertIn(first_change, section)
                before = section.split(first_change, 1)[0]
                self.assertIn(r"$INSTDIR\dsh-go.exe", before)
                self.assertIn(r"$INSTDIR\data\node\node.exe", before)
                self.assertEqual(before.count("kernel32::CreateFileW"), 2)
                self.assertEqual(before.count("/SD IDCANCEL"), 2)

            startup = expanded.split('Section /o "$(Startup)"', 1)[1].split("SectionEnd", 1)[0]
            self.assertIn(r'CopyFileW(w "$PLUGINSDIR\startup.lnk", w "$SMSTARTUP\DSH Go (Wails).lnk", i 1)', startup)
            self.assertNotIn(r'CreateShortcut "$SMSTARTUP', startup)

            # All probes and shortcuts are confined to the fixture. Never install
            # anything, register a login item or run a target executable.
            (stage / "probe.nsi").write_text(r"""Unicode true
RequestExecutionLevel user
OutFile probe.exe
LangString Busy 1033 "Busy"
!define PRODUCT_EXECUTABLE "dsh-go.exe"
!include windows_guard.nsh
Section
  StrCpy $INSTDIR "$EXEDIR\fixture"
  !insertmacro RequireClosed
  ${If} ${FileExists} "$INSTDIR\dsh-go.exe"
    SetOutPath "$INSTDIR"
    !insertmacro InstallLoginShortcut "$INSTDIR\client.lnk"
    ${If} $6 != 1
      SetErrorLevel 68
      Quit
    ${EndIf}
    !insertmacro RemoveLoginShortcut "$INSTDIR\client.lnk"
    CreateShortcut "$INSTDIR\other.lnk" "$INSTDIR\data\node\node.exe" "--minimized"
    CreateShortcut "$INSTDIR\args.lnk" "$INSTDIR\dsh-go.exe" "--other"
    !insertmacro InstallLoginShortcut "$INSTDIR\other.lnk"
    !insertmacro RemoveLoginShortcut "$INSTDIR\other.lnk"
    !insertmacro InstallLoginShortcut "$INSTDIR\args.lnk"
    !insertmacro RemoveLoginShortcut "$INSTDIR\args.lnk"
  ${EndIf}
SectionEnd
""", encoding="utf-8")
            subprocess.run([*compiler, "probe.nsi"], cwd=stage, check=True)
            if os.name == "nt":
                def probe():
                    return subprocess.run([stage / "probe.exe", "/S"], cwd=stage, timeout=10).returncode

                self.assertEqual(probe(), 0)
                self.assertFalse((bundle / "client.lnk").exists())
                self.assertTrue((bundle / "other.lnk").is_file())
                self.assertTrue((bundle / "args.lnk").is_file())
                for path in images:
                    with path.open("rb"):
                        self.assertEqual(probe(), 67)
                    self.assertEqual(path.read_bytes(), b"original")
                    path.unlink()
                self.assertEqual(probe(), 0)


class WindowsSetup(unittest.TestCase):
    def test_installer_payload(self):
        name = f"dsh-go-{product_info()['version']}-windows-amd64"
        setup = OUTPUT / f"{name}-setup.exe"
        expected = f"{hashlib.sha256(setup.read_bytes()).hexdigest()}  {setup.name}\n"
        self.assertEqual(setup.with_suffix(".exe.sha256").read_bytes(), expected.encode())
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
