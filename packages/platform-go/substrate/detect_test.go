package substrate

import (
	"runtime"
	"testing"
)

func TestDetectReportsPlatformSubstrates(t *testing.T) {
	observations := Detect()
	if len(observations) == 0 || observations[0].ID != string(Native) || !observations[0].Available {
		t.Fatal(observations)
	}
	want := map[string]string{
		string(LinuxKVM): "linux", string(AndroidContainer): "linux", string(WindowsGuest): "linux",
		string(MacOSHost): "darwin", string(MacOSHVF): "darwin", string(WindowsWHPX): "windows",
	}
	for _, o := range observations[1:] {
		if want[o.ID] != runtime.GOOS || o.Name == "" {
			t.Fatalf("unexpected host capability %#v", o)
		}
		delete(want, o.ID)
	}
	for id, platform := range want {
		if platform == runtime.GOOS {
			t.Errorf("missing %s observation", id)
		}
	}
}
