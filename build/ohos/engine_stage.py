"""Add the local Node/Ark host to a fresh Wails entry, without a Flutter runtime."""

import importlib.util
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import zipfile
import zlib

if __package__:
    from . import build
else:
    import build

ROOT = Path(__file__).resolve().parents[2]
SOURCE = ROOT / "build/ohos/engine"
COMPOSITION = json.loads((ROOT / "runtime/ohos/package/composition.json").read_bytes())
ADDONS = tuple(COMPOSITION["nativeLibraries"].values())
HOST = "libdsh_host.so"
SHARED = "libc++_shared.so"
IMAGE = "libdsh_image_codec.so"
LIBS = ("libnode.so", HOST, *ADDONS)


def load(path):
    spec = importlib.util.spec_from_file_location(Path(path).stem, ROOT / path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


runtime = load("tooling/ohos/runtime_archive_audit.py")
hap_audit = load("tooling/ohos/audit-hap.py")
isolation = load("runtime/ohos/host/napi_isolation.py")


def required(name):
    value = os.getenv(name)
    if not value:
        raise SystemExit(f"Set {name} for the local OHOS engine")
    return Path(value).resolve()


def libraries(directory):
    # Only the image preload can load this optional addon. libsqlite3.so
    # replaces a Flutter AOT asset and has no consumer in the Wails host.
    return LIBS + tuple(name for name in (SHARED, IMAGE) if (directory / name).is_file())


def check_native(directory):
    headers = required("DSH_NODE_HEADERS")
    sdk = build.native_sdk()
    tools = sdk / "llvm/bin"
    node = directory / "libnode.so"
    host = directory / HOST
    # The gate treats plain N-API as exclusive to libdsh_host.so in this
    # set. Run it before the unrelated ArkWeb proxy is copied alongside.
    problems, report = hap_audit.load_audit()(directory, sdk)
    problems.extend(hap_audit.load_contract().check_files(node, host, tools / "llvm-nm"))
    if problems:
        raise ValueError("\n".join(problems))
    consumers = (HOST, *ADDONS)
    if (directory / IMAGE).is_file():
        # The general N-API gate would also accept a different renamed Node addon.
        image = load("runtime/ohos/image/verify-build.py")
        image.elf(tools / "llvm-readelf", directory / IMAGE, IMAGE)
        if image.exported(tools / "llvm-readelf", directory / IMAGE) != image.ENTRIES:
            raise ValueError(f"{IMAGE} must export exactly the two Node addon entry points")
        required_libs = {"libimage_source.so", "libpixelmap.so", "libimage_packer.so", "libnative_color_space_manager.so"}
        missing = required_libs.difference(report["libraries"][IMAGE]["needed"])
        if missing:
            raise ValueError(f"{IMAGE} lacks required SDK dependencies: {sorted(missing)}")
        consumers += (IMAGE,)
    for name in consumers:
        isolation.verify(headers, ROOT / "runtime/ohos/node/napi-rename.h", node,
                         tools / "llvm-readelf", directory / name, "ark" if name == HOST else "addon")


def stage_runtime(main):
    # getRawFd requires a single Stored inner archive. Never extract the
    # untrusted files/ tree, even into a temporary build directory.
    target = main / runtime.HAP_ASSET
    target.parent.mkdir(parents=True)
    with zipfile.ZipFile(required("DSH_OHOS_RUNTIME")) as source:
        entries = source.infolist()
        if (len(entries) != 1 or entries[0].filename != runtime.ASSET or
                entries[0].compress_type != zipfile.ZIP_STORED or entries[0].flag_bits & 9 or
                entries[0].file_size != entries[0].compress_size):
            raise ValueError(f"Expected one unencrypted Stored {runtime.ASSET}")
        with source.open(entries[0]) as payload, target.open("w+b") as raw:
            runtime.copy_archive(payload, raw)
            runtime.inspect_archive(raw)
            with zipfile.ZipFile(raw) as archive:
                manifest = runtime.parse_manifest(archive.read("manifest.json"))
                if manifest["dshVersion"] != COMPOSITION["dshVersion"]:
                    raise ValueError("Runtime DSH version does not match the OHOS composition")


def stage(entry, libs, original, check_library):
    native = required("DSH_OHOS_NATIVE_LIBS")
    for name in libraries(native):
        check_library(native / name)
        shutil.copyfile(native / name, libs / name)
    check_native(libs)
    main = entry / "src/main"
    stage_runtime(main)
    if not (SOURCE / "Engine.ets").is_file():
        raise ValueError("Missing the local Engine.ets adapter")
    ets = main / "ets"
    for module in SOURCE.glob("*.ets"):
        shutil.copyfile(module, ets / module.name)
    shutil.copytree(original / "ets/runtime", ets / "runtime", ignore=shutil.ignore_patterns("RuntimePlugin.ets"))
    types = "cpp/types/libdsh_host"
    shutil.copytree(original / types, main / types)
    package = entry / "oh-package.json5"
    data = json.loads(package.read_bytes())
    data["dependencies"][HOST] = f"file:./src/main/{types}"
    package.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
    (entry / "oh_modules" / HOST).symlink_to(f"../src/main/{types}", target_is_directory=True)


def verify(archive, libs):
    _, problems = runtime.audit_runtime(archive, required("DSH_OHOS_RUNTIME"))
    if problems:
        raise ValueError("\n".join(problems))
    # hvigor may strip non-loaded ELF sections. Follow the original HAP
    # gate for loaded bytes, then recheck any repacked set with the SDK.
    changed = False
    for name in libraries(libs):
        source = (libs / name).read_bytes()
        packaged = archive.read(f"libs/arm64-v8a/{name}")
        if source == packaged:
            continue
        if source[:32] != packaged[:32] or hap_audit.changes_outside_header(source, packaged):
            raise ValueError(f"Packaged native library changed: {name}")
        changed = True
    if changed:
        with tempfile.TemporaryDirectory() as scratch:
            directory = Path(scratch)
            for name in libraries(libs):
                with archive.open(f"libs/arm64-v8a/{name}") as src, (directory / name).open("wb") as dst:
                    shutil.copyfileobj(src, dst)
            check_native(directory)


INPUT_ERRORS = (OSError, ValueError, TypeError, KeyError, zipfile.BadZipFile,
                struct.error, zlib.error, subprocess.CalledProcessError)
