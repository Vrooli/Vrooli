; Keep MUI's real license page, the project's verbatim notice, all native
; consent controls and the original page order. This hook styles the first
; existing page. It does not add a welcome step or send any button events.
!macro customWelcomePage
  !ifmacrodef licensePage
    !define MUI_PAGE_CUSTOMFUNCTION_SHOW ScopeLicenseShow
    !define MUI_PAGE_CUSTOMFUNCTION_LEAVE ScopeLicenseLeave
  !endif
!macroend

!macro PositionLicense control x y width height
  ; Coordinates match the native dialog units on the next page.
  System::Call '*(i ${x}, i ${y}, i ${width}, i ${height}) p.r5'
  System::Call 'user32::MapDialogRect(p $HWNDPARENT, p r5)'
  System::Call '*$5(i.r1, i.r2, i.r3, i.r4)'
  System::Free $5
  System::Call 'user32::MoveWindow(p ${control}, i r1, i r2, i r3, i r4, i 1)'
!macroend

!macro SetupLicense
  Var ScopeLicenseArt
  Function ScopeLicenseShow
    StrCpy $ScopeLicenseArt 0
    ${If} $LANGUAGE != 1033
      Return
    ${EndIf}
    System::Call 'user32::CreateWindowExW(i 0, w "Static", w "", i 0x5000000e, i 0, i 0, i 1, i 1, p $mui.LicensePage, p 0, p 0, p 0) p.r0'
    ${If} $0 == 0
      Return
    ${EndIf}
    StrCpy $ScopeLicenseArt $0
    Call ScopeReadTheme
    Call muiPageLoadFullWindow
    !insertmacro PositionLicense $mui.LicensePage 0 0 330 193
    !insertmacro PositionLicense $ScopeLicenseArt 0 0 109 193
    !insertmacro MUI_INTERNAL_FULLWINDOW_LOADWIZARDIMAGE "" $ScopeLicenseArt $PLUGINSDIR\modern-wizard.bmp $ScopeBitmap
    !insertmacro PositionLicense $mui.LicensePage.TopText 120 11 198 26
    !insertmacro PositionLicense $mui.LicensePage.Text 120 38 198 25
    !insertmacro PositionLicense $mui.LicensePage.LicenseText 120 67 198 114
    CreateFont $ScopeHeadingFont "Segoe UI" 13 700
    CreateFont $ScopeBodyFont "Segoe UI" 9 400
    StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"
    StrLen $2 $1
    ${If} $2 > 33
      StrCpy $1 "Set up this app"
    ${EndIf}
    ${NSD_SetText} $mui.LicensePage.TopText $1
    StrCpy $1 "Review the license below. Next, choose who can use the app and where to install it."
    ${If} ${isForCurrentUser}
    ${OrIf} ${isForAllUsers}
    ${OrIf} $perUserInstallationFolder != ""
    ${OrIf} $perMachineInstallationFolder != ""
      StrCpy $1 "Review the license below. Choose I Agree to continue or Cancel to leave setup."
    ${EndIf}
    ${NSD_SetText} $mui.LicensePage.Text $1
    SendMessage $mui.LicensePage.TopText ${WM_SETFONT} $ScopeHeadingFont 0
    !insertmacro ScopeColor $mui.LicensePage 221D38
    !insertmacro ScopeColor $mui.LicensePage.TopText 221D38
    !insertmacro ScopeSecondary $mui.LicensePage.Text
  FunctionEnd

  Function ScopeLicenseLeave
    ${If} $ScopeLicenseArt != 0
      Call muiPageUnloadFullWindow
      ${NSD_FreeImage} $ScopeBitmap
      System::Call 'gdi32::DeleteObject(p $ScopeHeadingFont)'
      System::Call 'gdi32::DeleteObject(p $ScopeBodyFont)'
    ${EndIf}
  FunctionEnd
!macroend

!macro SetupPresentation
  !insertmacro SetupLicense
!macroend
