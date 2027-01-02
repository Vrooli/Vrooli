; Keep NSIS in charge of elevation, files, shortcuts and registration.
; Saved app data has its own owner. Removal never requests a profile reset.
!ifdef DELETE_APP_DATA_ON_UNINSTALL
  !error "Desktop setup requires deleteAppDataOnUninstall=false."
!endif

Var RemovalDefaultTheme
Var RemovalHeadingFont
Var RemovalBoldFont
Var RemovalBodyFont

!macro RemovalColor control color
  ${If} $RemovalDefaultTheme == 1
    SetCtlColors ${control} "${color}" "${MUI_BGCOLOR}"
  ${EndIf}
!macroend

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
  Function un.RemovalReadTheme
    ; Keep Windows high-contrast colors; otherwise match setup B typography.
    StrCpy $RemovalDefaultTheme 0
    System::Call '* (i 12, i 0, p 0) p.r0'
    System::Call 'user32::SystemParametersInfoW(i 66, i 12, p r0, i 0) i.r1'
    System::Call '*$0(i, i.r2)'
    System::Free $0
    IntOp $2 $2 & 1
    ${If} $1 != 0
    ${AndIf} $2 == 0
      StrCpy $RemovalDefaultTheme 1
    ${EndIf}
  FunctionEnd

  Function un.ReviewRemoval
    ${If} $LANGUAGE != 1033
      Return
    ${EndIf}
    Call un.RemovalReadTheme
    CreateFont $RemovalHeadingFont "Segoe UI" 13 700
    CreateFont $RemovalBoldFont "Segoe UI" 10 700
    CreateFont $RemovalBodyFont "Segoe UI" 9 400

    StrCpy $0 "Remove ${APP_CUSTOMER_NAME}?"
    StrLen $1 $0
    ${If} $1 > 40
      StrCpy $0 "Remove this app?"
    ${EndIf}
    ${NSD_SetText} $mui.WelcomePage.Title $0
    SendMessage $mui.WelcomePage.Title ${WM_SETFONT} $RemovalHeadingFont 0
    !insertmacro RemovalColor $mui.WelcomePage.Title 221D38
    ShowWindow $mui.WelcomePage.Text ${SW_HIDE}

    StrCpy $0 "This removes the app just for your Windows account."
    ${If} $installMode == "all"
      StrCpy $0 "This removes the app for everyone on this PC."
    ${EndIf}
    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 44u 195u 24u "$0$\r$\nChoose Keep app to cancel and leave it installed."
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
    !insertmacro RemovalColor $0 38334C

    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 71u 195u 12u "App folder"
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBoldFont 0
    !insertmacro RemovalColor $0 221D38
    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|0x8000|${SS_NOPREFIX}" 0 120u 84u 195u 14u "$INSTDIR"
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
    !insertmacro RemovalColor $0 38334C

    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 101u 195u 12u "Saved data"
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBoldFont 0
    !insertmacro RemovalColor $0 221D38
    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 114u 195u 22u "Saved app data stays in each Windows profile. Setup does not delete it."
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
    !insertmacro RemovalColor $0 38334C
    nsDialogs::CreateControl STATIC "${DEFAULT_STYLES}|${SS_NOPREFIX}" 0 120u 139u 195u 24u "The app folder and its files will be deleted. Move any personal files out of it first."
    Pop $0
    SendMessage $0 ${WM_SETFONT} $RemovalBodyFont 0
    !insertmacro RemovalColor $0 38334C

    ; A single verified registration skips the native mode page.
    ; State the actual next action before removal begins.
    GetDlgItem $0 $HWNDPARENT 1
    ${NSD_SetText} $0 "&Uninstall"
    GetDlgItem $0 $HWNDPARENT 2
    ${NSD_SetText} $0 "&Keep app"
    SendMessage $HWNDPARENT ${WM_NEXTDLGCTL} $0 1
  FunctionEnd

  Function un.FinishReview
    ${If} $RemovalHeadingFont != ""
      System::Call 'gdi32::DeleteObject(p $RemovalHeadingFont)'
      StrCpy $RemovalHeadingFont ""
    ${EndIf}
    ${If} $RemovalBoldFont != ""
      System::Call 'gdi32::DeleteObject(p $RemovalBoldFont)'
      StrCpy $RemovalBoldFont ""
    ${EndIf}
    ${If} $RemovalBodyFont != ""
      System::Call 'gdi32::DeleteObject(p $RemovalBodyFont)'
      StrCpy $RemovalBodyFont ""
    ${EndIf}
  FunctionEnd
!macroend
