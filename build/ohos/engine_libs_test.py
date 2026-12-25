"""Wails consumes only the Node-side native inputs, never Dart AOT assets."""

from contextlib import ExitStack
import os
from pathlib import Path
import shutil
import struct
import tempfile
import unittest
from unittest import mock
import zipfile

if __package__:
    from . import engine_stage as engine
else:
    import engine_stage as engine


class EngineLibraries(unittest.TestCase):
    def setUp(self):
        self.stack = ExitStack()
        self.addCleanup(self.stack.close)
        self.root = Path(self.stack.enter_context(tempfile.TemporaryDirectory()))
        self.libs = self.root / "libs"
        self.libs.mkdir()

    def test_only_explicit_codec_and_shared_runtime_are_optional(self):
        for name in (*engine.LIBS, "libsqlite3.so", "libflutter.so", "libdsh_linux.so", "libother.so"):
            (self.libs / name).touch()
        self.assertEqual(engine.libraries(self.libs), engine.LIBS)
        (self.libs / engine.IMAGE).touch()
        self.assertEqual(engine.libraries(self.libs), (*engine.LIBS, engine.IMAGE))
        (self.libs / engine.SHARED).touch()
        self.assertEqual(engine.libraries(self.libs), (*engine.LIBS, engine.SHARED, engine.IMAGE))

    def test_image_requires_the_native_image_abi_and_node_isolation(self):
        (self.libs / engine.IMAGE).touch()
        headers = self.root / "headers"
        self.stack.enter_context(mock.patch.dict(os.environ, DSH_NODE_HEADERS=str(headers)))
        self.stack.enter_context(mock.patch.object(engine.build, "native_sdk", return_value=self.root))
        needed = ["libnode.so", "libimage_source.so", "libimage_packer.so", "libpixelmap.so",
                  "libnative_color_space_manager.so"]
        report = {"libraries": {engine.IMAGE: {"needed": needed}}}
        self.stack.enter_context(mock.patch.object(engine.hap_audit, "load_audit",
                                                   return_value=lambda *_: ([], report)))
        contract = self.stack.enter_context(mock.patch.object(engine.hap_audit, "load_contract"))
        contract.return_value.check_files.return_value = []
        image = self.stack.enter_context(mock.patch.object(engine, "load")).return_value
        image.ENTRIES = {"napi_register_module_v1", "node_api_module_get_api_version_v1"}
        image.exported.return_value = image.ENTRIES
        verify = self.stack.enter_context(mock.patch.object(engine.isolation, "verify"))
        engine.check_native(self.libs)
        image.elf.assert_called_once_with(self.root / "llvm/bin/llvm-readelf", self.libs / engine.IMAGE, engine.IMAGE)
        self.assertEqual([(call.args[-2].name, call.args[-1]) for call in verify.call_args_list],
                         [(engine.HOST, "ark"), *((name, "addon") for name in (*engine.ADDONS, engine.IMAGE))])
        image.exported.return_value = image.ENTRIES | {"unexpected"}
        with self.assertRaisesRegex(ValueError, "entry points"):
            engine.check_native(self.libs)
        image.exported.return_value = image.ENTRIES
        needed.remove("libpixelmap.so")
        with self.assertRaisesRegex(ValueError, "libpixelmap.so"):
            engine.check_native(self.libs)

    def test_packaged_codec_cannot_change_loaded_bytes(self):
        # The packager can strip section metadata but the PT_LOAD bytes must be identical.
        data = bytearray(128)
        struct.pack_into("<Q", data, 32, 64)
        struct.pack_into("<HH", data, 54, 56, 1)
        struct.pack_into("<IIQQQQQQ", data, 64, 1, 0, 0, 0, 0, len(data), len(data), 0)
        for name in (*engine.LIBS, engine.IMAGE):
            (self.libs / name).write_bytes(data)
        self.stack.enter_context(mock.patch.dict(os.environ, DSH_OHOS_RUNTIME=str(self.root / "fixture")))
        self.stack.enter_context(mock.patch.object(engine.runtime, "audit_runtime", return_value=({}, [])))
        with zipfile.ZipFile(self.root / "test.hap", "w") as archive:
            for name in engine.libraries(self.libs):
                content = data.copy()
                if name == engine.IMAGE:
                    content[-1] = 1
                archive.writestr("libs/arm64-v8a/" + name, content)
            with self.assertRaisesRegex(ValueError, engine.IMAGE):
                engine.verify(archive, self.libs)

    @unittest.skipUnless(os.getenv("DSH_OHOS_NATIVE_LIBS") and os.getenv("DSH_NODE_HEADERS"),
                         "requires the OHOS SDK, original Node headers and native libraries")
    def test_real_sdk_accepts_the_codec_and_rejects_a_renamed_addon(self):
        native = engine.required("DSH_OHOS_NATIVE_LIBS")
        if not (native / engine.IMAGE).is_file():
            self.skipTest("optional image codec not supplied")
        for name in engine.libraries(native):
            shutil.copyfile(native / name, self.libs / name)
        self.assertFalse((self.libs / "libsqlite3.so").exists())
        engine.check_native(self.libs)
        shutil.copyfile(self.libs / "libdsh_flock.so", self.libs / engine.IMAGE)
        with self.assertRaisesRegex(ValueError, "SONAME"):
            engine.check_native(self.libs)
        (self.libs / engine.IMAGE).unlink()
        engine.check_native(self.libs)


if __name__ == "__main__":
    unittest.main()
