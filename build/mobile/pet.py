"""Install the opt-in background pet in both generated Android hosts."""

import shutil
import xml.etree.ElementTree as ET
from pathlib import Path

HERE = Path(__file__).parent
STRINGS = {
    "en": ("Floating pet", "Floating pet is on", "Tap to return to DSH Go. Hold the pet to ask a question or stop it.", "Stop"),
    "zh": ("悬浮桌宠", "悬浮桌宠已开启", "点按返回 DSH Go，长按桌宠可问一句或停用。", "关闭"),
    "ja": ("フローティングペット", "ペットを表示中", "タップで DSH Go に戻ります。長押しで質問や停止ができます。", "終了"),
    "ko": ("플로팅 펫", "플로팅 펫 켜짐", "탭하면 DSH Go로 돌아갑니다. 펫을 길게 누르면 질문하거나 종료할 수 있습니다.", "종료"),
    "es": ("Mascota flotante", "Mascota flotante activa", "Toca para volver a DSH Go. Mantén pulsada la mascota para preguntar o desactivarla.", "Cerrar"),
    "ru": ("Питомец поверх окон", "Питомец включён", "Нажмите, чтобы вернуться в DSH Go. Удерживайте питомца, чтобы задать вопрос или отключить его.", "Закрыть"),
}


# Same locale order as STRINGS. Keep errors local to the panel, never in notifications.
ASK = {
    "title": ("Ask a question", "问一句", "質問する", "질문하기", "Preguntar", "Задать вопрос"),
    "close": ("Close", "收起", "閉じる", "닫기", "Cerrar", "Закрыть"),
    "send": ("Send", "发送", "送信", "보내기", "Enviar", "Отправить"),
    "preview": ("A preview of this reply will briefly appear over other apps.",
                "本次回复的开头会在其他应用上方短暂显示。",
                "今回の返信の冒頭が、他のアプリの上に短時間表示されます。",
                "이번 답변의 첫 부분이 다른 앱 위에 잠시 표시됩니다.",
                "El inicio de esta respuesta se mostrará brevemente sobre otras aplicaciones.",
                "Начало этого ответа ненадолго появится поверх других приложений."),
    "open_reply": ("Open full conversation", "打开完整对话", "会話全体を開く", "전체 대화 열기",
                   "Abrir la conversación completa", "Открыть весь диалог"),
    "home": ("Open app", "返回应用", "アプリに戻る", "앱으로 돌아가기", "Abrir la app", "В приложение"),
    "review": ("Review in app", "回应用确认", "アプリで確認", "앱에서 확인", "Revisar en la app", "Проверить в приложении"),
    "computers": ("Switch to a saved computer", "切换到已保存的电脑", "保存済みの PC に切り替える",
                  "저장된 컴퓨터로 전환", "Cambiar a un equipo guardado", "Выбрать сохранённый компьютер"),
    "back_to_ask": ("Back to question", "返回提问", "質問に戻る", "질문으로 돌아가기", "Volver a la pregunta", "К вопросу"),
    "choose_computer": ("Select a computer ID, then confirm in the app.", "选择电脑标识后，回到应用确认切换。",
                        "PC の ID を選び、アプリで切り替えを確認してください。", "컴퓨터 ID를 선택한 후 앱에서 전환을 확인하세요.",
                        "Elige un ID de equipo y confirma en la app.", "Выберите ID компьютера и подтвердите в приложении."),
    "no_computers": ("No other saved computers.", "没有其他已保存的电脑。", "ほかに保存済みの PC はありません。",
                     "다른 저장된 컴퓨터가 없습니다.", "No hay otros equipos guardados.", "Других сохранённых компьютеров нет."),
    "stop": ("Stop pet", "停用桌宠", "ペットを停止", "펫 끄기", "Desactivar mascota", "Отключить питомца"),
    "current": ("Current chat", "当前对话", "現在の会話", "현재 대화", "Chat actual", "Текущий чат"),
    "new": ("New chat", "新对话", "新しい会話", "새 대화", "Nuevo chat", "Новый чат"),
    "reject": ("Reject", "拒绝", "拒否", "거부", "Rechazar", "Отклонить"),
    "once": ("Allow once", "仅允许这一次", "今回のみ許可", "이번만 허용", "Permitir una vez", "Разрешить один раз"),
    "loading": ("Checking chat…", "正在核对对话…", "会話を確認中…", "대화 확인 중…", "Comprobando el chat…", "Проверяем чат…"),
    "pending": ("A request needs your attention in the app.", "此对话有待处理请求，请返回应用确认。", "未処理のリクエストがあります。アプリで確認してください。",
                "대기 중인 요청이 있습니다. 앱에서 확인하세요.", "Hay una solicitud pendiente. Revísala en la app.", "Есть запрос, который нужно проверить в приложении."),
    "wait": ("Sending…", "正在发送…", "送信中…", "보내는 중…", "Enviando…", "Отправка…"),
    "offline": ("Host offline. Connect in the app.", "主机未连接，请返回应用连接。", "ホストに未接続です。アプリで接続してください。",
                "호스트가 오프라인입니다. 앱에서 연결하세요.", "Sin conexión al host. Conéctate desde la app.", "Хост недоступен. Подключитесь в приложении."),
    "stale": ("The chat or request changed. Select the chat again.", "对话或请求已变化，请重新选择对话。", "会話かリクエストが変わりました。会話を選び直してください。",
              "대화나 요청이 변경되었습니다. 대화를 다시 선택하세요.", "El chat o la solicitud han cambiado. Vuelve a elegir el chat.", "Чат или запрос изменился. Выберите чат заново."),
    "busy": ("Chat busy. Try again later.", "对话正忙，请稍后重试。", "会話は処理中です。しばらくしてからもう一度お試しください。",
             "대화가 진행 중입니다. 잠시 후 다시 시도하세요.", "El chat está ocupado. Inténtalo más tarde.", "Чат занят. Повторите попытку позже."),
    "invalid": ("Check this request in the app.", "请返回应用核对请求。", "アプリでリクエストを確認してください。",
                "앱에서 요청을 확인하세요.", "Comprueba la solicitud en la app.", "Проверьте запрос в приложении."),
    "failed": ("Could not confirm. Check the app before retrying.", "未能确认结果，请返回应用核对后再试。", "結果を確認できません。アプリで確認してから再試行してください。",
               "결과를 확인하지 못했습니다. 앱에서 확인 후 다시 시도하세요.", "No se pudo confirmar. Revisa la app antes de reintentar.", "Результат неизвестен. Перед повтором проверьте его в приложении."),
}


