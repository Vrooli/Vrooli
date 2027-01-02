; The builder can uninstall the current user's copy during a machine-wide
; install. Inspect both hives before it can elevate or replace anything.
Var ScopePrevious
Var ScopeProblem

!macro CheckInstallObject path attribute
  ; Require a directly owned directory and regular executables. A missing
  ; item returns INVALID_FILE_ATTRIBUTES, which fails both comparisons.
  StrCpy $0 "${path}"
  System::Call 'kernel32::GetFileAttributesW(w r0) i.r0'
  IntOp $0 $0 & 0x410
  ${If} $0 <> ${attribute}
    StrCpy $ScopeProblem "This app’s installation is incomplete or redirected. Ask an administrator to check the folder."
  ${EndIf}
!macroend

!macro ReadPrevious hive folder switch
  ReadRegStr ${folder} ${hive} "${INSTALL_REGISTRY_KEY}" InstallLocation
  ReadRegStr $0 ${hive} "${UNINSTALL_REGISTRY_KEY}" UninstallString
  !ifdef UNINSTALL_REGISTRY_KEY_2
    ${If} $0 == ""
      ReadRegStr $0 ${hive} "${UNINSTALL_REGISTRY_KEY_2}" UninstallString
    ${EndIf}
  !endif
  ${If} ${folder} != ""
  ${OrIf} $0 != ""
    ${If} ${folder} == ""
    ${OrIf} $0 != '"${folder}\${UNINSTALL_FILENAME}" /${switch}'
      StrCpy $ScopeProblem "Setup can’t verify the existing installation. Ask an administrator to check its folder and uninstall record."
    ${Else}
      GetFullPathName $0 "${folder}"
      ${If} $0 != ${folder}
        StrCpy $ScopeProblem "Windows could not confirm the registered app folder. Ask an administrator to review the installation."
      ${EndIf}
      System::Call 'shlwapi::PathIsRootW(w r0) i.r0'
      ${If} $0 != 0
        StrCpy $ScopeProblem "Choose an app folder. Setup cannot replace the contents of an entire drive."
      ${EndIf}
      !insertmacro CheckInstallObject "${folder}" 0x10
      !insertmacro CheckInstallObject "${folder}\${APP_EXECUTABLE_FILENAME}" 0
      !insertmacro CheckInstallObject "${folder}\${UNINSTALL_FILENAME}" 0
      ReadRegStr $ScopeInventory ${hive} "${INSTALL_REGISTRY_KEY}" DesktopFileList
      ReadRegStr $ScopeUninstaller ${hive} "${INSTALL_REGISTRY_KEY}" DesktopRemoval
    ${EndIf}
  ${EndIf}
!macroend

!ifdef BUILD_UNINSTALLER
  !define ScopePrefix "un."
!else
  !define ScopePrefix ""
!endif

!ifndef BUILD_UNINSTALLER
  !if /FileExists "${BUILD_RESOURCES_DIR}/installerRepair.nsh"
    !include "${BUILD_RESOURCES_DIR}/installerRepair.nsh"
    !define INSTALLER_REPAIR_AVAILABLE
    !include "${__FILEDIR__}/setup-repair.nsh"
  !endif
!endif
!include "${__FILEDIR__}/setup-inventory.nsh"

!macro customInit
  StrCpy $ScopePrevious ""
  Call ScopeCheck
  ${If} ${Silent}
    InitPluginsDir
    Call ScopeRequireSpace
  ${EndIf}
!macroend

