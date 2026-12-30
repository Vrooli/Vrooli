package privatepath

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestImplicitWindowsOwnerIsEffectiveUserAtCreation(t *testing.T) {
	user, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Policy{{}, {NoInherit: true}} {
		sd, err := p.WindowsDescriptor()
		if err != nil {
			t.Fatal(err)
		}
		owner, defaulted, err := sd.Owner()
		if err != nil || defaulted || owner == nil || !owner.Equals(user.User.Sid) {
			t.Fatalf("expected the current account to be the explicit owner, defaulted=%t err=%v", defaulted, err)
		}
		if err := p.verifyWindowsAccess(sd, user.User.Sid.String(), "", !p.NoInherit); err != nil {
			t.Fatal(err)
		}
	}
}

// Construct descriptors in memory. Altering an actual account or directory
// is unnecessary, and an emulated filesystem may normalize the foreign ACE.
func TestWindowsStorageAccessPolicy(t *testing.T) {
	const user = "S-1-5-21-1-2-3-1001"
	const owner = "O:" + user + "D:P"
	const allow = "(A;OICI;FA;;;" + user + ")"
	const system = "(A;OICI;FA;;;SY)"
	for _, tc := range []struct {
		name, descriptor string
		accept           bool
	}{
		{"private", owner + allow + system, true},
		{"unexpected read", owner + allow + system + "(A;OICI;FR;;;WD)", false},
		{"unexpected account", owner + allow + system + "(A;OICI;FR;;;S-1-5-21-1-2-3-1002)", false},
		{"different owner", "O:SYD:P" + allow + system, false},
		{"files uncovered", owner + "(A;CI;FA;;;" + user + ")" + system, false},
		{"directories uncovered", owner + "(A;OI;FA;;;" + user + ")" + system, false},
		{"system only", owner + system, false},
		{"foreign owner", "O:S-1-5-21-1-2-3-1002D:P" + allow + system, false},
		{"administrators group owner", "O:BAD:P" + allow + system, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if err := (Policy{}).verifyWindowsAccess(sd, user, "", true); (err == nil) != tc.accept {
				t.Fatal("wrong ACL decision", err)
			}
		})
	}
}
