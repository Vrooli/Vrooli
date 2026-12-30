; This optional policy accepts exactly one verified predecessor with the
; builder-created sidecar. The normal inventory must pass after recovery.
!define RepairIconFile "uninstallerIcon.ico"
Var ScopeInitialReview
Var ScopeRepairExtra
Var ScopeRepairIconHash
Var ScopeRepairIconBytes
Var ScopeRepairAdjusted
Var ScopeRepairListPin
Var ScopeRepairRemovalPin

Var ScopeRepairNormalProblem
Var ScopeRepairPresent
Var ScopeRepairFound
Var ScopeRepairSavedProblem
Var ScopeRepairSavedInventory
Var ScopeRepairSavedUninstaller
Var ScopeRepairPath
Var ScopeRepairParkedPath
Var ScopeRepairParked
Var ScopeRepairDisplayIcon
Var ScopeRepairDisplayIcon2
Var ScopeRepairList
Var ScopeRepairRemoval
Var ScopeRepairUndoOk
Var ScopeRepairCheckPath
Var ScopeRepairCheckHash
Var ScopeRepairCheckBytes

  !ifndef RepairVersion
    !error "installerRepair.nsh must define RepairVersion."
  !endif
  !ifndef RepairFileList
    !error "installerRepair.nsh must define RepairFileList."
  !endif
  !ifndef RepairRemoval
    !error "installerRepair.nsh must define RepairRemoval."
  !endif
  !ifndef RepairIcon
    !error "installerRepair.nsh must define RepairIcon."
  !endif
  !ifndef RepairIconBytes
    !error "installerRepair.nsh must define RepairIconBytes."
  !endif

!macro ScopeRepairValuePresent hive key name
  Push $0
  Push $1
  StrCpy $ScopeRepairFound 0
  StrCpy $0 0
  ${Do}
    ClearErrors
    EnumRegValue $1 ${hive} "${key}" $0
    ${If} ${Errors}
      ${ExitDo}
    ${EndIf}
    ${If} $1 == "${name}"
      StrCpy $ScopeRepairFound 1
      ${ExitDo}
    ${EndIf}
    IntOp $0 $0 + 1
  ${Loop}
  Pop $1
  Pop $0
!macroend

!macro ScopeRepairKeyHasValue hive key
  Push $0
  StrCpy $ScopeRepairFound 0
  ClearErrors
  EnumRegValue $0 ${hive} "${key}" 0
  ${IfNot} ${Errors}
    StrCpy $ScopeRepairFound 1
  ${EndIf}
  Pop $0
!macroend

