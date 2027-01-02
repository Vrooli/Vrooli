package desktopowner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"golang.org/x/sys/windows/registry"
)

// The preference is per Windows account and scoped to one Bridge pairing.
// Bridge verifies the controller's signature independently on every command.
const (
	PairingEnvironment = "VROOLI_DESKTOP_PAIRING"
	preferences        = `Software\Vrooli\Device Control`
	allowMain          = "AllowMainDisplay"
)

func ValidPairing(id string) bool {
	if len(id) != 2*sha256.Size {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func SharingAllowed(id string) bool {
	if !ValidPairing(id) {
		return false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, preferences, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	saved, _, err := k.GetStringValue(allowMain)
	return err == nil && saved == id
}

func RememberSharing(id string) error {
	if !ValidPairing(id) {
		return errors.New("missing desktop pairing")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, preferences, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(allowMain, id)
}

// Only a local invocation can clear the preference without a pairing ID.
func ForgetSharing(id string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, preferences, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	saved, _, err := k.GetStringValue(allowMain)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil || (id != "" && saved != id) {
		return err
	}
	return k.DeleteValue(allowMain)
}
