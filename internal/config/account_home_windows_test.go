package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProvisionedProfileUsesTokenHomeAndRestrictsWriters(t *testing.T) {
	const profile = `C:\Users\Customer`
	const account = "S-1-5-21-1837210043-3521163876-2004943915-1002"
	const grant = "(A;OICI;FA;;;" + account + ")"
	const system = "O:SYG:SYD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	user, err := windows.StringToSid(account)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, path, descriptor string
		accept                 bool
	}{
		{"system profile", profile, system + grant, true},
		{"case equivalent", `c:\users\Customer`, system + grant, true},
		{"additional read", profile, system + grant + "(A;;FRFX;;;BU)", true},
		{"capability can traverse and synchronize", profile, system + grant + "(A;;0x00100020;;;S-1-15-3-1)", true},
		{"capability cannot create", profile, system + grant + "(A;;0x00100022;;;S-1-15-3-1)", false},
		{"other home", `C:\Users\Elsewhere`, system + grant, false},
		{"app under profile", profile + `\.vrooli\apps`, system + grant, false},
		{"foreign writer", profile, system + grant + "(A;OICI;FW;;;BU)", false},
		{"foreign delete", profile, system + grant + "(A;;SD;;;WD)", false},
		{"can change permissions", profile, system + grant + "(A;;WD;;;BU)", false},
		{"absent account", profile, system, false},
		{"other owner", profile, "O:BUG:SYD:P" + grant, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(test.descriptor)
			if err != nil {
				t.Fatal(err)
			}
			err = verifyProvisionedProfile(test.path, profile, user, sd)
			if (err == nil) != test.accept {
				t.Fatalf("expected accept=%v, got %v", test.accept, err)
			}
		})
	}
}

func TestOperatorHomePrincipalKeepsOrdinaryOwnersAndRequiresVerifiedSystemProfile(t *testing.T) {
	const account = "sid:S-1-5-21-1837210043-3521163876-2004943915-1002"
	for _, owner := range []string{account, "sid:S-1-5-80-3880718306-3832830129-1677859214-2598158968"} {
		got, err := operatorHomePrincipalForOwner(owner, func() (string, error) {
			t.Fatal("ordinary or delegated service owner requested profile proof")
			return "", nil
		})
		if err != nil || got != owner {
			t.Fatalf("owner %q resolved to %q, %v", owner, got, err)
		}
	}
	got, err := operatorHomePrincipalForOwner(systemPrincipal, func() (string, error) {
		return account, nil
	})
	if err != nil || got != account {
		t.Fatalf("SYSTEM home resolved to %q, %v", got, err)
	}
	if got, err := operatorHomePrincipalForOwner(systemPrincipal, func() (string, error) {
		return "", errors.New("profile mismatch")
	}); err == nil || got != "" {
		t.Fatalf("mismatched profile accepted: %q, %v", got, err)
	}
	for _, principal := range []string{"", systemPrincipal} {
		if got, err := operatorHomePrincipalForOwner(systemPrincipal, func() (string, error) {
			return principal, nil
		}); err == nil || got != "" {
			t.Fatalf("SYSTEM or empty principal accepted: %q, %v", got, err)
		}
	}
}

func TestVerifyAccountHomeRejectsReplacementAndOtherPrincipal(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	current, err := CurrentPrivatePrincipal()
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyAccountHome(dir, info, current); err != nil {
		t.Fatal(err)
	}
	if err := VerifyAccountHome(dir, info, "sid:S-1-5-19"); err == nil {
		t.Fatal("wrong account accepted")
	}
	other := filepath.Join(dir, "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err := VerifyAccountHome(other, info, current); err == nil {
		t.Fatal("replacement accepted")
	}
}
