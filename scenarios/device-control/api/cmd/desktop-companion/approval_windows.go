package main

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"log"
	"os"
	"runtime"
	"unsafe"

	"github.com/vrooli/platform-go/desktopowner"
	"golang.org/x/sys/windows"
)

func sharingPreferences() func() bool {
	forget := flag.Bool("forget-sharing", false, "forget approval for future Windows desktop connections")
	return func() bool {
		if !*forget {
			return false
		}
		if flag.NFlag() != 1 {
			log.Fatal("use --forget-sharing on its own")
		}
		if err := desktopowner.ForgetSharing(""); err != nil {
			log.Fatal(err)
		}
		log.Print("Future connections require approval. Close any open companion window to stop sharing now.")
		return true
	}
}

func approveSession(ctx context.Context, managed bool) error {
	var pairing string
	rememberable := false
	alreadyAllowed := false
	if managed {
		pairing = os.Getenv(desktopowner.PairingEnvironment)
		alreadyAllowed = desktopowner.SharingAllowed(pairing)
		rememberable = desktopowner.ValidPairing(pairing)
	}
	return approveDecision(ctx, approvalRequest{
		Managed:        managed,
		AlreadyAllowed: alreadyAllowed,
		Rememberable:   rememberable,
		Ask:            askApprovalWindows,
		Remember: func() error {
			return desktopowner.RememberSharing(pairing)
		},
	})
}

const (
	approvalDialogSessionID  = 1001
	approvalDialogRememberID = 1002
	approvalDialogDenyID     = 1003
)

var (
	user32                      = windows.NewLazySystemDLL("user32.dll")
	kernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	procDialogBoxIndirectParamW = user32.NewProc("DialogBoxIndirectParamW")
	procGetDlgItem              = user32.NewProc("GetDlgItem")
	procSetFocus                = user32.NewProc("SetFocus")
	procEndDialog               = user32.NewProc("EndDialog")
	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
)

var approvalDialogProc = windows.NewCallback(func(hwnd, msg, wParam, _ uintptr) uintptr {
	switch msg {
	case 0x0110: // WM_INITDIALOG
		if control, _, _ := procGetDlgItem.Call(hwnd, approvalDialogDenyID); control != 0 {
			procSetFocus.Call(control)
			// Returning TRUE would let Windows focus the first button (Allow).
			return 0
		}
		procEndDialog.Call(hwnd, approvalDialogDenyID)
		return 0
	case 0x0111: // WM_COMMAND
		if wParam>>16 != 0 { // only BN_CLICKED
			return 0
		}
		id := uint16(wParam)
		switch id {
		case approvalDialogSessionID, approvalDialogRememberID, approvalDialogDenyID, 2: // IDCANCEL
			procEndDialog.Call(hwnd, uintptr(id))
			return 1
		}
	case 0x0010: // WM_CLOSE
		procEndDialog.Call(hwnd, approvalDialogDenyID)
		return 1
	}
	return 0
})

func askApprovalWindows(ctx context.Context, prompt approvalPrompt) (approvalChoice, error) {
	type result struct {
		choice approvalChoice
		err    error
	}
	decision := make(chan result, 1)
	go func() {
		choice, err := showApprovalDialog(prompt)
		decision <- result{choice, err}
	}()
	select {
	case <-ctx.Done():
		return approvalDeny, ctx.Err()
	case r := <-decision:
		return r.choice, r.err
	}
}

func approvalDialogID(choice approvalChoice) uint16 {
	switch choice {
	case approvalSession:
		return approvalDialogSessionID
	case approvalRemember:
		return approvalDialogRememberID
	default:
		return approvalDialogDenyID
	}
}

func showApprovalDialog(prompt approvalPrompt) (approvalChoice, error) {
	template := approvalDialogTemplate(prompt)
	instance, _, _ := procGetModuleHandleW.Call(0)
	result, _, callErr := procDialogBoxIndirectParamW.Call(
		instance, uintptr(unsafe.Pointer(&template[0])), 0, approvalDialogProc, 0,
	)
	runtime.KeepAlive(template)
	if int32(result) == -1 {
		if callErr != nil && callErr != windows.Errno(0) {
			return approvalDeny, callErr
		}
		return approvalDeny, errors.New("approval dialog failed")
	}
	id := uint16(result)
	for _, choice := range prompt.choices() {
		if id == approvalDialogID(choice) {
			return choice, nil
		}
	}
	return approvalDeny, nil
}

func approvalDialogTemplate(prompt approvalPrompt) []byte {
	const (
		wsPopup      = 0x80000000
		wsCaption    = 0x00c00000
		wsSysMenu    = 0x00080000
		dsModalFrame = 0x00000080
		dsSetFont    = 0x00000040
		dsCenter     = 0x00000800
		wsChild      = 0x40000000
		wsVisible    = 0x10000000
		wsTabStop    = 0x00010000
		bsDefPush    = 0x00000001
		ssNoPrefix   = 0x00000080
		dialogWidth  = 360
		dialogHeight = 128
		margin       = 10
		buttonHeight = 20
		buttonGap    = 5
		buttonWidth  = 110
		buttonTop    = 96
		textTop      = 10
		textHeight   = 81
		staticAtom   = 0x0082
		buttonAtom   = 0x0080
	)

	choices := prompt.choices()
	b := make([]byte, 0, 1024)
	add16 := func(v uint16) { b = binary.LittleEndian.AppendUint16(b, v) }
	add32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	addUTF16 := func(s string) {
		units, _ := windows.UTF16FromString(s)
		for _, unit := range units {
			add16(unit)
		}
	}
	align4 := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}

	// DLGTEMPLATE
	add32(wsPopup | wsCaption | wsSysMenu | dsModalFrame | dsSetFont | dsCenter)
	add32(0)
	add16(uint16(1 + len(choices)))
	add16(0)
	add16(0)
	add16(dialogWidth)
	add16(dialogHeight)
	add16(0) // no menu
	add16(0) // default dialog class
	addUTF16(prompt.Title)
	add16(9) // 9pt font
	addUTF16("Segoe UI")
	align4()

	addItem := func(style, exStyle uint32, id, x, y, cx, cy uint16, classAtom uint16, text string) {
		add32(style)
		add32(exStyle)
		add16(x)
		add16(y)
		add16(cx)
		add16(cy)
		add16(id)
		add16(0xffff)
		add16(classAtom)
		addUTF16(text)
		add16(0) // no creation data
		align4()
	}

	addItem(wsChild|wsVisible|ssNoPrefix, 0, 0,
		margin, textTop, dialogWidth-2*margin, textHeight, staticAtom, prompt.Message)
	for i, choice := range choices {
		style := uint32(wsChild | wsVisible | wsTabStop)
		if choice == prompt.Default {
			style |= bsDefPush
		}
		addItem(style, 0, approvalDialogID(choice),
			uint16(dialogWidth-margin-(len(choices)-i)*(buttonWidth+buttonGap)+buttonGap), buttonTop, buttonWidth, buttonHeight,
			buttonAtom, prompt.label(choice))
	}
	return b
}
