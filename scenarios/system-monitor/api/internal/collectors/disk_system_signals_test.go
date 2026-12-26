package collectors

import (
	"os"
	"testing"
	"time"
)

func TestLinuxFileDescriptorUsageUsesAllocatedMinusUnused(t *testing.T) {
	observedAt := time.Unix(100, 0)
	files := map[string]string{
		"/proc/sys/fs/file-nr":  "100 20 999",
		"/proc/sys/fs/file-max": "1000\n",
	}
	read := func(path string) ([]byte, error) {
		value, ok := files[path]
		if !ok {
			return nil, os.ErrNotExist
		}
		return []byte(value), nil
	}
	got := linuxFileDescriptorUsage(read, observedAt)
	if got["status"] != "measured" || got["used"] != 80 || got["max"] != 1000 || got["percent"] != 8.0 {
		t.Fatalf("file descriptor reading = %#v", got)
	}
	if got["observed_at"] != observedAt || got["provenance"] == "" {
		t.Fatalf("file descriptor witness = %#v", got)
	}
}

func TestLinuxFileDescriptorUsageFailsClosedOnMissingOrInvalidInputs(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
	}{
		{name: "missing file-nr", files: map[string]string{"/proc/sys/fs/file-max": "1000"}},
		{name: "malformed file-nr", files: map[string]string{"/proc/sys/fs/file-nr": "100 20", "/proc/sys/fs/file-max": "1000"}},
		{name: "unused exceeds allocated", files: map[string]string{"/proc/sys/fs/file-nr": "20 100 0", "/proc/sys/fs/file-max": "1000"}},
		{name: "used exceeds max", files: map[string]string{"/proc/sys/fs/file-nr": "100 0 1000", "/proc/sys/fs/file-max": "50"}},
		{name: "missing max", files: map[string]string{"/proc/sys/fs/file-nr": "100 20 999"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			read := func(path string) ([]byte, error) {
				value, ok := test.files[path]
				if !ok {
					return nil, os.ErrNotExist
				}
				return []byte(value), nil
			}
			got := linuxFileDescriptorUsage(read, time.Unix(100, 0))
			if got["status"] != "failed" {
				t.Fatalf("invalid descriptor evidence = %#v, want failed", got)
			}
			for _, key := range []string{"used", "max", "percent", "observed_at"} {
				if _, present := got[key]; present {
					t.Errorf("failed reading exposes %s=%v", key, got[key])
				}
			}
		})
	}
}

func TestLinuxInotifyUsageRefusesUntrustworthyPerUserRatios(t *testing.T) {
	original := collectorOS
	collectorOS = "linux"
	t.Cleanup(func() { collectorOS = original })

	got := NewDiskCollector().getInotifyStats()
	if got["status"] != "unsupported" || got["supported"] != false {
		t.Fatalf("inotify attribution state = %#v", got)
	}
	for _, key := range []string{"watches_used", "watches_max", "watches_percent", "instances_used", "instances_max", "instances_percent", "observed_at"} {
		if _, present := got[key]; present {
			t.Errorf("untrustworthy inotify inventory emitted %s=%v", key, got[key])
		}
	}
}

func TestInotifyUnsupportedStateHasNoNumericPlaceholders(t *testing.T) {
	original := collectorOS
	collectorOS = "darwin"
	t.Cleanup(func() { collectorOS = original })
	got := NewDiskCollector().getInotifyStats()
	if got["status"] != "unsupported" || got["supported"] != false {
		t.Fatalf("inotify unsupported state = %#v", got)
	}
	for _, key := range []string{"watches_used", "watches_max", "watches_percent", "instances_used", "instances_max", "instances_percent"} {
		if _, present := got[key]; present {
			t.Errorf("unsupported inotify emitted %s=%v", key, got[key])
		}
	}
}
