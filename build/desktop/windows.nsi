Unicode true
!define ARG_WAILS_AMD64_BINARY "${PAYLOAD}\dsh-go.exe"
!define WAILS_INSTALL_SCOPE "user"
!include "wails_tools.nsh"
!include "MUI2.nsh"

; Keep the Wails development build separate from the Flutter Inno installation.
!define LABEL "${INFO_PRODUCTNAME} (Wails)"
Name "${LABEL}"
OutFile "${PAYLOAD}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\DSH Go Wails"
ManifestDPIAware true
SetCompressor /SOLID lzma
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "ProductName" "${LABEL}"
VIAddVersionKey "FileDescription" "${LABEL} Setup"
VIAddVersionKey "FileVersion" "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright" "${INFO_COPYRIGHT}"

!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_NODESC
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "Korean"
!insertmacro MUI_LANGUAGE "Russian"
!include "windows_guard.nsh"

!macro Labels LANGUAGE SHORTCUT STARTUP MISSING BUSY
  LangString Shortcut ${LANGUAGE} "${SHORTCUT}"
  LangString Startup ${LANGUAGE} "${STARTUP}"
  LangString WebView ${LANGUAGE} "${MISSING}"
  LangString Busy ${LANGUAGE} "${BUSY}"
!macroend
!insertmacro Labels ${LANG_ENGLISH} "Desktop shortcut" "Start minimized at sign-in" "Install Microsoft Edge WebView2 Runtime before continuing." "Cannot replace or remove $2. Stop the Agent Host in This computer, then quit DSH Go and retry."
!insertmacro Labels ${LANG_SIMPCHINESE} "创建桌面快捷方式" "登录后最小化启动" "请先安装 Microsoft Edge WebView2 运行时。" "无法替换或删除 $2。请先在「这台电脑」停止 Agent 主机，再退出 DSH Go 并重试。"
!insertmacro Labels ${LANG_JAPANESE} "デスクトップにショートカットを作成" "ログイン時に最小化して起動" "先に Microsoft Edge WebView2 ランタイムをインストールしてください。" "$2 を置き換えたり削除したりできません。「この PC」で Agent ホストを停止し、DSH Go を終了してから再試行してください。"
!insertmacro Labels ${LANG_SPANISH} "Acceso directo en el escritorio" "Iniciar minimizado al iniciar sesión" "Instala Microsoft Edge WebView2 Runtime antes de continuar." "No se puede reemplazar ni eliminar $2. Detén el host de agentes en «Este equipo», cierra DSH Go y vuelve a intentarlo."
!insertmacro Labels ${LANG_KOREAN} "바탕 화면 바로 가기" "로그인 시 최소화하여 시작" "먼저 Microsoft Edge WebView2 런타임을 설치하세요." "$2 파일을 교체하거나 삭제할 수 없습니다. ‘이 컴퓨터’에서 에이전트 호스트를 중지하고 DSH Go를 종료한 다음 다시 시도하세요."
!insertmacro Labels ${LANG_RUSSIAN} "Ярлык на рабочем столе" "Запускать свёрнутым при входе" "Сначала установите Microsoft Edge WebView2 Runtime." "Не удалось заменить или удалить $2. Остановите хост агентов в разделе «Компьютер», выйдите из DSH Go и повторите попытку."

LangString StartupFailed ${LANG_ENGLISH} "Could not enable startup at sign-in. Check the Startup shortcut."
LangString StartupFailed ${LANG_SIMPCHINESE} "未能启用登录时自动启动，请检查启动文件夹中的快捷方式。"
LangString StartupFailed ${LANG_JAPANESE} "ログイン時の自動起動を有効にできませんでした。スタートアップ フォルダーのショートカットを確認してください。"
LangString StartupFailed ${LANG_SPANISH} "No se pudo activar el inicio automático. Compruebe el acceso directo en la carpeta Inicio."
LangString StartupFailed ${LANG_KOREAN} "로그인 시 자동 시작을 활성화할 수 없습니다. 시작프로그램 폴더의 바로 가기를 확인하세요."
LangString StartupFailed ${LANG_RUSSIAN} "Не удалось включить запуск при входе. Проверьте ярлык в папке «Автозагрузка»."

Function .onInit
  !insertmacro wails.checkArchitecture
  ; Offline setup never runs a downloaded bootstrapper.
  SetRegView 64
  !define WV "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
  ReadRegStr $0 HKLM "Software\WOW6432Node\${WV}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\${WV}" "pv"
    ${If} $0 == ""
    ${OrIf} $0 == "0.0.0.0"
      MessageBox MB_OK|MB_ICONSTOP "$(WebView)" /SD IDOK
      SetErrorLevel 66
      Abort
    ${EndIf}
  ${EndIf}
FunctionEnd

Section "${LABEL}"
  SectionIn RO
  !insertmacro RequireClosed
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File /r "${PAYLOAD}\*"
  CreateShortcut "$SMPROGRAMS\${LABEL}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  !insertmacro wails.writeUninstaller
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${LABEL}"
SectionEnd
Section "$(Shortcut)"
  CreateShortcut "$DESKTOP\${LABEL}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
SectionEnd
Section /o "$(Startup)"
  !insertmacro InstallLoginShortcut "$SMSTARTUP\${LABEL}.lnk"
  ${If} $6 != 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(StartupFailed)" /SD IDOK
  ${EndIf}
SectionEnd

Section "Uninstall"
  !insertmacro RequireClosed
  SetShellVarContext current
  !insertmacro RemoveLoginShortcut "$SMSTARTUP\${LABEL}.lnk"
  Delete "$DESKTOP\${LABEL}.lnk"
  Delete "$SMPROGRAMS\${LABEL}.lnk"
  ; Exact files only. Never recursively remove a user profile or a chosen directory.
  !include "remove.nsh"
  !insertmacro wails.deleteUninstaller
  RMDir "$INSTDIR"
SectionEnd
