; Neutral setup introduction for a private unsigned local test build with no
; approved publisher license notice. The native MUI welcome page supplies one
; continuous background, high-contrast support, DPI scaling and standard
; Enter/Esc behavior. It is not a license agreement and asks for no acceptance.
!define MUI_WELCOMEPAGE_TITLE "Set up this app"
!define MUI_WELCOMEPAGE_TEXT "{{INSTALLER_INTRO_BODY}}"
!define MUI_PAGE_CUSTOMFUNCTION_SHOW ScopeIntroShow

!macro customWelcomePage
  !insertmacro MUI_PAGE_WELCOME
!macroend

!macro SetupIntro
  Function ScopeIntroShow
    StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"
    StrLen $2 $1
    ${If} $2 > 33
      StrCpy $1 "Set up this app"
    ${EndIf}
    ${NSD_SetText} $mui.WelcomePage.Title $1
    GetDlgItem $ScopeNext $HWNDPARENT 1
    ${NSD_SetText} $ScopeNext "&Continue"
    SendMessage $HWNDPARENT ${WM_NEXTDLGCTL} $ScopeNext 1
  FunctionEnd
!macroend

!macro SetupPresentation
  !insertmacro SetupIntro
!macroend
