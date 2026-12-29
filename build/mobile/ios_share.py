"""Package the share target next to either Wails host, with a separate App Group."""

import plistlib
from pathlib import Path

HERE = Path(__file__).resolve().parent
SOURCES = HERE.parents[1] / "app/ios/ShareExtension"

# The extension runs without the main app or its WebView.
STRINGS = {
    "en": ("Saved. Open DSH Go to review the share before sending.", "Could not save this share. Check the file types, sizes and access.", "Done"),
    "zh-Hans": ("已保存。请打开 DSH Go，预览并确认后再发送。", "无法保存本次分享，请检查文件类型、大小和访问权限。", "完成"),
    "es": ("Guardado. Abre DSH Go para revisarlo antes de enviar.", "No se pudo guardar. Comprueba los tipos de archivo, el tamaño y el acceso.", "Listo"),
    "ja": ("保存しました。DSH Go を開き、送信前に内容を確認してください。", "保存できません。ファイル形式、サイズとアクセス権を確認してください。", "完了"),
    "ko": ("저장했습니다. DSH Go를 열고 전송 전에 확인하세요.", "저장할 수 없습니다. 파일 유형, 크기 및 접근 권한을 확인하세요.", "완료"),
    "ru": ("Сохранено. Перед отправкой проверьте содержимое в DSH Go.", "Не удалось сохранить. Проверьте типы файлов, размер и доступ.", "Готово"),
}


def prepare(info, stage):
    group = "group." + info["CFBundleIdentifier"]
    info["DSHShareGroup"] = group
    path = stage / "share.entitlements"
    path.write_bytes(plistlib.dumps({"com.apple.security.application-groups": [group]}))
    return path


def package(run, sdk, sysroot, triple, bundle, info, entitlements):
    extension = bundle / "PlugIns/Share.appex"
    extension.mkdir(parents=True)
    original = plistlib.loads((SOURCES / "Info.plist").read_bytes())
    config = original["NSExtension"]
    activation = config["NSExtensionAttributes"]["NSExtensionActivationRule"]
    for key in ("NSExtensionActivationSupportsMovieWithMaxCount", "NSExtensionActivationSupportsAttachmentsWithMaxCount"):
        activation.pop(key)
    values = {key: info[key] for key in (
        "MinimumOSVersion", "CFBundleShortVersionString", "CFBundleVersion", "DSHShareGroup",
    )}
    values.update(CFBundleExecutable="Share", CFBundleIdentifier=info["CFBundleIdentifier"] + ".share",
                  CFBundlePackageType="XPC!", CFBundleName="Share", CFBundleDisplayName="DSH Go",
                  CFBundleDevelopmentRegion="en", CFBundleInfoDictionaryVersion="6.0",
                  UIDeviceFamily=[1, 2], NSExtension=config)
    (extension / "Info.plist").write_bytes(plistlib.dumps(values))
    for language, labels in STRINGS.items():
        resources = extension / (language + ".lproj")
        resources.mkdir()
        messages = dict(zip(("share.saved", "share.failed", "share.done"), labels, strict=True))
        (resources / "Localizable.strings").write_bytes(plistlib.dumps(messages, fmt=plistlib.FMT_BINARY))
    run("xcrun", "--sdk", sdk, "swiftc", "-sdk", sysroot, "-target", triple, "-swift-version", "5",
        "-O", "-parse-as-library", "-application-extension", "-D", "DSH_WAILS_SHARE",
        "-module-name", "DshGoShare", "-Xlinker", "-e", "-Xlinker", "_NSExtensionMain",
        "-framework", "UIKit", "-framework", "ImageIO", "-framework", "UniformTypeIdentifiers",
        SOURCES / "ShareInbox.swift", SOURCES / "ShareViewController.swift", HERE / "iosShare.swift",
        "-o", extension / "Share")
    if sdk == "iphonesimulator":
        run("codesign", "--force", "--sign", "-", "--entitlements", entitlements, extension)