!macro ScopePolicy
  !insertmacro ScopeInventoryPolicy
  !ifdef INSTALLER_REPAIR_AVAILABLE
    !insertmacro ScopeRepairPolicy
  !endif
  !ifndef BUILD_UNINSTALLER
  Function ScopeRequireSpace
    Call ScopeMeasure
    ${If} $SpaceError != ""
      ${IfNot} ${Silent}
        MessageBox MB_OK|MB_ICONSTOP "$SpaceError"
      ${EndIf}
      ${If} $DestinationProblem != ""
        SetErrorLevel 1638
      ${ElseIf} $SetupSize == ""
        SetErrorLevel 1603
      ${Else}
        SetErrorLevel 112
      ${EndIf}
      Quit
    ${EndIf}
  FunctionEnd

  !endif

  Function ${ScopePrefix}ScopeCheck
    Push $0
    !ifdef INSTALLER_REPAIR_AVAILABLE
    StrCpy $ScopeInitialReview 0
    ${If} $ScopePrevious == ""
      StrCpy $ScopeInitialReview 1
    ${EndIf}
    StrCpy $ScopeRepairExtra 0
    StrCpy $ScopeRepairNormalProblem ""
    !endif
    StrCpy $ScopeProblem ""
    !insertmacro ReadPrevious HKCU $perUserInstallationFolder currentuser
    !insertmacro ReadPrevious HKLM $perMachineInstallationFolder allusers
    Pop $0
    ClearErrors

    ${If} ${isForAllUsers}
    ${AndIf} ${isForCurrentUser}
      StrCpy $ScopeProblem "Choose one installation option. Setup cannot use both for the same app."
    ${ElseIf} $perUserInstallationFolder != ""
    ${AndIf} $perMachineInstallationFolder != ""
      StrCpy $ScopeProblem "Two installations found. Ask an administrator to review both copies before updating."
    ${ElseIf} $perUserInstallationFolder != ""
      ${If} $installMode != "CurrentUser"
      ${OrIf} ${isForAllUsers}
        StrCpy $ScopeProblem "This app is already installed just for you. Update that copy instead of installing for everyone."
      ${ElseIf} $INSTDIR != $perUserInstallationFolder
        StrCpy $ScopeProblem "Update the app in its existing folder. Setup cannot move a previous installation."
      ${EndIf}
    ${ElseIf} $perMachineInstallationFolder != ""
      ${If} $installMode != "all"
      ${OrIf} ${isForCurrentUser}
        StrCpy $ScopeProblem "This app is already installed for everyone on this PC. Ask an administrator to update that copy."
      ${ElseIf} $INSTDIR != $perMachineInstallationFolder
        StrCpy $ScopeProblem "Update the app in its existing folder. Setup cannot move a previous installation."
      ${EndIf}
    ; An uninstall command still needs review without a registered folder.
    ; Keep the incomplete-record error instead of treating it as absent.
    ${ElseIf} $ScopeProblem == ""
      !ifdef BUILD_UNINSTALLER
        StrCpy $ScopeProblem "No registered installation found. Review this app in Windows Settings."
      !else
        ${If} ${isUpdated}
          StrCpy $ScopeProblem "Setup could not find the previous installation to update."
        ${ElseIf} ${Silent}
          ; The native silent initializer recognizes /allusers. Reject other
          ; spellings if a conflicting mode would otherwise run without a page.
          ${If} ${isForAllUsers}
          ${AndIf} $installMode != "all"
            StrCpy $ScopeProblem "Use /allusers for a silent installation for everyone."
          ${ElseIf} ${isForCurrentUser}
          ${AndIf} $installMode != "CurrentUser"
            StrCpy $ScopeProblem "Use /currentuser for a silent installation just for you."
          ${EndIf}
        ${EndIf}
      !endif
    ${EndIf}

    ; The builder forwards the deletion flag to the previous uninstaller.
    ; Reject both the builder's switch and the raw option read by NSIS.
    Push $0
    Push $1
    ${GetParameters} $0
    ${GetOptions} $0 "--delete-app-data" $1
    ${IfNot} ${Errors}
    ${OrIf} ${isDeleteAppData}
      StrCpy $ScopeProblem "Setup and removal keep saved app data. Try again without the option to delete data."
    ${EndIf}
    Pop $1
    Pop $0
    ClearErrors

    ${If} $ScopePrevious == ""
      StrCpy $ScopePrevious "$perUserInstallationFolder|$perMachineInstallationFolder"
      !ifdef BUILD_UNINSTALLER
      ; un.onInit sets OUTDIR to the uninstaller's original folder before
      ; initMultiUser selects the registered target or accepts /D.
      ${If} $OUTDIR != $INSTDIR
        StrCpy $ScopeProblem "The folder does not match this installation. Open Windows Settings to review the installed app."
      ${EndIf}
      !else
      ; An interactive conflict has its own blocked, keyboard-accessible
      ; English review page. A command cannot bypass it with scope flags.
      ${If} $perMachineInstallationFolder != ""
      ${AndIf} $perUserInstallationFolder != ""
      ${AndIf} $LANGUAGE == 1033
      ${AndIfNot} ${Silent}
      ${AndIfNot} ${isUpdated}
      ${AndIfNot} ${isForCurrentUser}
      ${AndIfNot} ${isForAllUsers}
      ${AndIfNot} ${UAC_IsInnerInstance}
        Return
      ${EndIf}
      !endif
    ${ElseIf} $ScopePrevious != "$perUserInstallationFolder|$perMachineInstallationFolder"
      StrCpy $ScopeProblem "The installation changed while setup was open. Close setup and try again."
    ${EndIf}
    !ifdef INSTALLER_REPAIR_AVAILABLE
    StrCpy $ScopeRepairNormalProblem $ScopeProblem
    !endif
    ${If} $ScopeProblem == ""
    ${AndIf} $ScopePrevious != "|"
      Call ${ScopePrefix}ScopeCheckFiles
    ${EndIf}
    !ifdef INSTALLER_REPAIR_AVAILABLE
    ${If} $ScopeProblem != ""
    ${AndIf} $ScopeInitialReview == 1
    ${AndIf} $ScopeRepairNormalProblem == ""
      Call ScopeRepairOffer
    ${EndIf}
    !endif
    ${If} $ScopeProblem != ""
      ${IfNot} ${Silent}
        MessageBox MB_OK|MB_ICONSTOP "$ScopeProblem"
      ${EndIf}
      SetErrorLevel 1638
      Quit
    ${EndIf}
  FunctionEnd
!macroend
