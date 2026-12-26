package services

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestPopulateSystemDetailsPreservesUnavailableStatesWithoutNumbers(t *testing.T) {
	observedAt := time.Unix(100, 0)
	detailed := &models.DetailedMetrics{}
	disk := &collectors.MetricData{Values: map[string]interface{}{
		"file_descriptors": map[string]interface{}{
			"status": "failed", "reason": "file-nr unreadable", "provenance": "linux procfs",
			"used": 900, "max": 1000, "percent": 90.0,
		},
		"inotify_watchers": map[string]interface{}{
			"supported": true, "status": "stale", "reason": "sample expired", "provenance": "procfs",
			"observed_at": observedAt, "watches_used": 80, "watches_max": 100, "watches_percent": 80.0,
		},
	}}
	populateSystemDetails(detailed, disk)
	fd := detailed.SystemDetails.FileDescriptors
	if fd.Status != "failed" || fd.Reason != "file-nr unreadable" || fd.Used != 0 || fd.Percent != 0 {
		t.Fatalf("failed file descriptor state leaked values: %+v", fd)
	}
	inotify := detailed.SystemDetails.InotifyWatchers
	if inotify == nil || inotify.Status != "stale" || inotify.Reason != "sample expired" || !inotify.ObservedAt.Equal(observedAt) || inotify.WatchesUsed != 0 || inotify.WatchesPercent != 0 {
		t.Fatalf("stale inotify state = %+v", inotify)
	}
}

func TestPopulateSystemDetailsRejectsLegacyStateLessCounters(t *testing.T) {
	detailed := &models.DetailedMetrics{}
	populateSystemDetails(detailed, &collectors.MetricData{Values: map[string]interface{}{
		"file_descriptors": map[string]interface{}{"used": 0, "max": 65536, "percent": 0.0},
		"inotify_watchers": map[string]interface{}{"supported": true, "watches_used": 0, "watches_max": 100, "watches_percent": 0.0},
	}})
	if detailed.SystemDetails.FileDescriptors.Status != "failed" || detailed.SystemDetails.FileDescriptors.Max != 0 {
		t.Fatalf("legacy file descriptor counters inferred measured: %+v", detailed.SystemDetails.FileDescriptors)
	}
	if detailed.SystemDetails.InotifyWatchers == nil || detailed.SystemDetails.InotifyWatchers.Status != "failed" || detailed.SystemDetails.InotifyWatchers.WatchesMax != 0 {
		t.Fatalf("legacy inotify counters inferred measured: %+v", detailed.SystemDetails.InotifyWatchers)
	}
}

func TestPopulateSystemDetailsSuppressesUnsupportedInotifyNumbers(t *testing.T) {
	detailed := &models.DetailedMetrics{}
	populateSystemDetails(detailed, &collectors.MetricData{Values: map[string]interface{}{
		"inotify_watchers": map[string]interface{}{
			"supported": false, "status": "unsupported", "reason": "cannot attribute per-user usage",
			"watches_used": 90, "watches_max": 100, "watches_percent": 90.0,
		},
	}})
	got := detailed.SystemDetails.InotifyWatchers
	if got == nil || got.Status != "unsupported" || got.Supported || got.WatchesUsed != 0 || got.WatchesMax != 0 || got.WatchesPercent != 0 {
		t.Fatalf("unsupported inotify leaked capacity values: %+v", got)
	}
}
