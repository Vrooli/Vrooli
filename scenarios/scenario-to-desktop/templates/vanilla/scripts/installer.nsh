; Compose electron-builder's assisted setup using its own mode leave callback,
; elevated inner process and MUI directory picker. Other locales retain their
; translated pages. The updater, uninstaller and one-click builds stay native.
; electron-builder sets UNINSTALLER_ICON only when nsis.uninstallerIcon (or a
; build/uninstallerIcon.ico resource) is present, and installSection.nsh then
; emits uninstallerIcon.ico into $INSTDIR outside the measured app tree.
; MUI_UNICON already gives the removal executable the installer/app icon.
!ifdef UNINSTALLER_ICON
  !error "Unmeasured uninstallerIcon.ico emission is forbidden. Remove nsis.uninstallerIcon and build/uninstallerIcon.ico; keep win.icon and nsis.installerIcon for MUI_UNICON."
!endif
{{NSIS_DISPLAY_NAME_DEFINE}}
!ifndef ONE_CLICK & INSTALL_MODE_PER_ALL_USERS & APP_PACKAGE_URL & APP_BUILD_DIR
!ifdef allowToChangeInstallationDirectory
  !include "${__FILEDIR__}/setup-scope.nsh"
!ifdef BUILD_UNINSTALLER
  !include "${__FILEDIR__}/setup-removal.nsh"
