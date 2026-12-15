package convert

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestSystemHealthProtoPreservesDiskSignalStatesAndSources(t *testing.T) {
	at := time.Unix(100, 0)
	got := systemHealthToProto(models.SystemHealth{
		FileDescriptors: models.FileDescriptorInfo{
			Status: "measured", Provenance: "linux procfs", ObservedAt: at,
			Used: 80, Max: 100, Percent: 80,
		},
		InotifyWatchers: &models.InotifyWatcherInfo{
			Supported: true, Status: "stale", Reason: "inventory expired",
			Provenance: "Linux inotify limits + /proc/*/fdinfo", ObservedAt: at,
		},
	})
	if got.FileDescriptors.Status != "measured" || got.FileDescriptors.Provenance != "linux procfs" || !got.FileDescriptors.ObservedAt.AsTime().Equal(at) {
		t.Fatalf("file descriptor proto = %+v", got.FileDescriptors)
	}
	if got.InotifyWatchers.Status != "stale" || got.InotifyWatchers.Reason != "inventory expired" || got.InotifyWatchers.Provenance == "" || !got.InotifyWatchers.ObservedAt.AsTime().Equal(at) {
		t.Fatalf("inotify proto = %+v", got.InotifyWatchers)
	}
}
