; Refuse to delegate replacement or removal of an unrecognised tree.
; The build owner measures the final files once, after executable editing.
; This record prevents accidental deletion. Publisher approval is separate.
!include "WordFunc.nsh"
!define /file InstalledFileList "${BUILD_RESOURCES_DIR}/installerInventory.sha256"
!define InventoryPath "resources\desktop-files.v1"
Var ScopeInventory
Var ScopeUninstaller
Var ScopeFileStatus

!macro customInstall
  ; Register only the list embedded by this build and the actual generated
  ; removal program. Never adopt a directory snapshot from the destination.
  !ifdef INSTALLER_REPAIR_AVAILABLE
    StrCpy $ScopeRepairExtra 0
  !endif
  StrCpy $ScopeInventory "${InstalledFileList}"
  ${StdUtils.HashFile} $ScopeUninstaller "SHA2-256" "$INSTDIR\${UNINSTALL_FILENAME}"
  StrCpy $ScopeProblem ""
  Call ScopeCheckFiles
  ${If} $ScopeProblem == ""
    ClearErrors
    WriteRegStr SHCTX "${INSTALL_REGISTRY_KEY}" DesktopFileList "$ScopeInventory"
    WriteRegStr SHCTX "${INSTALL_REGISTRY_KEY}" DesktopRemoval "$ScopeUninstaller"
    ${If} ${Errors}
      StrCpy $ScopeProblem "Setup could not save the app file record. Ask an administrator to check the installation."
    ${EndIf}
  ${EndIf}
  ${If} $ScopeProblem != ""
    ${IfNot} ${Silent}
      MessageBox MB_OK|MB_ICONSTOP "$ScopeProblem"
    ${EndIf}
    SetErrorLevel 1603
    Quit
  ${EndIf}
!macroend