!macro ScopeRepairPolicy
  Function ScopeRepairRegistryPrior
    Push $0
    StrCpy $ScopeRepairPresent 0
    StrCpy $0 "${RepairVersion}"
    ${If} $0 == ""
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "InstallLocation"
    ${If} $0 != $ScopeRepairPath
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairValuePresent HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairValuePresent HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayVersion"
    ${If} $0 != "${RepairVersion}"
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "UninstallString"
    ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser'
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "QuietUninstallString"
    ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser /S'
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayIcon"
    ${If} $0 != "$INSTDIR\${RepairIconFile}"
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairValuePresent HKCU "${UNINSTALL_REGISTRY_KEY}" "InstallLocation"
    ${If} $ScopeRepairFound == 1
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "InstallLocation"
      ${If} $0 != $ScopeRepairPath
        Goto done
      ${EndIf}
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    !insertmacro ScopeRepairKeyHasValue HKCU "${UNINSTALL_REGISTRY_KEY_2}"
    ${If} $ScopeRepairFound == 1
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayVersion"
      ${If} $0 != "${RepairVersion}"
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "UninstallString"
      ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser'
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "QuietUninstallString"
      ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser /S'
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayIcon"
      ${If} $0 != "$INSTDIR\${RepairIconFile}"
        Goto done
      ${EndIf}
      !insertmacro ScopeRepairValuePresent HKCU "${UNINSTALL_REGISTRY_KEY_2}" "InstallLocation"
      ${If} $ScopeRepairFound == 1
        ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "InstallLocation"
        ${If} $0 != $ScopeRepairPath
          Goto done
        ${EndIf}
      ${EndIf}
    ${EndIf}
    !endif
    !insertmacro ScopeRepairKeyHasValue HKLM "${INSTALL_REGISTRY_KEY}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairKeyHasValue HKLM "${UNINSTALL_REGISTRY_KEY}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    !insertmacro ScopeRepairKeyHasValue HKLM "${UNINSTALL_REGISTRY_KEY_2}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !endif
    StrCpy $ScopeRepairPresent 1
    done:
    ClearErrors
  FunctionEnd

  Function ScopeRepairPathOk
    Push $0
    Push $1
    Push $2
    StrCpy $ScopeRepairPresent 0
    StrCpy $0 "$LOCALAPPDATA"
    System::Call 'shlwapi::PathIsRootW(w r0) i.r1'
    ${If} $1 != 0
      Goto done
    ${EndIf}
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1'
    ${If} $1 == -1
      Goto done
    ${EndIf}
    IntOp $1 $1 & 0x410
    ${If} $1 <> 0x10
      Goto done
    ${EndIf}
    StrCpy $0 "$LOCALAPPDATA\Programs"
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1'
    ${If} $1 == -1
      Goto done
    ${EndIf}
    IntOp $1 $1 & 0x410
    ${If} $1 <> 0x10
      Goto done
    ${EndIf}
    StrCpy $0 "$INSTDIR"
    System::Call 'shlwapi::PathIsRootW(w r0) i.r1'
    ${If} $1 != 0
      Goto done
    ${EndIf}
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1'
    ${If} $1 == -1
      Goto done
    ${EndIf}
    IntOp $1 $1 & 0x410
    ${If} $1 <> 0x10
      Goto done
    ${EndIf}
    StrCpy $0 "$ScopeRepairParkedPath"
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1 ?e'
    Pop $2
    ${If} $1 != -1
      Goto done
    ${EndIf}
    ${If} $2 != 2
    ${AndIf} $2 != 3
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    done:
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd

  ; $ScopeRepairPresent is 1 only for a verified non-elevated process.
  Function ScopeRepairTokenOk
    Push $0
    Push $1
    Push $2
    Push $3
    Push $4
    StrCpy $ScopeRepairPresent 0
    System::Call 'kernel32::GetCurrentProcess() p.r0'
    System::Call 'advapi32::OpenProcessToken(p r0, i 0x0008, *p .r1) i.r2'
    ${If} $2 == 0
      Goto done
    ${EndIf}
    System::Alloc 4
    Pop $3
    System::Alloc 4
    Pop $4
    ${If} $3 == 0
    ${OrIf} $4 == 0
      System::Call 'kernel32::CloseHandle(p r1)'
      ${If} $3 != 0
        System::Free $3
      ${EndIf}
      ${If} $4 != 0
        System::Free $4
      ${EndIf}
      Goto done
    ${EndIf}
    StrCpy $2 0
    System::Call 'advapi32::GetTokenInformation(p r1, i 20, p r3, i 4, p r4) i.r2'
    System::Call 'kernel32::CloseHandle(p r1)'
    ${If} $2 == 0
      System::Free $4
      System::Free $3
      Goto done
    ${EndIf}
    StrCpy $0 0
    System::Call '*$3(i.r0)'
    System::Free $4
    System::Free $3
    ${If} $0 != 0
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    done:
    Pop $4
    Pop $3
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd

  Function ScopeRepairConditions
    Push $0
    StrCpy $ScopeRepairPresent 0
    StrCpy $0 "${RepairVersion}"
    ${If} $0 == ""
    ${OrIf} $ScopeRepairNormalProblem != ""
    ${OrIf} $ScopeInitialReview != 1
    ${OrIf} ${Silent}
    ${OrIf} $LANGUAGE != 1033
    ${OrIf} ${isUpdated}
    ${OrIf} ${isForCurrentUser}
    ${OrIf} ${isForAllUsers}
    ${OrIf} ${UAC_IsInnerInstance}
    ${OrIf} $installMode != "CurrentUser"
    ${OrIf} $perMachineInstallationFolder != ""
    ${OrIf} $perUserInstallationFolder == ""
    ${OrIf} $ScopePrevious != "$perUserInstallationFolder|"
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPath "$LOCALAPPDATA\Programs\${PRODUCT_FILENAME}"
    StrCpy $ScopeRepairParkedPath "$LOCALAPPDATA\Programs\${PRODUCT_FILENAME}.${RepairIconFile}"
    ${If} $LOCALAPPDATA == ""
    ${OrIf} $INSTDIR != $ScopeRepairPath
    ${OrIf} $perUserInstallationFolder != $ScopeRepairPath
      Goto done
    ${EndIf}
    Call ScopeRepairPathOk
    ${If} $ScopeRepairPresent != 1
      Goto done
    ${EndIf}
    Call ScopeRepairTokenOk
    ${If} $ScopeRepairPresent != 1
      Goto done
    ${EndIf}
    Call ScopeRepairRegistryPrior
    ${If} $ScopeRepairPresent != 1
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    done:
    Pop $0
  FunctionEnd

  Function ScopeRepairPreflight
    StrCpy $ScopeRepairPresent 0
    StrCpy $ScopeRepairSavedProblem $ScopeProblem
    StrCpy $ScopeRepairSavedInventory $ScopeInventory
    StrCpy $ScopeRepairSavedUninstaller $ScopeUninstaller
    Call ScopeRepairConditions
    ${If} $ScopeRepairPresent != 1
      Goto restore
    ${EndIf}
    StrCpy $ScopeInventory "${RepairFileList}"
    StrCpy $ScopeUninstaller "${RepairRemoval}"
    StrCpy $ScopeRepairListPin "${RepairFileList}"
    StrCpy $ScopeRepairRemovalPin "${RepairRemoval}"
    StrCpy $ScopeRepairIconHash "${RepairIcon}"
    StrCpy $ScopeRepairIconBytes "${RepairIconBytes}"
    StrCpy $ScopeRepairExtra 1
    StrCpy $ScopeProblem ""
    Call ScopeCheckFiles
    StrCpy $ScopeRepairExtra 0
    ${If} $ScopeProblem != ""
      Goto restore
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    Goto done
    restore:
    StrCpy $ScopeRepairExtra 0
    StrCpy $ScopeProblem $ScopeRepairSavedProblem
    StrCpy $ScopeInventory $ScopeRepairSavedInventory
    StrCpy $ScopeUninstaller $ScopeRepairSavedUninstaller
    StrCpy $ScopeRepairListPin ""
    StrCpy $ScopeRepairRemovalPin ""
    StrCpy $ScopeRepairIconHash ""
    StrCpy $ScopeRepairIconBytes ""
    StrCpy $ScopeRepairPresent 0
    done:
    ClearErrors
  FunctionEnd

  Function ScopeRepairExactFile
    Push $0
    Push $1
    Push $2
    StrCpy $ScopeRepairPresent 0
    StrCpy $0 "$ScopeRepairCheckPath"
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1'
    ${If} $1 == -1
      Goto done
    ${EndIf}
    IntOp $1 $1 & 0x410
    ${If} $1 != 0
      Goto done
    ${EndIf}
    ClearErrors
    FileOpen $1 "$ScopeRepairCheckPath" r
    ${If} ${Errors}
      Goto done
    ${EndIf}
    System::Call 'kernel32::GetFileSizeEx(p r1, *l .r2) i.r0'
    FileClose $1
    ${If} $0 == 0
      Goto done
    ${EndIf}
    ${If} $2 != $ScopeRepairCheckBytes
      Goto done
    ${EndIf}
    ${StdUtils.HashFile} $0 "SHA2-256" "$ScopeRepairCheckPath"
    ${If} $0 != $ScopeRepairCheckHash
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    done:
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd

  Function ScopeRepairVerifyFiles
    Push $0
    Push $1
    Push $2
    StrCpy $ScopeRepairPresent 0
    StrCpy $0 "$INSTDIR\${RepairIconFile}"
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1 ?e'
    Pop $2
    ${If} $1 != -1
      Goto done
    ${EndIf}
    ${If} $2 != 2
    ${AndIf} $2 != 3
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairCheckPath "$ScopeRepairParkedPath"
    StrCpy $ScopeRepairCheckHash "${RepairIcon}"
    StrCpy $ScopeRepairCheckBytes "${RepairIconBytes}"
    Call ScopeRepairExactFile
    ${If} $ScopeRepairPresent != 1
      Goto done
    ${EndIf}
    ; The icon check succeeded. The rest of the tree must pass independently.
    StrCpy $ScopeRepairPresent 0
    StrCpy $ScopeInventory "${RepairFileList}"
    StrCpy $ScopeUninstaller "${RepairRemoval}"
    StrCpy $ScopeRepairListPin "${RepairFileList}"
    StrCpy $ScopeRepairRemovalPin "${RepairRemoval}"
    StrCpy $ScopeRepairExtra 0
    StrCpy $ScopeProblem ""
    Call ScopeCheckFiles
    ${If} $ScopeProblem != ""
      Goto done
    ${EndIf}
    StrCpy $ScopeRepairPresent 1
    done:
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd

  Function ScopeRepairRegistryRestored
    Push $0
    Push $1
    StrCpy $ScopeRepairPresent 0
    StrCpy $1 "$INSTDIR\${APP_EXECUTABLE_FILENAME},0"
    ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "InstallLocation"
    ${If} $0 != $ScopeRepairPath
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList"
    ${If} $0 != "${RepairFileList}"
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval"
    ${If} $0 != "${RepairRemoval}"
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayVersion"
    ${If} $0 != "${RepairVersion}"
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "UninstallString"
    ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser'
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "QuietUninstallString"
    ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser /S'
      Goto done
    ${EndIf}
    ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayIcon"
    ${If} $0 != $1
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairValuePresent HKCU "${UNINSTALL_REGISTRY_KEY}" "InstallLocation"
    ${If} $ScopeRepairFound == 1
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "InstallLocation"
      ${If} $0 != $ScopeRepairPath
        Goto done
      ${EndIf}
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    !insertmacro ScopeRepairKeyHasValue HKCU "${UNINSTALL_REGISTRY_KEY_2}"
    ${If} $ScopeRepairFound == 1
      ${If} $ScopeRepairDisplayIcon2 != 1
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayVersion"
      ${If} $0 != "${RepairVersion}"
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "UninstallString"
      ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser'
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "QuietUninstallString"
      ${If} $0 != '"$INSTDIR\${UNINSTALL_FILENAME}" /currentuser /S'
        Goto done
      ${EndIf}
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayIcon"
      ${If} $0 != $1
        Goto done
      ${EndIf}
      !insertmacro ScopeRepairValuePresent HKCU "${UNINSTALL_REGISTRY_KEY_2}" "InstallLocation"
      ${If} $ScopeRepairFound == 1
        ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "InstallLocation"
        ${If} $0 != $ScopeRepairPath
          Goto done
        ${EndIf}
      ${EndIf}
    ${ElseIf} $ScopeRepairDisplayIcon2 == 1
      Goto done
    ${EndIf}
    !endif
    !insertmacro ScopeRepairKeyHasValue HKLM "${INSTALL_REGISTRY_KEY}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !insertmacro ScopeRepairKeyHasValue HKLM "${UNINSTALL_REGISTRY_KEY}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    !insertmacro ScopeRepairKeyHasValue HKLM "${UNINSTALL_REGISTRY_KEY_2}"
    ${If} $ScopeRepairFound == 1
      Goto done
    ${EndIf}
    !endif
    StrCpy $ScopeRepairPresent 1
    done:
    ClearErrors
    Pop $1
    Pop $0
  FunctionEnd

  Function ScopeRepairUndo
    Push $0
    Push $1
    Push $2
    StrCpy $ScopeRepairUndoOk 1
    ${If} $ScopeRepairRemoval == 1
      ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval"
      ${If} $0 == "${RepairRemoval}"
        ClearErrors
        DeleteRegValue HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval"
        ${If} ${Errors}
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${ElseIf} $0 == ""
        !insertmacro ScopeRepairValuePresent HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval"
        ${If} $ScopeRepairFound == 1
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${Else}
        StrCpy $ScopeRepairUndoOk 0
      ${EndIf}
      StrCpy $ScopeRepairRemoval 0
    ${EndIf}
    ${If} $ScopeRepairList == 1
      ReadRegStr $0 HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList"
      ${If} $0 == "${RepairFileList}"
        ClearErrors
        DeleteRegValue HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList"
        ${If} ${Errors}
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${ElseIf} $0 == ""
        !insertmacro ScopeRepairValuePresent HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList"
        ${If} $ScopeRepairFound == 1
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${Else}
        StrCpy $ScopeRepairUndoOk 0
      ${EndIf}
      StrCpy $ScopeRepairList 0
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    ${If} $ScopeRepairDisplayIcon2 == 1
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayIcon"
      ${If} $0 == "$INSTDIR\${APP_EXECUTABLE_FILENAME},0"
        ClearErrors
        WriteRegStr HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayIcon" "$INSTDIR\${RepairIconFile}"
        ${If} ${Errors}
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${ElseIf} $0 != "$INSTDIR\${RepairIconFile}"
        StrCpy $ScopeRepairUndoOk 0
      ${EndIf}
      StrCpy $ScopeRepairDisplayIcon2 0
    ${EndIf}
    !endif
    ${If} $ScopeRepairDisplayIcon == 1
      ReadRegStr $0 HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayIcon"
      ${If} $0 == "$INSTDIR\${APP_EXECUTABLE_FILENAME},0"
        ClearErrors
        WriteRegStr HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayIcon" "$INSTDIR\${RepairIconFile}"
        ${If} ${Errors}
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${ElseIf} $0 != "$INSTDIR\${RepairIconFile}"
        StrCpy $ScopeRepairUndoOk 0
      ${EndIf}
      StrCpy $ScopeRepairDisplayIcon 0
    ${EndIf}
    ${If} $ScopeRepairParked == 1
      StrCpy $0 "$INSTDIR\${RepairIconFile}"
      System::Call 'kernel32::GetFileAttributesW(w r0) i.r1 ?e'
      Pop $2
      ${If} $1 == -1
        ${If} $2 == 2
        ${OrIf} $2 == 3
          StrCpy $0 "$ScopeRepairParkedPath"
          StrCpy $1 "$INSTDIR\${RepairIconFile}"
          System::Call 'kernel32::MoveFileW(w r0, w r1) i.r2'
          ${If} $2 == 0
            StrCpy $ScopeRepairUndoOk 0
          ${EndIf}
        ${Else}
          StrCpy $ScopeRepairUndoOk 0
        ${EndIf}
      ${Else}
        StrCpy $ScopeRepairUndoOk 0
      ${EndIf}
      StrCpy $ScopeRepairParked 0
    ${EndIf}
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd

  Function ScopeRepairApply
    Push $0
    Push $1
    StrCpy $ScopeRepairParked 0
    StrCpy $ScopeRepairDisplayIcon 0
    StrCpy $ScopeRepairDisplayIcon2 0
    StrCpy $ScopeRepairList 0
    StrCpy $ScopeRepairRemoval 0
    StrCpy $ScopeRepairUndoOk 1
    StrCpy $0 "$INSTDIR\${RepairIconFile}"
    StrCpy $1 "$ScopeRepairParkedPath"
    System::Call 'kernel32::MoveFileW(w r0, w r1) i.r2'
    ${If} $2 == 0
      Goto applyFail
    ${EndIf}
    StrCpy $ScopeRepairParked 1
    Call ScopeRepairVerifyFiles
    ${If} $ScopeRepairPresent != 1
      Goto applyFail
    ${EndIf}
    Call ScopeRepairRegistryPrior
    ${If} $ScopeRepairPresent != 1
      Goto applyFail
    ${EndIf}
    StrCpy $1 "$INSTDIR\${APP_EXECUTABLE_FILENAME},0"
    StrCpy $ScopeRepairDisplayIcon 1
    ClearErrors
    WriteRegStr HKCU "${UNINSTALL_REGISTRY_KEY}" "DisplayIcon" "$1"
    ${If} ${Errors}
      Goto applyFail
    ${EndIf}
    !ifdef UNINSTALL_REGISTRY_KEY_2
    !insertmacro ScopeRepairKeyHasValue HKCU "${UNINSTALL_REGISTRY_KEY_2}"
    ${If} $ScopeRepairFound == 1
      StrCpy $ScopeRepairDisplayIcon2 1
      ClearErrors
      WriteRegStr HKCU "${UNINSTALL_REGISTRY_KEY_2}" "DisplayIcon" "$1"
      ${If} ${Errors}
        Goto applyFail
      ${EndIf}
    ${EndIf}
    !endif
    StrCpy $ScopeRepairList 1
    ClearErrors
    WriteRegStr HKCU "${INSTALL_REGISTRY_KEY}" "DesktopFileList" "${RepairFileList}"
    ${If} ${Errors}
      Goto applyFail
    ${EndIf}
    StrCpy $ScopeRepairRemoval 1
    ClearErrors
    WriteRegStr HKCU "${INSTALL_REGISTRY_KEY}" "DesktopRemoval" "${RepairRemoval}"
    ${If} ${Errors}
      Goto applyFail
    ${EndIf}
    Call ScopeRepairRegistryRestored
    ${If} $ScopeRepairPresent != 1
      Goto applyFail
    ${EndIf}
    Call ScopeRepairVerifyFiles
    ${If} $ScopeRepairPresent != 1
      Goto applyFail
    ${EndIf}
    MessageBox MB_OK|MB_ICONINFORMATION "The earlier installation of ${APP_CUSTOMER_NAME} was repaired. Run setup again to upgrade."
    SetErrorLevel 0
    Quit
    applyFail:
    Call ScopeRepairUndo
    ${If} $ScopeRepairUndoOk == 1
      MessageBox MB_OK|MB_ICONSTOP "Setup could not complete the repair and stopped. It reversed only the changes it made."
    ${Else}
      MessageBox MB_OK|MB_ICONSTOP "Setup could not complete the repair or fully reverse its changes. Ask an administrator to review the app folder and installation record."
    ${EndIf}
    SetErrorLevel 1603
    Quit
  FunctionEnd

  Function ScopeRepairOffer
    Call ScopeRepairPreflight
    ${If} $ScopeRepairPresent != 1
      Return
    ${EndIf}
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Setup found an earlier installation of ${APP_CUSTOMER_NAME} that needs a one-time repair before it can be updated.$\r$\n$\r$\nRepairing moves the extra ${RepairIconFile} out of the app folder, restores the app's file and removal records, and points the uninstall icon back to the app. App data is not deleted. Run setup again after the repair to upgrade.$\r$\n$\r$\nChoose No to stop without changing anything." IDYES ScopeRepairConfirmed
    MessageBox MB_OK|MB_ICONSTOP "Setup stopped. No changes were made."
    SetErrorLevel 1638
    Quit
    ScopeRepairConfirmed:
    Call ScopeRepairPreflight
    ${If} $ScopeRepairPresent != 1
      MessageBox MB_OK|MB_ICONSTOP "Setup could not verify the repair. No changes were made."
      SetErrorLevel 1638
      Quit
    ${EndIf}
    Call ScopeRepairApply
  FunctionEnd
!macroend
