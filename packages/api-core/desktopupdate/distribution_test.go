package desktopupdate

import "testing"

func TestWindowsUpdateOrdering(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.2.0", "1.2.0-rc.1"},
		{"1.2.0-beta.12", "1.2.0-beta.2"},
		{"1.2.10", "1.2.9"},
		{"2.0.0", "1.0.0+build.1"},
	} {
		if !NewerVersion(pair[0], pair[1]) || NewerVersion(pair[1], pair[0]) {
			t.Errorf("expected %q to be newer than %q", pair[0], pair[1])
		}
	}
	for _, version := range []string{"", "1", "1.2", "1.2-alpha.1", "v1.2.3", "1.2.03", " 1.0.0", "1.2.3.4", "unknown"} {
		if ValidVersion(version) || NewerVersion(version, "0.0.0") || NewerVersion("9.0.0", version) {
			t.Errorf("accepted non-installer version %q", version)
		}
	}
	if NewerVersion("1.0.0", "1.0.0") || NewerVersion("1.0.0+build.2", "1.0.0+build.1") {
		t.Error("a rebuild of the same version is not a forward update")
	}
}
