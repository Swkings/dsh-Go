!include "LogicLib.nsh"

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
