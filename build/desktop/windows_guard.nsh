!include "LogicLib.nsh"
!include "Win\COM.nsh"

; A portable build or another program may own this Startup filename.
; Match the same target and arguments as desktopLoginItem, without Resolve.
!macro CheckLoginShortcut LINK
  StrCpy $6 0
  System::Call 'kernel32::GetFileAttributesW(w "${LINK}")i.r0'
  IntOp $0 $0 & 0x410 ; Reject missing files, directories and reparse points.
  ${If} $0 = 0
    !insertmacro ComHlpr_CreateInProcInstance ${CLSID_ShellLink} ${IID_IShellLink} r0 ""
    ${If} $0 P<> 0
      ${IUnknown::QueryInterface} $0 '("${IID_IPersistFile}",.r1)'
      ${If} $1 P<> 0
        ${IPersistFile::Load} $1 '("${LINK}",${STGM_READ}).r2'
        ${IUnknown::Release} $1 ""
        ${If} $2 = 0
          ${IShellLink::GetPath} $0 '(.r3,${NSIS_MAX_STRLEN},0,4).r2'
          ${IShellLink::GetArguments} $0 '(.r4,${NSIS_MAX_STRLEN}).r5'
          ${If} $2 = 0
          ${AndIf} $5 = 0
          ${AndIf} $3 == "$INSTDIR\${PRODUCT_EXECUTABLE}"
          ${AndIf} $4 S== "--minimized"
            StrCpy $6 1
          ${EndIf}
        ${EndIf}
      ${EndIf}
      ${IUnknown::Release} $0 ""
    ${EndIf}
  ${EndIf}
!macroend

!macro InstallLoginShortcut LINK
  InitPluginsDir
  CreateShortcut "$PLUGINSDIR\startup.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}" "--minimized"
  System::Call 'kernel32::CopyFileW(w "$PLUGINSDIR\startup.lnk", w "${LINK}", i 1)i.r0'
  !insertmacro CheckLoginShortcut "${LINK}"
!macroend

!macro RemoveLoginShortcut LINK
  !insertmacro CheckLoginShortcut "${LINK}"
  ${If} $6 = 1
    Delete "${LINK}"
  ${EndIf}
!macroend

!macro CheckExecutable FILE
  StrCpy $2 "$INSTDIR\${FILE}"
  ; Exclusive GENERIC_WRITE with OPEN_EXISTING probes the actual image, without
  ; creating, truncating, or trying to stop unrelated system Node processes.
  System::Call 'kernel32::CreateFileW(w r2, i 0x40000000, i 0, p 0, i 3, i 0, p 0) p.r0 ?e'
  Pop $1
  ${If} $0 != -1
    System::Call 'kernel32::CloseHandle(p r0)'
  ${ElseIf} $1 != 2
  ${AndIf} $1 != 3
    ; Only a missing file or directory is normal on a fresh installation.
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(Busy)" /SD IDCANCEL IDRETRY check_executables
    SetErrorLevel 67
    Quit
  ${EndIf}
!macroend

!macro RequireClosed
  check_executables:
  !insertmacro CheckExecutable "${PRODUCT_EXECUTABLE}"
  !insertmacro CheckExecutable "data\node\node.exe"
!macroend