!else
  Var ScopeDefaultTheme
  Var ScopeHeadingFont
  Var ScopeBoldFont
  Var ScopeBodyFont
  Var ScopeBitmap
  Var ScopeDestination
  Var ScopeSpace
  Var ScopeChange
  Var ScopeRetry
  Var ScopeDefault
  Var ScopeSelectedDir
  Var ScopeReview
  Var ScopeNext
  !include "${__FILEDIR__}/setup-space.nsh"
  !define MUI_FINISHPAGE_RUN_NOTCHECKED
  ; NSIS formats disk values with binary divisors and appends its own B.
  LangString ^Kilo 1033 " Ki"
  LangString ^Mega 1033 " Mi"
  LangString ^Giga 1033 " Gi"
  LangString ^SpaceRequired 1033 "App files "
  LangString ^SpaceAvailable 1033 "Available here "

  !macro customInstallMode
    ; The picker is inserted once below, conditionally. Restore the setting
    ; before the builder emits its shortcut and installation logic.
    !undef allowToChangeInstallationDirectory
    ${If} $LANGUAGE == 1033 ; English
    ${AndIfNot} ${isForCurrentUser}
    ${AndIfNot} ${isForAllUsers}
    ${AndIfNot} ${isUpdated}
      Call ScopePage
      Return
    ${EndIf}
    !define MUI_PAGE_CUSTOMFUNCTION_LEAVE ScopeLeave
  !macroend

  !macro customPageAfterChangeDir
    !define allowToChangeInstallationDirectory
    !define MUI_PAGE_CUSTOMFUNCTION_PRE ScopeFolderPre
    !define MUI_PAGE_CUSTOMFUNCTION_SHOW ScopeFolderShow
    !define MUI_PAGE_CUSTOMFUNCTION_LEAVE ScopeFolderLeave
    !insertmacro MUI_PAGE_DIRECTORY
    !define MUI_PAGE_CUSTOMFUNCTION_PRE ScopeInstallPre
  !macroend

  !macro ScopeColor control color
    ${If} $ScopeDefaultTheme == 1
      SetCtlColors ${control} "${color}" FFFCF6
    ${EndIf}
  !macroend

  !macro ScopeSecondary control
    SendMessage ${control} ${WM_SETFONT} $ScopeBodyFont 0
    !insertmacro ScopeColor ${control} 38334C
  !macroend

  !macro ScopeInstallAction
    GetDlgItem $ScopeNext $HWNDPARENT 1
    ${NSD_SetText} $ScopeNext "&Install for me"
    ${If} $installMode == "all"
      ${NSD_SetText} $ScopeNext "&Install for all"
    ${EndIf}
  !macroend

  {{INSTALLER_PRESENTATION_INCLUDE}}

  !macro customHeader
    !insertmacro ScopePolicy
    Function ScopeReadTheme
      ; Respect Windows contrast themes. The OS draws all interactive controls.
      StrCpy $ScopeDefaultTheme 0
      System::Call '* (i 12, i 0, p 0) p.r0'
      System::Call 'user32::SystemParametersInfoW(i 66, i 12, p r0, i 0) i.r1'
      System::Call '*$0(i, i.r2)'
      System::Free $0
      IntOp $2 $2 & 1
      ${If} $1 != 0
      ${AndIf} $2 == 0
        StrCpy $ScopeDefaultTheme 1
      ${EndIf}
    FunctionEnd

    !insertmacro SetupPresentation

    Function ScopePage
      StrCpy $ScopeReview 0
      StrCpy $ScopeSelectedDir ""
      nsDialogs::Create 1044
      Pop $MultiUser.InstallModePage
      ${If} $MultiUser.InstallModePage == error
        Quit
      ${EndIf}
      Call ScopeReadTheme
      !insertmacro ScopeColor $MultiUser.InstallModePage 221D38
      ${NSD_CreateBitmap} 0u 0u 109u 193u ""
      Pop $0
      !insertmacro MUI_INTERNAL_FULLWINDOW_LOADWIZARDIMAGE "" $0 $PLUGINSDIR\modern-wizard.bmp $ScopeBitmap
      CreateFont $ScopeHeadingFont "Segoe UI" 13 700
      CreateFont $ScopeBoldFont "Segoe UI" 10 700
      CreateFont $ScopeBodyFont "Segoe UI" 9 400

      StrCpy $1 "Who can open ${APP_CUSTOMER_NAME}?"
      StrLen $0 $1
      ${If} $0 > 34
        StrCpy $1 "Who can open this app?"
      ${EndIf}
      nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 10u 199u 26u "$1"
      Pop $0
      SendMessage $0 ${WM_SETFONT} $ScopeHeadingFont 0
      !insertmacro ScopeColor $0 221D38
      nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|0x4000|${SS_NOPREFIX}" 0 120u 36u 198u 12u "This choice applies only to this PC."
      Pop $MultiUser.InstallModePage.Text
      !insertmacro ScopeSecondary $MultiUser.InstallModePage.Text

      ${NSD_CreateFirstRadioButton} 120u 52u 198u 15u "Just for &me"
      Pop $MultiUser.InstallModePage.CurrentUser
      ${NSD_CreateAdditionalRadioButton} 120u 85u 198u 15u "&Everyone on this PC"
      Pop $MultiUser.InstallModePage.AllUsers
      !insertmacro ScopeColor $MultiUser.InstallModePage.AllUsers 221D38
      !insertmacro ScopeColor $MultiUser.InstallModePage.CurrentUser 221D38
      ${NSD_CreateLabel} 133u 68u 184u 11u "Only your Windows account gets the app."
      Pop $0
      !insertmacro ScopeSecondary $0
      ${NSD_CreateLabel} 133u 101u 184u 11u "Requires administrator approval."
      Pop $0
      !insertmacro ScopeSecondary $0
      SendMessage $MultiUser.InstallModePage.CurrentUser ${WM_SETFONT} $ScopeBoldFont 0
      SendMessage $MultiUser.InstallModePage.AllUsers ${WM_SETFONT} $ScopeBoldFont 0

      ${NSD_CreateLabel} 120u 121u 76u 12u "Install folder"
      Pop $0
      SendMessage $0 ${WM_SETFONT} $ScopeBoldFont 0
      !insertmacro ScopeColor $0 221D38
      ${NSD_CreateButton} 200u 117u 56u 16u "&Recheck"
      Pop $ScopeRetry
      ${NSD_OnClick} $ScopeRetry ScopeRecheck
      ${NSD_CreateButton} 260u 117u 58u 16u "&Change..."
      Pop $ScopeChange
      ${NSD_OnClick} $ScopeChange ScopeChangeFolder
      nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|0x8000|${SS_NOPREFIX}" 0 120u 137u 198u 12u ""
      Pop $ScopeDestination
      !insertmacro ScopeSecondary $ScopeDestination
      ${NSD_CreateLabel} 120u 155u 198u 21u ""
      Pop $ScopeSpace
      !insertmacro ScopeSecondary $ScopeSpace
      ${NSD_CreateLabel} 120u 177u 198u 12u ""
      Pop $RadioButtonLabel1
      !insertmacro ScopeSecondary $RadioButtonLabel1

      nsDialogs::SetUserData $MultiUser.InstallModePage.CurrentUser 0
      nsDialogs::SetUserData $MultiUser.InstallModePage.AllUsers 1
      ${NSD_OnClick} $MultiUser.InstallModePage.CurrentUser ScopeChanged
      ${NSD_OnClick} $MultiUser.InstallModePage.AllUsers ScopeChanged
      !ifndef MULTIUSER_INSTALLMODE_ALLOW_ELEVATION
        ${IfNot} ${UAC_IsAdmin}
          EnableWindow $MultiUser.InstallModePage.AllUsers 0
        ${EndIf}
      !endif
      ; Switching accounts during a reinstall can remove the other copy.
      ${If} $perUserInstallationFolder != ""
      ${AndIf} $perMachineInstallationFolder != ""
        EnableWindow $MultiUser.InstallModePage.CurrentUser 0
        EnableWindow $MultiUser.InstallModePage.AllUsers 0
        EnableWindow $ScopeChange 0
        ShowWindow $ScopeRetry ${SW_HIDE}
        GetDlgItem $ScopeNext $HWNDPARENT 1
        EnableWindow $ScopeNext 0
        ${NSD_SetText} $ScopeDestination "Installed for you and for everyone."
        !insertmacro ScopeColor $ScopeSpace 84250B
        ${NSD_SetText} $ScopeSpace "Two installations found. Ask an administrator to review both copies before updating."
        Goto showScope
      ${ElseIf} $perUserInstallationFolder != ""
        EnableWindow $MultiUser.InstallModePage.AllUsers 0
      ${ElseIf} $perMachineInstallationFolder != ""
        EnableWindow $MultiUser.InstallModePage.CurrentUser 0
      ${EndIf}
      ${If} $installMode == "all"
        SendMessage $MultiUser.InstallModePage.AllUsers ${BM_CLICK} 0 0
      ${Else}
        SendMessage $MultiUser.InstallModePage.CurrentUser ${BM_CLICK} 0 0
      ${EndIf}

      showScope:
      Call muiPageLoadFullWindow
      nsDialogs::Show
      Call muiPageUnloadFullWindow
      ${NSD_FreeImage} $ScopeBitmap
      System::Call 'gdi32::DeleteObject(p $ScopeHeadingFont)'
      System::Call 'gdi32::DeleteObject(p $ScopeBoldFont)'
      System::Call 'gdi32::DeleteObject(p $ScopeBodyFont)'
    FunctionEnd

    Function ScopeChanged
      ; InstModeChange owns the native elevation shield on the Next button.
      Call InstModeChange
      ${NSD_GetState} $MultiUser.InstallModePage.AllUsers $0
      ${If} $0 == ${BST_CHECKED}
        !insertmacro setInstallModePerAllUsers
      ${Else}
        !insertmacro setInstallModePerUser
      ${EndIf}
      StrCpy $ScopeDefault $INSTDIR
      !insertmacro GetDParameter $R0
      ${If} $R0 != ""
        StrCpy $ScopeDefault ""
      ${EndIf}
      StrCpy $ScopeReview 0
      ${NSD_SetText} $ScopeDestination $INSTDIR
      ${NSD_SetText} $RadioButtonLabel1 ""
      !insertmacro ScopeInstallAction
      ${If} $ScopeDefault == ""
        ${NSD_SetText} $ScopeNext "&Next"
      ${EndIf}
      ${If} $installMode == "all"
      ${AndIfNot} ${UAC_IsAdmin}
        ${NSD_SetText} $ScopeNext "&Continue"
        ${NSD_SetText} $RadioButtonLabel1 "Check the folder again after approval."
      ${EndIf}
      ${If} $perUserInstallationFolder != ""
      ${OrIf} $perMachineInstallationFolder != ""
        ${NSD_SetText} $RadioButtonLabel1 "Setup will update the existing installation."
        EnableWindow $ScopeChange 0
      ${EndIf}
      Call ScopeRefreshSpace
    FunctionEnd

    Function ScopeRecheck
      Pop $0
      Call ScopeRefreshSpace
      ${If} $SpaceError == ""
        SendMessage $HWNDPARENT ${WM_NEXTDLGCTL} $ScopeNext 1
      ${EndIf}
    FunctionEnd

    Function ScopeRefreshSpace
      Call ScopeMeasure
      ${If} $SpaceError == ""
        !insertmacro ScopeColor $ScopeSpace 38334C
        ShowWindow $ScopeRetry ${SW_HIDE}
        EnableWindow $ScopeNext 1
        ${If} $CachedSize == ""
          ${NSD_SetText} $ScopeSpace "$AppSize app files and $InstallerSize setup copy.$\r$\nAllow at least $SetupSize total during setup."
        ${Else}
          ${NSD_SetText} $ScopeSpace "App $AppSize. Setup $InstallerSize (was $CachedSize).$\r$\nAllow at least $SetupSize total during setup."
        ${EndIf}
      ${Else}
        ShowWindow $ScopeRetry ${SW_SHOW}
        EnableWindow $ScopeNext 0
        !insertmacro ScopeColor $ScopeSpace 84250B
        ${NSD_SetText} $ScopeSpace "$SpaceError"
      ${EndIf}
    FunctionEnd

    Function ScopeChangeFolder
      Pop $0
      ; The normal Next callback owns privilege checks. Re-enable it
      ; specifically for this transition to the native directory picker.
      StrCpy $ScopeReview 1
      EnableWindow $ScopeNext 1
      SendMessage $ScopeNext ${BM_CLICK} 0 0
      ; The outer page can remain active when elevation was declined.
      IsWindow $ScopeChange 0 done
      StrCpy $ScopeReview 0
      Call ScopeRefreshSpace
      done:
    FunctionEnd

    Function ScopeLeave
      ${If} $perUserInstallationFolder != ""
      ${AndIf} $perMachineInstallationFolder != ""
        Abort
      ${EndIf}
      ${If} $ScopeDefault != ""
      ${AndIf} $ScopeDefault == $INSTDIR
      ${AndIf} $ScopeReview == 0
        Call ScopeRefreshSpace
        ${If} $SpaceError != ""
          Abort
        ${EndIf}
      ${EndIf}
    FunctionEnd

    Function ScopeFolderPre
      Call ScopeCheck
      ${If} ${isUpdated}
        Abort
      ${EndIf}
      ; Only preflighted defaults skip the picker. Forced installs, custom
      ; folders and elevation always use native directory validation.
      ${If} $ScopeDefault != ""
      ${AndIf} $ScopeDefault == $INSTDIR
      ${AndIf} $ScopeReview == 0
        Abort
      ${EndIf}
    FunctionEnd

    Function ScopeFolderShow
      ${If} $perUserInstallationFolder != ""
      ${OrIf} $perMachineInstallationFolder != ""
        EnableWindow $mui.DirectoryPage.Directory 0
        EnableWindow $mui.DirectoryPage.BrowseButton 0
      ${EndIf}
      ${If} $LANGUAGE == 1033
        Call ScopeMeasure
        Call ScopeFolderSummary
      ${EndIf}
    FunctionEnd

    Function ScopeFolderSummary
      !insertmacro ScopeInstallAction
      ${If} $installMode == "all"
        !insertmacro MUI_HEADER_TEXT "Install for everyone on this PC" "Administrator approval is required."
      ${Else}
        !insertmacro MUI_HEADER_TEXT "Install just for me" "Only your Windows account gets the app."
      ${EndIf}
      ${If} $SpaceError == ""
        StrCpy $0 "Setup keeps a $InstallerSize copy in your Windows profile."
        ${If} $CachedSize != ""
          StrCpy $0 "A $InstallerSize setup copy will replace $CachedSize in this profile."
        ${EndIf}
        ${NSD_SetText} $mui.DirectoryPage.Text "Setup adds the $AppSize app folder if needed.$\r$\n$\r$\nAllow at least $SetupSize total during setup. $0"
      ${Else}
        ${NSD_SetText} $ScopeNext "&Recheck"
        ${NSD_SetText} $mui.DirectoryPage.Text "$SpaceError"
        ${If} $SetupSize != ""
          ${NSD_SetText} $mui.DirectoryPage.Text "$SpaceError$\r$\n$\r$\nAllow at least $SetupSize during setup for the app, temporary files and your Windows profile."
        ${EndIf}
      ${EndIf}
    FunctionEnd

    Function ScopeFolderLeave
      ${NSD_GetText} $mui.DirectoryPage.Directory $ScopeSelectedDir
      ${GetFileName} $ScopeSelectedDir $0
      ${If} $0 != "${APP_FILENAME}"
      ${AndIf} $ScopeSelectedDir != $perMachineInstallationFolder
      ${AndIf} $ScopeSelectedDir != $perUserInstallationFolder
        StrCpy $ScopeSelectedDir "$ScopeSelectedDir\${APP_FILENAME}"
        ; Keep the exact destination visible when a recheck stays on this page.
        ${NSD_SetText} $mui.DirectoryPage.Directory $ScopeSelectedDir
      ${EndIf}
      StrCpy $INSTDIR $ScopeSelectedDir
      ; Recheck never commits an install, even when the drive changed.
      ${If} $LANGUAGE == 1033
      ${AndIf} $SpaceError != ""
        Call ScopeMeasure
        Call ScopeFolderSummary
        Abort
      ${EndIf}
      Call ScopeMeasure
      ${If} $SpaceError != ""
        ${If} $LANGUAGE == 1033
          Call ScopeFolderSummary
        ${Else}
          MessageBox MB_OK|MB_ICONEXCLAMATION "$SpaceError"
        ${EndIf}
        Abort
      ${EndIf}
    FunctionEnd

    Function ScopeInstallPre
      ${If} $ScopeSelectedDir != ""
        StrCpy $INSTDIR $ScopeSelectedDir
      ${EndIf}
      Call ScopeCheck
      Call ScopeRequireSpace
    FunctionEnd

    !insertmacro SetupSpace
  !macroend
!endif
!endif
!endif
