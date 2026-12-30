"""Build the Go/Wails shared library and the ArkWeb N-API adapter."""

import argparse
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
OUT = ROOT / "bin/.ohos"
# Wails' server tag alone still links the Linux WebKit asset server through cgo.
TAGS = "production,server,purego,ohos"
PACKAGE = "./build/ohos/bridge"
GO_LIB = "libdsh_binding.so"
ADDON = "libdsh_ark.so"


def binding(stage, env):
    subprocess.run(["go", "build", "-buildmode=c-shared", "-buildvcs=false", "-trimpath", "-tags", TAGS,
                    "-ldflags", f"-s -w -extldflags=-Wl,-soname,{GO_LIB}", "-o", stage / GO_LIB, PACKAGE],
                   cwd=ROOT, check=True, env={**env, "CGO_ENABLED": "1"})


def addon(compiler, stage, output, flags):
    subprocess.run([compiler, "-std=c++17", "-O2", "-fPIC", "-shared", "-Wall", "-Wextra",
                    "-I", stage, HERE / "addon.cpp", "-L", stage, "-ldsh_binding", *flags, "-o", stage / output],
                   cwd=ROOT, check=True)


def check():
    if sys.platform != "linux":
        raise SystemExit("The N-API host checks require Linux.")
    headers = Path(os.getenv("NODE_INCLUDE_DIR") or Path(shutil.which("node")).resolve().parents[1] / "include/node")
    if not (headers / "node_api.h").is_file():
        raise SystemExit("Set NODE_INCLUDE_DIR to the directory containing node_api.h for the installed Node.")
    stage = OUT / "test"
    stage.mkdir(parents=True, exist_ok=True)
    binding(stage, os.environ)
    addon("c++", stage, "dsh_ark.node", ["-Werror", "-DDSH_NODE_TEST", "-I", headers, "-Wl,-rpath,$ORIGIN"])
    env = {**os.environ, "DSH_ARK_TEST_MODULE": str(stage / "dsh_ark.node")}
    subprocess.run(["go", "test", "-buildvcs=false", "-count=1", "-v", "-tags", TAGS, PACKAGE],
                   cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "document.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "share.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "export.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "import.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "record.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "voice.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "widget.test.mjs"], cwd=ROOT, check=True, env=env)
    subprocess.run(["node", HERE / "engine.test.mjs"], cwd=ROOT, check=True, env=env)


def native_sdk():
    if home := os.getenv("OHOS_NDK_HOME"):
        native = Path(home)
    elif home := os.getenv("DEVECO_SDK_HOME"):
        native = Path(home) / "default/openharmony/native"
    elif home := os.getenv("OHOS_SDK"):
        native = Path(home) / "native"
    elif home := os.getenv("OHOS_BASE_SDK_HOME"):
        native = Path(home) / "26.0.0/native"
    else:
        raise SystemExit("Set DEVECO_SDK_HOME or OHOS_BASE_SDK_HOME (with 26.0.0/native).")
    if not (native / "llvm/bin/clang").is_file() or not (native / "sysroot").is_dir():
        raise SystemExit(f"Missing OHOS LLVM or sysroot in {native}")
    return native.resolve()


def verify(stage, sdk):
    # A Linux arm64/glibc build has the right ELF machine but cannot run in a HAP.
    platform = sdk / "sysroot/usr/lib/aarch64-linux-ohos"
    for lib in (GO_LIB, ADDON):
        elf = subprocess.check_output([sdk / "llvm/bin/llvm-readelf", "-h", "-d", "-V", stage / lib], text=True)
        if "AArch64" not in elf or "GLIBC_" in elf or "RPATH" in elf or "RUNPATH" in elf:
            raise SystemExit(f"{lib}: expected a relocatable OHOS arm64 library")
        deps = set(re.findall(r"\(NEEDED\).*?\[(.*?)\]", elf))
        if lib == ADDON and not {GO_LIB, "libace_napi.z.so"} <= deps:
            raise SystemExit("Missing native binding or Ark N-API dependency")
        for name in deps - {GO_LIB}:
            if not (platform / name).is_file():
                raise SystemExit(f"{lib} requires a library outside the SDK: {name}")


def native():
    sdk = native_sdk()
    tools = sdk / "llvm/bin"
    target = ["--target=aarch64-linux-ohos", f"--sysroot={sdk / 'sysroot'}", "-D__MUSL__=1"]
    dest = OUT / "libs/arm64-v8a"
    dest.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=OUT) as temp:
        stage = Path(temp)
        # The Go toolchain has no separate OHOS port. Only the Linux kernel
        # ABI is selected here. All libc headers and linkage come from the NDK.
        binding(stage, {**os.environ, "GOOS": "linux", "GOARCH": "arm64",
                        "CC": shlex.join([str(tools / "clang"), *target])})
        addon(tools / "clang++", stage, ADDON,
              [*target, "-static-libstdc++", "-lace_napi.z", f"-Wl,-z,defs,-soname,{ADDON}"])
        verify(stage, sdk)
        for name in (GO_LIB, ADDON):
            (stage / name).replace(dest / name)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("check", "native"))
    args = parser.parse_args()
    (check if args.target == "check" else native)()
