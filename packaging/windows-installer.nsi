!ifndef VERSION
  !error "VERSION is required"
!endif
!ifndef ARCH
  !error "ARCH is required"
!endif
!ifndef SOURCE
  !error "SOURCE is required"
!endif
!ifndef ICON
  !error "ICON is required"
!endif
!ifndef OUTPUT
  !error "OUTPUT is required"
!endif

Unicode True
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"

; The app was Chronicle Sidekick until 0.25.0. The registry keys, the Run value and the executable's name keep the
; old spelling: a setup run over an older install finds its folder (InstallDirRegKey) and replaces its entry in
; Apps instead of adding a second one, and the in-app updater of older versions keeps finding
; chronicle-sidekick-*.exe among the release assets. A fresh install goes to Programs\CR Sidekick.
!define PRODUCT_NAME "CR Sidekick"
!define PRODUCT_PUBLISHER "Chain Reaction"
!define PRODUCT_WEB_SITE "https://cr.danpiel.net"
!define PRODUCT_REG_KEY "Software\Chronicle Sidekick"
!define PRODUCT_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Chronicle Sidekick"
!define PRODUCT_MENU "$SMPROGRAMS\CR Sidekick"
!define OLD_MENU "$SMPROGRAMS\Chronicle Sidekick"
!define PRODUCT_RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define PRODUCT_RUN_VALUE "com.chronicle.uploader"

Name "${PRODUCT_NAME} ${VERSION}"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\CR Sidekick"
InstallDirRegKey HKCU "${PRODUCT_REG_KEY}" "InstallDir"
BrandingText "${PRODUCT_NAME}"

!define MUI_ABORTWARNING
!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\chronicle-sidekick.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Start CR Sidekick"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "CR Sidekick" SectionMain
  SectionIn RO
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File /oname=chronicle-sidekick.exe "${SOURCE}"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; The Start menu entries of an install from before the rename.
  Delete "${OLD_MENU}\Chronicle Sidekick.lnk"
  Delete "${OLD_MENU}\Uninstall Chronicle Sidekick.lnk"
  RMDir "${OLD_MENU}"

  CreateDirectory "${PRODUCT_MENU}"
  CreateShortcut "${PRODUCT_MENU}\CR Sidekick.lnk" "$INSTDIR\chronicle-sidekick.exe"
  CreateShortcut "${PRODUCT_MENU}\Uninstall CR Sidekick.lnk" "$INSTDIR\Uninstall.exe"

  WriteRegStr HKCU "${PRODUCT_REG_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "DisplayName" "${PRODUCT_NAME}"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "Publisher" "${PRODUCT_PUBLISHER}"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "URLInfoAbout" "${PRODUCT_WEB_SITE}"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\chronicle-sidekick.exe"
  WriteRegStr HKCU "${PRODUCT_UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${PRODUCT_UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${PRODUCT_UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext current
  DeleteRegValue HKCU "${PRODUCT_RUN_KEY}" "${PRODUCT_RUN_VALUE}"
  DeleteRegKey HKCU "${PRODUCT_UNINSTALL_KEY}"
  DeleteRegKey HKCU "${PRODUCT_REG_KEY}"

  Delete "${PRODUCT_MENU}\CR Sidekick.lnk"
  Delete "${PRODUCT_MENU}\Uninstall CR Sidekick.lnk"
  RMDir "${PRODUCT_MENU}"
  Delete "${OLD_MENU}\Chronicle Sidekick.lnk"
  Delete "${OLD_MENU}\Uninstall Chronicle Sidekick.lnk"
  RMDir "${OLD_MENU}"

  Delete "$INSTDIR\chronicle-sidekick.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
