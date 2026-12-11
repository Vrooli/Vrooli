//go:build windows

package resources

import (
	"os"

	platform "github.com/vrooli/platform-go"
)

func openRGBNativeOperatorPrincipal() (string, error) {
	security, err := platform.ProcessSecurity(os.Getpid())
	if err != nil {
		return "", err
	}
	return "sid:" + security.Principal, nil
}
