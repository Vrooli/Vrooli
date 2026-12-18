package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"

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
	if managed {
		pairing = os.Getenv(desktopowner.PairingEnvironment)
		if desktopowner.SharingAllowed(pairing) {
			return ctx.Err()
		}
	}
	title, _ := windows.UTF16PtrFromString("Vrooli Device Control")
	message := "Allow your paired Vrooli Bridge to view and control the main screen for this session?\n\nClose the companion window to stop sharing."
	remember := desktopowner.ValidPairing(pairing)
	if remember {
		message = "Allow this paired Vrooli Bridge to view and control your main screen now and on future connections?\n\nThis applies to your unlocked Windows desktop and may reveal private information. Choose Stop sharing in Vrooli to forget this approval. Close the companion window to end just this session."
	}
	text, _ := windows.UTF16PtrFromString(message)
	decision := make(chan bool, 1)
	go func() {
		const yes = 6 // IDYES
		result, err := windows.MessageBox(0, text, title, windows.MB_YESNO|windows.MB_DEFBUTTON2|windows.MB_ICONQUESTION)
		decision <- err == nil && result == yes
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case approved := <-decision:
		if !approved {
			return errors.New("desktop sharing was not approved")
		}
		if ctx.Err() == nil && remember {
			if err := desktopowner.RememberSharing(pairing); err != nil {
				log.Print("Could not save approval. Sharing only for this session.")
			}
		}
		return ctx.Err()
	}
}
