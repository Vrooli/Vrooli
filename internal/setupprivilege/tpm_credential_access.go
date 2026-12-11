package setupprivilege

import (
	"context"
	"fmt"
	"os/user"
	"runtime"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/securestore"
)

// RunSystemTPMCredentialAccess applies the TPM group grant using identity and
// device facts resolved inside the privileged setup worker. The protocol does
// not accept a user, group, executable, or argument list from the caller.
func RunSystemTPMCredentialAccess(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("TPM credential access is unsupported on %s", runtime.GOOS)
	}
	_, group, found := securestore.GrantableTPMDevice()
	if !found {
		return fmt.Errorf("no TPM device is available for group access")
	}
	account := hostreqkit.InvokingUser()
	if account == "" {
		return fmt.Errorf("cannot resolve the invoking setup user for TPM access")
	}
	if _, err := user.Lookup(account); err != nil {
		return fmt.Errorf("resolve invoking setup user for TPM access: %w", err)
	}
	return hostreqkit.RunPrivilegedCommand("ask", "usermod", []string{"-aG", group, account}, hostreqkit.EnsureOptions{
		Context: ctx, SudoMode: "ask",
	})
}
