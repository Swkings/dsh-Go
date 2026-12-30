"""Package only generic, original Flutter text for the main app's local notifications."""

import json
from pathlib import Path
import plistlib

PARTS = Path(__file__).resolve().parents[2] / "app/lib/l10n/parts"


def package(bundle):
    for lang in ("en", "zh", "es", "ja", "ko", "ru"):
        state = json.loads((PARTS / f"state_{lang}.arb").read_bytes())
        hive = json.loads((PARTS / f"hive_{lang}.arb").read_bytes())
        titles = {kind: state["stateAlertPublic" + kind] for kind in
                  ("Approval", "Question", "Done", "Stopped", "Failed")}
        titles["Open"] = hive["hiveOpenChat"]
        folder = bundle / ("zh-Hans.lproj" if lang == "zh" else lang + ".lproj")
        folder.mkdir(exist_ok=True)
        (folder / "ChatAlerts.strings").write_bytes(plistlib.dumps(titles, fmt=plistlib.FMT_BINARY))
