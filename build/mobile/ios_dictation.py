"""Package Wails camera prompts and Runner's voice permissions together."""

from pathlib import Path
import plistlib
import re

RUNNER = Path(__file__).resolve().parents[2] / "app/ios/Runner"
VOICE_KEYS = ("NSMicrophoneUsageDescription", "NSSpeechRecognitionUsageDescription")
CAMERA = "NSCameraUsageDescription"
KEYS = (CAMERA, *VOICE_KEYS)

# WKWebView can first request camera access from either pairing or a chat draft.
CAMERA_USAGE = {
    "en": ("Photos of pairing codes stay on this device for scanning. "
           "Chat photos go into your draft and are sent only with your message."),
    "zh-Hans": "配对码照片只在本机识别，不会上传。聊天照片先加入草稿，发送消息时才会作为附件发出。",
    "es": ("Las fotos de los códigos de vinculación se leen solo en este dispositivo y no se suben. "
           "Las fotos del chat se añaden al borrador y se envían con el mensaje."),
    "ja": ("ペアリングコードの写真はこの端末内だけで読み取り、アップロードしません。"
           "チャットの写真は下書きに追加され、メッセージの送信時に添付されます。"),
    "ko": ("페어링 코드 사진은 이 기기에서만 인식하며 업로드하지 않습니다. "
           "채팅 사진은 초안에 추가되며 메시지를 보낼 때만 첨부됩니다."),
    "ru": ("Фото кодов сопряжения обрабатываются только на этом устройстве. "
           "Фото для чата добавляются в черновик и отправляются только вместе с сообщением."),
}


def install(info):
    original = plistlib.loads((RUNNER / "Info.plist").read_bytes())
    info.update({key: original[key] for key in VOICE_KEYS})
    info[CAMERA] = CAMERA_USAGE["en"]
    modes = info.setdefault("UIBackgroundModes", [])
    if "audio" not in modes:
        modes.append("audio")


def package(bundle, shortcut_titles=()):
    for lang, camera in CAMERA_USAGE.items():
        source = RUNNER / (lang + ".lproj") / "InfoPlist.strings"
        messages = dict(re.findall(r'^"([^"]+)" = "([^"]*)";$', source.read_text(encoding="utf-8"), re.M))
        selected = {key: messages[key] for key in (*VOICE_KEYS, *shortcut_titles)}
        selected[CAMERA] = camera
        target = bundle / (lang + ".lproj")
        target.mkdir(exist_ok=True)
        (target / source.name).write_bytes(plistlib.dumps(selected, fmt=plistlib.FMT_BINARY))
