; electron-builder unpacks under $PLUGINSDIR, copies the application to
; $INSTDIR and caches the installer under the current user's LocalAppData.
; Use the installer as an upper bound on its embedded archive. Filesystem
; overhead and the generated uninstaller are additional.
Var AppMiB
Var InstallerMiB
Var PeakMiB
Var DestinationMiB
Var StagingMiB
Var LargestVolume
Var DestinationVolume
Var TempVolume
Var CacheVolume
Var DestinationFree
Var TempFree
Var CacheFree
Var SpaceError
Var DestinationProblem
Var TempRoot
Var CacheRoot
Var DestinationRoot
Var AppSize
Var InstallerSize
Var CachedBytes
Var CachedSize
Var SetupSize

; Include a margin on both temporary and destination volumes for the
; uninstaller, installation metadata and allocation rounding. This is a
; minimum reservation, not an upper bound on filesystem overhead.
!define SetupMarginMiB 16

!macro FormatReserve value output
  ${If} ${value} < 1024
    StrCpy ${output} "${value} MiB"
  ${Else}
    IntOp $6 ${value} * 10
    IntOp $6 $6 + 1023
    IntOp $6 $6 / 1024
    IntOp $7 $6 % 10
    IntOp $6 $6 / 10
    StrCpy ${output} "$6.$7 GiB"
  ${EndIf}
!macroend

!macro ReadVolume folder volume free root
  StrCpy $0 "${folder}"
  System::Call 'kernel32::GetVolumePathNameW(w r0, w .r1, i ${NSIS_MAX_STRLEN}) i.r2'
  ${If} $2 == 0
    Return
  ${EndIf}
  StrCpy ${root} $1
  System::Call 'kernel32::GetDiskFreeSpaceExW(w r1, *l .r3, p 0, p 0) i.r2'
  ${If} $2 == 0
    Return
  ${EndIf}
  System::Int64Op $3 / 1048576
  Pop ${free}
  ; Different mount points can identify a single volume.
  System::Call 'kernel32::GetVolumeNameForVolumeMountPointW(w r1, w .r3, i ${NSIS_MAX_STRLEN}) i.r2'
  ${If} $2 == 0
    ; A missing GUID could be an alias for any of the known volumes.
    ; Charge it on every possible match instead of trusting a drive letter.
    StrCpy ${volume} ""
  ${Else}
    StrCpy ${volume} $3
  ${EndIf}
!macroend

!macro MatchMount left right
  ; Two reads of the same mount can share a successful lookup.
  ${If} $${left}Root == $${right}Root
    ${If} $${left}Volume == ""
      StrCpy $${left}Volume $${right}Volume
    ${ElseIf} $${right}Volume == ""
      StrCpy $${right}Volume $${left}Volume
    ${ElseIf} $${left}Volume != $${right}Volume
      Return
    ${EndIf}
  ${EndIf}
!macroend

!macro ResolveStorage
  !insertmacro MatchMount Temp Cache
  !insertmacro MatchMount Temp Destination
  !insertmacro MatchMount Cache Destination
  ${If} $TempRoot == $CacheRoot
  ${AndIf} $TempRoot == $DestinationRoot
    StrCpy $TempVolume $TempRoot
    StrCpy $CacheVolume $TempRoot
    StrCpy $DestinationVolume $TempRoot
  ${EndIf}

  IntOp $DestinationMiB $AppMiB + ${SetupMarginMiB}
  IntOp $StagingMiB $DestinationMiB + $InstallerMiB
  IntOp $PeakMiB $StagingMiB * 2
  ; An unidentified mount could share space with the largest known
  ; allocation. It cannot simultaneously be two distinct known volumes.
  ; Staging holds both the app and the archive and is always largest.
  StrCpy $LargestVolume $TempVolume
  ${If} $LargestVolume == ""
    StrCpy $LargestVolume $DestinationVolume
    ${If} $CacheVolume != ""
      ${If} $DestinationVolume == ""
      ${OrIf} $InstallerMiB > $DestinationMiB
        StrCpy $LargestVolume $CacheVolume
      ${EndIf}
    ${EndIf}
  ${EndIf}
!macroend

!macro ChargeVolume volume amount
  ${If} ${volume} == $1
  ${OrIf} ${volume} == ""
    IntOp $0 $0 + ${amount}
  ${EndIf}
!macroend

