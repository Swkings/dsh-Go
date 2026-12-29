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
    "voice_open": ("Dictate in app", "回应用语音输入", "アプリで音声入力", "앱에서 음성 입력", "Dictar en la app", "Диктовать в приложении"),
    "voice_title": ("Dictate a pet draft", "桌宠语音草稿", "ペットの下書きに音声入力", "펫 초안 음성 입력",
                    "Dictar un borrador para la mascota", "Голосовой черновик для питомца"),
    "voice_busy": ("End the voice call before dictating.", "请先挂断语音通话，再使用语音输入。",
                   "音声通話を終了してから音声入力してください。", "음성 통화를 종료한 후 음성을 입력하세요.",
                   "Finaliza la llamada de voz antes de dictar.", "Перед диктовкой завершите голосовой вызов."),
    "voice_missing": ("On the phone, enable voice input and prepare the local SenseVoice model in speech settings.",
                      "请先在手机主机启用语音输入，并在语音设置中准备好本地 SenseVoice 模型。",
                      "スマートフォンのホストで音声入力を有効にし、音声設定でローカルの SenseVoice モデルを準備してください。",
                      "휴대폰 호스트에서 음성 입력을 켜고 음성 설정에서 로컬 SenseVoice 모델을 준비하세요.",
                      "Activa la entrada de voz en el teléfono y prepara el modelo local SenseVoice en los ajustes de voz.",
                      "Включите голосовой ввод на телефоне и подготовьте локальную модель SenseVoice в настройках речи."),
    "voice_hint": ("Only SenseVoice on this phone will process the recording after you confirm. Nothing is sent to chat.",
                   "确认后仅由这台手机上的 SenseVoice 识别录音。不会发送消息。",
                   "確認後、このスマートフォンの SenseVoice だけが録音を認識します。メッセージは送信されません。",
                   "확인하면 이 휴대폰의 SenseVoice에서만 녹음을 인식합니다. 메시지는 전송되지 않습니다.",
                   "Cuando confirmes, solo SenseVoice en este teléfono procesará la grabación. No se enviará ningún mensaje.",
                   "После подтверждения запись обработает только SenseVoice на этом телефоне. Сообщение не отправится."),
    "voice_grant": ("Allow microphone", "授权使用麦克风", "マイクの使用を許可", "마이크 권한 허용",
                    "Permitir el micrófono", "Разрешить доступ к микрофону"),
    "voice_permission": ("Allow microphone access in system settings, then try again.", "请在系统设置中允许使用麦克风后重试。",
                         "システム設定でマイクの使用を許可してから、もう一度お試しください。",
                         "시스템 설정에서 마이크 사용을 허용한 후 다시 시도하세요.",
                         "Permite el acceso al micrófono en los ajustes del sistema y vuelve a intentarlo.",
                         "Разрешите доступ к микрофону в настройках системы и повторите попытку."),
    "voice_start": ("Start recording", "开始录音", "録音を開始", "녹음 시작", "Iniciar grabación", "Начать запись"),
    "voice_listening": ("Recording…", "录音中…", "録音中…", "녹음 중…", "Grabando…", "Идёт запись…"),
    "voice_stop": ("Stop recording", "停止录音", "録音を停止", "녹음 중지", "Detener grabación", "Остановить запись"),
    "voice_confirm": ("Recording stopped. Transcribe it with SenseVoice on this phone?",
                      "录音已停止。是否交给这台手机上的 SenseVoice 识别？",
                      "録音を停止しました。このスマートフォンの SenseVoice で文字に変換しますか？",
                      "녹음을 중지했습니다. 이 휴대폰의 SenseVoice로 텍스트를 변환할까요?",
                      "Grabación detenida. ¿Transcribirla con SenseVoice en este teléfono?",
                      "Запись остановлена. Распознать речь с помощью SenseVoice на этом телефоне?"),
    "voice_recognize": ("Transcribe on phone", "确认在手机识别", "スマートフォンで文字に変換", "휴대폰에서 텍스트로 변환",
                        "Transcribir en el teléfono", "Распознать на телефоне"),
    "voice_review": ("Review before adding this text to your pet draft. It will appear over other apps next time you ask.",
                     "请核对识别结果。追加到桌宠草稿后，下次提问时会在其他应用上方显示。",
                     "内容を確認してください。ペットの下書きに追加すると、次の質問時に他のアプリの上に表示されます。",
                     "인식한 내용을 확인하세요. 펫 초안에 추가하면 다음 질문 시 다른 앱 위에 표시됩니다.",
                     "Revisa el texto. Si lo añades al borrador de la mascota, aparecerá sobre otras apps en la siguiente pregunta.",
                     "Проверьте текст. После добавления в черновик питомца он появится поверх других приложений при следующем вопросе."),
    "voice_append": ("Add to pet draft", "追加到桌宠草稿", "ペットの下書きに追加", "펫 초안에 추가",
                     "Añadir al borrador de la mascota", "Добавить в черновик питомца"),
    "voice_saved": ("Added to the draft. Hold the floating pet to review and send.", "已追加到草稿。长按悬浮桌宠可核对并发送。",
                    "下書きに追加しました。フローティングペットを長押しして内容を確認し、送信できます。",
                    "초안에 추가했습니다. 플로팅 펫을 길게 눌러 확인하고 전송하세요.",
                    "Texto añadido al borrador. Mantén pulsada la mascota flotante para revisarlo y enviarlo.",
                    "Текст добавлен в черновик. Нажмите и удерживайте питомца, чтобы проверить и отправить сообщение."),
    "voice_failed": ("Could not transcribe. Check the microphone and try again with a longer recording.",
                     "未能识别。请检查麦克风，尝试录长一些。",
                     "音声を認識できませんでした。マイクを確認し、もう少し長く録音してください。",
                     "음성을 인식하지 못했습니다. 마이크를 확인하고 더 길게 녹음해 보세요.",
                     "No se pudo transcribir. Comprueba el micrófono y prueba con una grabación más larga.",
                     "Не удалось распознать речь. Проверьте микрофон и попробуйте записать более длинную фразу."),
    "voice_length": ("The text does not fit. Your draft is unchanged.", "文字超出长度限制，已保留原草稿。",
                     "文字数の上限を超えました。元の下書きは変更されていません。", "글자 수 제한을 초과해 기존 초안을 유지했습니다.",
                     "El texto supera el límite. El borrador no ha cambiado.", "Текст слишком длинный. Черновик не изменён."),
    "voice_wait": ("Please wait…", "请稍候…", "お待ちください…", "잠시만 기다려 주세요…", "Un momento…", "Подождите…"),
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
                 "PetReplyBubble.java", "PetReplyPolicy.java", "PetSpeech.java", "PetSpeechClip.java"):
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