!macro ScopeInventoryPolicy
  Function ${ScopePrefix}ScopeCheckFiles
    Push $0
    Push $1
    Push $2
    Push $3
    Push $4
    Push $5
    Push $6
    Push $7
    Push $8
    Push $9
    StrCpy $ScopeProblem "This installation has no verified file record. To protect your files, setup has stopped. Ask an administrator to review it."
    !ifdef INSTALLER_REPAIR_AVAILABLE
      StrCpy $ScopeRepairAdjusted 0
    !endif
    StrLen $0 $ScopeInventory
    StrLen $1 $ScopeUninstaller
    ${If} $0 != 64
    ${OrIf} $1 != 64
      Goto finished
    ${EndIf}
    !ifdef BUILD_UNINSTALLER
      ${If} $ScopeInventory != "${InstalledFileList}"
        Goto finished
      ${EndIf}
    !endif
    !ifdef INSTALLER_REPAIR_AVAILABLE
      ${If} $ScopeRepairExtra == 1
        ${If} $ScopeInventory != $ScopeRepairListPin
        ${OrIf} $ScopeUninstaller != $ScopeRepairRemovalPin
          Goto finished
        ${EndIf}
      ${EndIf}
    !endif

    StrCpy $ScopeProblem ""
    !insertmacro CheckInstallObject "$INSTDIR" 0x10
    !insertmacro CheckInstallObject "$INSTDIR\${UNINSTALL_FILENAME}" 0
    !insertmacro CheckInstallObject "$INSTDIR\resources" 0x10
    !insertmacro CheckInstallObject "$INSTDIR\${InventoryPath}" 0
    ${If} $ScopeProblem != ""
      Goto finished
    ${EndIf}
    StrCpy $ScopeProblem "The app folder contains added, changed or unreadable files. Setup stopped to protect them. Back up your files and ask an administrator to review the folder."
    ${StdUtils.HashFile} $0 "SHA2-256" "$INSTDIR\${UNINSTALL_FILENAME}"
    ${If} $0 != $ScopeUninstaller
      Goto finished
    ${EndIf}
    ${StdUtils.HashFile} $0 "SHA2-256" "$INSTDIR\${InventoryPath}"
    ${If} $0 != $ScopeInventory
      Goto finished
    ${EndIf}

    ClearErrors
    FileOpen $0 "$INSTDIR\${InventoryPath}" r
    ${If} ${Errors}
      Goto finished
    ${EndIf}
    nextEntry:
    ClearErrors
    FileReadUTF16LE $0 $1
    ${If} ${Errors}
      Goto closeList
    ${EndIf}
    StrCpy $2 $1 2 -2
    ${If} $2 != "$\r$\n"
      Goto closeList
    ${EndIf}
    StrCpy $1 $1 -2
    ${If} $1 == "END"
      !ifdef INSTALLER_REPAIR_AVAILABLE
        ${If} $ScopeRepairExtra == 1
        ${AndIf} $ScopeRepairAdjusted != 1
          Goto closeList
        ${EndIf}
      !endif
      StrCpy $ScopeProblem ""
      Goto closeList
    ${EndIf}
    ${WordFind} "$1" "$\t" "+1" $2
    ${WordFind} "$1" "$\t" "+2" $3
    ${WordFind} "$1" "$\t" "+3" $4
    ${If} $4 == "."
      StrCpy $4 $INSTDIR
    ${Else}
      StrLen $5 $INSTDIR
      StrLen $6 $4
      IntOp $5 $5 + $6
      IntOp $5 $5 + 4
      ${If} $5 >= ${NSIS_MAX_STRLEN}
        Goto closeList
      ${EndIf}
      StrCpy $4 "$INSTDIR\$4"
      GetFullPathName $5 "$4"
      ${If} $5 != $4
        Goto closeList
      ${EndIf}
    ${EndIf}
    ; Directories precede their children, so no lookup crosses an unchecked
    ; reparse point. Verify the number of immediate children independently.
    System::Call 'kernel32::GetFileAttributesW(w r4) i.r5'
    IntOp $5 $5 & 0x410
    ${If} $2 == "D"
      ${If} $5 != 16
        Goto closeList
      ${EndIf}
      !ifdef INSTALLER_REPAIR_AVAILABLE
        ${If} $ScopeRepairExtra == 1
        ${AndIf} $4 == $INSTDIR
          ${If} $ScopeRepairAdjusted == 1
            Goto closeList
          ${EndIf}
          Call ${ScopePrefix}ScopeCheckRepairIcon
          ${If} $ScopeFileStatus != "complete"
            Goto closeList
          ${EndIf}
          IntOp $3 $3 + 1
          StrCpy $ScopeRepairAdjusted 1
        ${EndIf}
      !endif
      Call ${ScopePrefix}ScopeCountEntries
      ${If} $ScopeFileStatus != "complete"
        Goto closeList
      ${EndIf}
    ${Else}
      ${If} $5 != 0
        Goto closeList
      ${EndIf}
      ${StdUtils.HashFile} $5 "SHA2-256" "$4"
      ${If} $5 != $2
        Goto closeList
      ${EndIf}
    ${EndIf}
    Goto nextEntry

    closeList:
    FileClose $0
    finished:
    Pop $9
    Pop $8
    Pop $7
    Pop $6
    Pop $5
    Pop $4
    Pop $3
    Pop $2
    Pop $1
    Pop $0
    ClearErrors
  FunctionEnd

  ; $4 is the directory path and $3 its expected immediate entry count.
  ; Treat an enumeration error differently from ERROR_NO_MORE_FILES (18).
  Function ${ScopePrefix}ScopeCountEntries
    StrCpy $ScopeFileStatus ""
    StrCpy $5 "$4\*"
    ; WIN32_FIND_DATAW is 592 bytes. cFileName begins at byte 44.
    System::Alloc 592
    Pop $7
    ${If} $7 == 0
      Return
    ${EndIf}
    System::Call 'kernel32::FindFirstFileW(w r5, p r7) p.r6 ?e'
    Pop $9
    ${If} $6 == -1
      ${If} $9 == 2
      ${AndIf} $3 == 0
        StrCpy $ScopeFileStatus "complete"
      ${EndIf}
      Goto freeData
    ${EndIf}
    nextChild:
    IntOp $8 $7 + 44
    System::Call '*$8(&w260 .r9)'
    ${If} $9 != "."
    ${AndIf} $9 != ".."
      IntOp $3 $3 - 1
      ${If} $3 < 0
        Goto closeSearch
      ${EndIf}
    ${EndIf}
    System::Call 'kernel32::FindNextFileW(p r6, p r7) i.r8 ?e'
    Pop $9
    ${If} $8 != 0
      Goto nextChild
    ${EndIf}
    ${If} $9 == 18
    ${AndIf} $3 == 0
      StrCpy $ScopeFileStatus "complete"
    ${EndIf}
    closeSearch:
    System::Call 'kernel32::FindClose(p r6)'
    freeData:
    System::Free $7
  FunctionEnd

  !ifdef INSTALLER_REPAIR_AVAILABLE
  ; The prior release emitted this one sidecar icon outside the measured tree.
  ; Accept it only during repair preflight, after exact regular-file proof.
  Function ${ScopePrefix}ScopeCheckRepairIcon
    Push $0
    Push $1
    Push $2
    StrCpy $ScopeFileStatus ""
    StrCpy $0 "$INSTDIR\${RepairIconFile}"
    System::Call 'kernel32::GetFileAttributesW(w r0) i.r1'
    ${If} $1 == -1
      Goto done
    ${EndIf}
    IntOp $1 $1 & 0x410
    ${If} $1 != 0
      Goto done
    ${EndIf}
    ClearErrors
    FileOpen $0 "$INSTDIR\${RepairIconFile}" r
    ${If} ${Errors}
      Goto done
    ${EndIf}
    System::Call 'kernel32::GetFileSizeEx(p r0, *l .r1) i.r2'
    FileClose $0
    ${If} $2 == 0
      Goto done
    ${EndIf}
    ${If} $1 != $ScopeRepairIconBytes
      Goto done
    ${EndIf}
    ${StdUtils.HashFile} $0 "SHA2-256" "$INSTDIR\${RepairIconFile}"
    ${If} $0 != $ScopeRepairIconHash
      Goto done
    ${EndIf}
    StrCpy $ScopeFileStatus "complete"
    done:
    Pop $2
    Pop $1
    Pop $0
  FunctionEnd
  !endif
!macroend
