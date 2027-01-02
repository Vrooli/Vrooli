package destinations

import (
	"data-backup-manager/internal/destinationreadiness"
	"os"
	"path/filepath"
	"testing"
)

func TestHostMaintenanceScoped(t *testing.T) {
	dir := t.TempDir()
	d := Destination{ID: "target", DeviceIdentity: &destinationreadiness.DeviceIdentity{UUID: "vol"}}
	u := Upkeep{CleanAllowed: HostMaintenancePermission(dir, "vol")}
	check := func(n int) {
		t.Helper()
		if len(u.jobs(d)) != n {
			t.Fatal("unexpected cleanup eligibility")
		}
	}
	check(1)
	p := filepath.Join(dir, "maintenance-destinations")
	if err := os.WriteFile(p, []byte("vol target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(2)
	d.ID = "other"
	check(1)
	d.ID = "target"
	d.DeviceIdentity.UUID = "other"
	check(1)
	d.DeviceIdentity.UUID = "vol"
	if err := os.Rename(p, p+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(p+".old", p); err != nil {
		t.Fatal(err)
	}
	check(1)
}
