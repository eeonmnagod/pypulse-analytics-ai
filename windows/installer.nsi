!include "MUI2.nsh"

!define APP_NAME "PyPulse Analytics AI"
!define EXE_NAME "DataAnalyticsAI.exe"
!define INSTALL_DIR "$LOCALAPPDATA\Programs\PyPulseAnalyticsAI"

Name "${APP_NAME}"
OutFile "..\dist\DataAnalyticsAI-Windows-Setup.exe"
InstallDir "${INSTALL_DIR}"
RequestExecutionLevel user
SetCompressor /SOLID lzma

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE_NAME}"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "Install"
  SetOutPath "$INSTDIR"
  SetOverwrite on
  File "staging\${EXE_NAME}"
  File /r "staging\engine"
  File /r "staging\runtime"
  SetOverwrite off
  File /r "staging\workspace"
  SetOverwrite on

  CreateDirectory "$INSTDIR\models"
  CreateDirectory "$INSTDIR\outputs"
  CreateDirectory "$INSTDIR\updates"

  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${EXE_NAME}"
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${EXE_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\Uninstall.lnk" "$INSTDIR\Uninstall.exe"

  WriteUninstaller "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Uninstall"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  RMDir /r "$SMPROGRAMS\${APP_NAME}"
  RMDir /r "$INSTDIR"
SectionEnd
