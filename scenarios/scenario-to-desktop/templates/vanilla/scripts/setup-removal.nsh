; Keep NSIS in charge of elevation, files, shortcuts and registration.
; Saved app data has its own owner. Removal never requests a profile reset.
!ifdef DELETE_APP_DATA_ON_UNINSTALL
  !error "Desktop setup requires deleteAppDataOnUninstall=false."
!endif

Var RemovalBodyFont

!macro customUnInit
  StrCpy $ScopePrevious ""
  Call un.ScopeCheck
!macroend

!macro customUnInstall
  Call un.ScopeCheck
!macroend

!macro customUnWelcomePage
  !define MUI_PAGE_CUSTOMFUNCTION_SHOW un.ReviewRemoval
  !define MUI_PAGE_CUSTOMFUNCTION_LEAVE un.FinishReview
  !insertmacro MUI_UNPAGE_WELCOME
!macroend

!macro customHeader
  !insertmacro ScopePolicy
  Function un.ReviewRemoval
    ${If} $LANGUAGE == 1033
      StrCpy $0 "Remove $(^Name)?"
      StrLen $1 $0
      ${If} $1 > 40
        StrCpy $0 "Remove this app?"
      ${EndIf}
      ${NSD_SetText} $mui.WelcomePage.Title $0
      StrCpy $0 "This removes the app just for your Windows account."
      ${If} $installMode == "all"
        StrCpy $0 "This removes the app for everyone on this PC."
      ${EndIf}
      CreateFont $RemovalBodyFont "Segoe UI" 9 400
      ShowWindow $mui.WelcomePage.Text ${SW_HIDE}
      ${NSD_CreateLabel} 120u 47u 195u 92u "$0$\r$\n$\r$\nSaved app data stays in each Windows profile.$\r$\n$\r$\nThe app folder will be deleted. Move any personal files out of it first."
      Pop $0
      SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
      SetCtlColors $0 "${MUI_TEXTCOLOR}" "${MUI_BGCOLOR}"
      nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|0x8000|${SS_NOPREFIX}" 0 120u 143u 195u 15u "$INSTDIR"
      Pop $0
      SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
      SetCtlColors $0 "${MUI_TEXTCOLOR}" "${MUI_BGCOLOR}"
      ; A single verified registration skips the native mode page.
      ; State the actual next action before removal begins.
      GetDlgItem $0 $HWNDPARENT 1
      ${NSD_SetText} $0 "&Uninstall"
      GetDlgItem $0 $HWNDPARENT 2
      SendMessage $HWNDPARENT ${WM_NEXTDLGCTL} $0 1
    ${EndIf}
  FunctionEnd

  Function un.FinishReview
    ${If} $RemovalBodyFont != ""
      System::Call 'gdi32::DeleteObject(p $RemovalBodyFont)'
    ${EndIf}
  FunctionEnd
!macroend
