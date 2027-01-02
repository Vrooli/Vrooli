package passkeys

import (
	"database/sql"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestCredentialBackupFlagsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		value              string
		eligible, backedUp bool
	}{
		{"device_bound", false, false}, {"eligible", true, false}, {"backed_up", true, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			flags := webauthn.CredentialFlags{BackupEligible: tc.eligible, BackupState: tc.backedUp}
			state := backupState(flags)
			if state != tc.value {
				t.Fatalf("stored %q", state)
			}
			var c webauthn.Credential
			restoreBackupFlags(&c, sql.NullString{Valid: true, String: state})
			if c.Flags.BackupEligible != tc.eligible || c.Flags.BackupState != tc.backedUp {
				t.Fatal("registration flags lost")
			}
		})
	}
	var legacy webauthn.Credential
	restoreBackupFlags(&legacy, sql.NullString{})
	if legacy.Flags.BackupEligible || legacy.Flags.BackupState {
		t.Fatal("assumed backup eligibility for an unknown registration")
	}
}
