package deliveryramp

import (
	"slices"
	"strings"
	"testing"
)

func TestProfileDrivesDesktopRelease(t *testing.T) {
	for _, row := range []struct {
		id, format, signer string
		ok                 bool
	}{
		{"win-x64", "nsis", "authenticode:" + strings.Repeat("C", 40), true},
		{"windows-amd64", "nsis", "authenticode:" + strings.Repeat("1", 40), true},
		{"linux-x64", "appimage", "gpg:" + strings.Repeat("5", 64), true},
		{"linux-x64", "nsis", "authenticode:" + strings.Repeat("1", 40), false},
		{"win-x64", "nsis", "gpg:" + strings.Repeat("C", 40), false},
		{"win-x64", "nsis", "authenticode:1234", false},
		{"windows-arm64", "nsis", "authenticode:" + strings.Repeat("C", 40), false},
		{"windows/x64", "nsis", "authenticode:" + strings.Repeat("C", 40), false},
	} {
		target, err := DesktopRelease(row.id, row.format)
		if (err == nil && target.ValidateSigner(row.signer) == nil) != row.ok {
			t.Errorf("invalid result for %v", row)
		}
	}
	scopes := []string{"current-user", "all-users"}
	canonical, err := CanonicalInstallationScopes("windows", scopes)
	if err != nil || !slices.Equal(canonical, []string{"all-users", "current-user"}) || scopes[0] != "current-user" {
		t.Fatal(canonical, err)
	}
	for _, invalid := range [][]string{nil, {"all-users", "all-users"}, {"personal"}} {
		if _, err := CanonicalInstallationScopes("windows", invalid); err == nil {
			t.Errorf("accepted invalid policy %v", invalid)
		}
	}
	if _, err := CanonicalInstallationScopes("linux", scopes); err == nil {
		t.Error("accepted Windows scope on Linux")
	}
}
func TestWindowsSignerRequiresPinnedStoreIdentityAndTimestamp(t *testing.T) {
	thumb := strings.Repeat("cd", 20)
	for _, policy := range []struct {
		source, key, algorithm, server string
		dual, ok                       bool
	}{
		{"store", thumb, "sha256", "https://tsa.invalid", false, true},
		{"store", thumb, "sha1", "https://tsa.invalid", false, false},
		{"file", thumb, "sha256", "https://tsa.invalid", false, false},
		{"store", thumb, "sha256", "", false, false},
		{"store", thumb, "sha256", "https://tsa.invalid", true, false},
		{"store", thumb[:30], "sha256", "https://tsa.invalid", false, false},
	} {
		signer, err := WindowsStoreSigner(policy.source, policy.key, policy.algorithm, policy.server, policy.dual)
		if (err == nil) != policy.ok || (policy.ok && signer != "authenticode:"+strings.ToUpper(thumb)) {
			t.Errorf("unexpected policy result: %v %v", signer, err)
		}
	}
}