!macro CheckVolume volume free root
  StrCpy $0 0
  StrCpy $1 ${volume}
  ${If} $1 == ""
    StrCpy $1 $LargestVolume
  ${EndIf}
  !insertmacro ChargeVolume $DestinationVolume $DestinationMiB
  !insertmacro ChargeVolume $TempVolume $StagingMiB
  !insertmacro ChargeVolume $CacheVolume $InstallerMiB
  ${If} ${free} L< $0
    IntOp $5 $0 - ${free}
    !insertmacro FormatReserve $5 $8
    ${If} $DestinationVolume == ""
    ${OrIf} $CacheVolume == ""
    ${OrIf} $TempVolume == ""
      StrCpy $SpaceError "Windows could not identify all drives. Allow $8 more on ${root} for setup."
    ${ElseIf} ${volume} == $DestinationVolume
    ${AndIf} $5 <= $DestinationMiB
      StrCpy $SpaceError "Free $8 more on ${root} or choose a different drive for the app."
      ${If} $perUserInstallationFolder != ""
      ${OrIf} $perMachineInstallationFolder != ""
        StrCpy $SpaceError "Free $8 more on ${root} to update this app."
      ${EndIf}
    ${Else}
      StrCpy $SpaceError "Free $8 more on ${root} for setup files."
    ${EndIf}
    Return
  ${EndIf}
!macroend

!macro SetupSpace
  Function ScopeMeasure
    StrCpy $SetupSize ""
    StrCpy $DestinationProblem ""
    StrCpy $SpaceError "Setup could not check free space. Check the folder and drive, then try again."
    SectionGetSize 0 $AppMiB
    ${If} $AppMiB <= 0
      Return
    ${EndIf}
    IntOp $AppMiB $AppMiB + 1023
    IntOp $AppMiB $AppMiB / 1024
    ClearErrors
    FileOpen $0 "$EXEPATH" r
    ${If} ${Errors}
      Return
    ${EndIf}
    System::Call 'kernel32::GetFileSizeEx(p r0, *l .r1) i.r2'
    FileClose $0
    ${If} $2 == 0
      Return
    ${EndIf}
    System::Int64Op $1 + 1048575
    Pop $1
    System::Int64Op $1 / 1048576
    Pop $InstallerMiB

    SetShellVarContext current
    StrCpy $4 "$LOCALAPPDATA"
    ; The existing per-user copy, if present, already occupies disk.
    ; Do not credit its removal. A locked file may coexist with the new
    ; setup until the shell completes the replacement.
    StrCpy $CachedBytes ""
    StrCpy $CachedSize ""
    ClearErrors
    FileOpen $0 "$4\${APP_INSTALLER_STORE_FILE}" r
    ${IfNot} ${Errors}
      System::Call 'kernel32::GetFileSizeEx(p r0, *l .r1) i.r2'
      FileClose $0
      ${If} $2 != 0
      ${AndIf} $1 L> 0
        StrCpy $CachedBytes $1
        System::Int64Op $1 + 1048575
        Pop $1
        System::Int64Op $1 / 1048576
        Pop $1
        !insertmacro FormatReserve $1 $CachedSize
      ${EndIf}
    ${EndIf}
    ClearErrors
    ${If} $installMode == "all"
      SetShellVarContext all
    ${EndIf}
    !insertmacro ReadVolume "$4" $CacheVolume $CacheFree $CacheRoot
    !insertmacro ReadVolume "$PLUGINSDIR" $TempVolume $TempFree $TempRoot
    !insertmacro ReadVolume "$INSTDIR" $DestinationVolume $DestinationFree $DestinationRoot
    !insertmacro ResolveStorage
    !insertmacro FormatReserve $PeakMiB $SetupSize
    !insertmacro FormatReserve $AppMiB $AppSize
    !insertmacro FormatReserve $InstallerMiB $InstallerSize
    !insertmacro CheckVolume $TempVolume $TempFree $TempRoot
    !insertmacro CheckVolume $CacheVolume $CacheFree $CacheRoot
    !insertmacro CheckVolume $DestinationVolume $DestinationFree $DestinationRoot
    StrCpy $SpaceError ""
    ; Native removal owns the installed directory recursively. Do not
    ; adopt a populated folder or follow a reparse point on first install.
    ${If} $ScopePrevious == "|"
      Call ScopeCheckDestination
      StrCpy $SpaceError $DestinationProblem
    ${EndIf}
  FunctionEnd

  Function ScopeCheckDestination
    StrCpy $2 $INSTDIR
    System::Call 'kernel32::GetFileAttributesW(w r2) i.r0 ?e'
    Pop $1
    ${If} $0 == -1
      ${If} $1 != 2
      ${AndIf} $1 != 3
        StrCpy $DestinationProblem "Setup could not check this folder. Choose another location."
      ${EndIf}
      Return
    ${EndIf}
    ; FILE_ATTRIBUTE_DIRECTORY and FILE_ATTRIBUTE_REPARSE_POINT.
    IntOp $0 $0 & 0x410
    ${If} $0 = 0x10
      System::Call 'shlwapi::PathIsDirectoryEmptyW(w r2) i.r0'
      ${If} $0 != 0
        Return
      ${EndIf}
    ${EndIf}
    StrCpy $DestinationProblem "Choose an empty folder to keep existing files safe."
  FunctionEnd
!macroend