def install(source, root, app, android):
    for permission in ("SYSTEM_ALERT_WINDOW", "FOREGROUND_SERVICE", "FOREGROUND_SERVICE_SPECIAL_USE"):
        ET.SubElement(root, "uses-permission", {android + "name": "android.permission." + permission})
    service = ET.SubElement(app, "service", {
        android + "name": ".PetOverlayService", android + "exported": "false",
        android + "foregroundServiceType": "specialUse",
    })
    ET.SubElement(service, "property", {
        android + "name": "android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE",
        android + "value": "Show the user-selected animated pet and its task activity over other apps until dismissed",
    })
    for name in ("PetOverlay.java", "PetOverlayService.java", "PetOverlayPolicy.java", "PetSprite.java",
                 "PetAsk.java", "PetAskButton.java", "PetAskPolicy.java", "PetComputerPicker.java",
                 "PetReplyBubble.java", "PetReplyPolicy.java"):
        shutil.copyfile(HERE / name, source / "java/com/wails/app" / name)
    for index, (lang, values) in enumerate(STRINGS.items()):
        labels = ET.Element("resources")
        for key, value in zip(("channel", "title", "hint", "stop"), values):
            ET.SubElement(labels, "string", name="pet_overlay_" + key).text = value
        for key, translations in ASK.items():
            ET.SubElement(labels, "string", name="pet_ask_" + key).text = translations[index]
        folder = source / "res" / ("values" if lang == "en" else "values-" + lang)
        folder.mkdir(exist_ok=True)
        ET.ElementTree(labels).write(folder / "pet_overlay.xml", encoding="utf-8", xml_declaration=True)
