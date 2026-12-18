package collectors

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseProcMountInfoPreservesFilesystemDeviceAndEscapedPaths(t *testing.T) {
	mounts, err := parseProcMountInfo(strings.NewReader("36 25 8:17 / /media/archive\\040one rw,relatime shared:1 - ext4 /dev/sdb1 rw\n37 25 0:4 / /proc rw,nosuid,nodev - proc proc rw\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 2 || mounts[0].deviceID != "8:17" || mounts[0].mountRoot != "/" || mounts[0].mountPoint != "/media/archive one" || mounts[0].device != "/dev/sdb1" || mounts[0].filesystemType != "ext4" || mounts[1].filesystemType != "proc" {
		t.Fatalf("parsed mounts = %+v", mounts)
	}
}

func TestFormatBytesHumanUsesIECUnitsForBinaryScaling(t *testing.T) {
	for _, test := range []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{1024, "1.0 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
	} {
		if got := formatBytesHuman(test.bytes); got != test.want {
			t.Errorf("formatBytesHuman(%d) = %q, want %q", test.bytes, got, test.want)
		}
	}
}

func TestDiskPartitionsExcludePseudoAndSnapshotMountsBeforeCapacityRead(t *testing.T) {
	mounts := []procMount{
		{device: "root", deviceID: "8:1", mountPoint: RootMountPath(), filesystemType: "ext4"},
		{device: "proc", deviceID: "0:4", mountPoint: "/proc", filesystemType: "proc"},
		{device: "tmpfs", deviceID: "0:5", mountPoint: "/run", filesystemType: "tmpfs"},
		{device: "overlay", deviceID: "0:6", mountPoint: "/container", filesystemType: "overlay"},
		{device: "snapshot", deviceID: "8:1", mountPoint: "/.snapshots/42", filesystemType: "ext4"},
	}
	var reads []string
	rows := diskPartitionsFromMounts(mounts, func(path string) (DiskUsage, error) {
		reads = append(reads, path)
		return DiskUsage{MountPath: path, TotalBytes: 1000, UsedBytes: 300, AvailableBytes: 700, UsedPercent: 30}, nil
	})
	if len(rows) != 1 || rows[0]["mount_point"] != RootMountPath() {
		t.Fatalf("default volume list = %+v, want only the real root filesystem", rows)
	}
	if !reflect.DeepEqual(reads, []string{RootMountPath()}) {
		t.Fatalf("capacity reader called for hidden pseudo/snapshot mounts: %v", reads)
	}
}

func TestDiskPartitionsCollapseBindMountAliasesByDeviceIdentity(t *testing.T) {
	mounts := []procMount{
		{device: "/dev/sdb1", deviceID: "8:17", mountRoot: "/", mountPoint: "/mnt/data-copy", filesystemType: "ext4"},
		{device: "/dev/sdb1", deviceID: "8:17", mountRoot: "/", mountPoint: "/mnt/data", filesystemType: "ext4"},
		{device: "/dev/sdb2", deviceID: "8:18", mountRoot: "/", mountPoint: "/mnt/backup", filesystemType: "ext4"},
	}
	rows := diskPartitionsFromMounts(mounts, func(path string) (DiskUsage, error) {
		return DiskUsage{MountPath: path, TotalBytes: 1000, UsedBytes: 300, AvailableBytes: 700, UsedPercent: 30}, nil
	})
	var paths []string
	for _, row := range rows {
		paths = append(paths, row["mount_point"].(string))
	}
	if !reflect.DeepEqual(paths, []string{"/mnt/backup", "/mnt/data"}) {
		t.Fatalf("deduplicated volume rows = %v", paths)
	}
}

func TestDiskPartitionsKeepDistinctFilesystemRootsOnSameDevice(t *testing.T) {
	mounts := []procMount{
		{device: "/dev/nvme0n1p2", deviceID: "259:2", mountRoot: "/", mountPoint: "/mnt/system", filesystemType: "btrfs"},
		{device: "/dev/nvme0n1p2", deviceID: "259:2", mountRoot: "/@home", mountPoint: "/home", filesystemType: "btrfs"},
		{device: "/dev/nvme0n1p2", deviceID: "259:2", mountRoot: "/@home", mountPoint: "/mnt/home-alias", filesystemType: "btrfs"},
	}
	var reads []string
	rows := diskPartitionsFromMounts(mounts, func(path string) (DiskUsage, error) {
		reads = append(reads, path)
		return DiskUsage{MountPath: path, TotalBytes: 1000, UsedBytes: 300, AvailableBytes: 700, UsedPercent: 30}, nil
	})
	var paths []string
	for _, row := range rows {
		paths = append(paths, row["mount_point"].(string))
	}
	want := []string{"/home", "/mnt/system"}
	if !reflect.DeepEqual(paths, want) || !reflect.DeepEqual(reads, want) {
		t.Fatalf("distinct filesystem roots or bind alias selection incorrect: paths=%v reads=%v, want %v", paths, reads, want)
	}
}

func TestDiskPartitionsProjectMountedVolumesAndKeepRootFirst(t *testing.T) {
	mounts := []procMount{
		{device: "disk-external", mountPoint: "/Volumes/Archive", filesystemType: "exFAT"},
		{device: "root-device", mountPoint: RootMountPath(), filesystemType: "ext4"},
		{device: "disk-duplicate", mountPoint: "/Volumes/Archive"},
		{device: "windows-external", mountPoint: `E:\`},
	}
	rows := diskPartitionsFromMounts(mounts, func(path string) (DiskUsage, error) {
		return DiskUsage{MountPath: path, TotalBytes: 1000, UsedBytes: 300, AvailableBytes: 700, UsedPercent: 30}, nil
	})
	paths := make([]string, 0, len(rows))
	for _, row := range rows {
		paths = append(paths, row["mount_point"].(string))
	}
	want := []string{RootMountPath(), "/Volumes/Archive", `E:\`}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("mounts = %#v, want %#v", paths, want)
	}
	if rows[1]["device"] != "disk-external" || rows[1]["available_bytes"] != int64(700) || rows[1]["filesystem_type"] != "exFAT" {
		t.Fatalf("external mount lost source or capacity: %+v", rows[1])
	}
	if rows[0]["filesystem_type"] != "ext4" {
		t.Fatalf("filesystem type missing from volume row: %+v", rows[0])
	}
}

func TestDiskPartitionsKeepFailedMountExplicitWithoutCapacityNumbers(t *testing.T) {
	mounts := []procMount{{device: "offline-volume", mountPoint: "/Volumes/Offline"}}
	rows := diskPartitionsFromMounts(mounts, func(string) (DiskUsage, error) {
		return DiskUsage{}, errors.New("filesystem is not responding")
	})
	if len(rows) != 1 || rows[0]["status"] != "failed" || rows[0]["reason"] == "" || rows[0]["provenance"] == "" || rows[0]["observed_at"] == nil {
		t.Fatalf("failed mount was dropped or lacks evidence: %+v", rows)
	}
	for _, key := range []string{"total", "used_bytes", "available_bytes", "use_percent"} {
		if _, present := rows[0][key]; present {
			t.Fatalf("failed mount exposes numeric %s: %+v", key, rows[0])
		}
	}
}

func TestDiskPartitionsPreserveEnumerationFailureWithoutAbortingOtherMounts(t *testing.T) {
	mounts := []procMount{
		{device: "volume-unknown", mountPoint: `\\?\Volume{offline}\`, filesystemType: "NTFS", status: "failed", reason: "mount path lookup denied", provenance: "Windows volume path lookup"},
		{device: "disk-ok", mountPoint: "/data"},
	}
	rows := diskPartitionsFromMounts(mounts, func(path string) (DiskUsage, error) {
		if path != "/data" {
			t.Fatalf("failed enumeration row reached filesystem reader: %s", path)
		}
		return DiskUsage{MountPath: path, TotalBytes: 1000, UsedBytes: 100, AvailableBytes: 900, UsedPercent: 10}, nil
	})
	if len(rows) != 2 {
		t.Fatalf("partial volume inventory = %+v", rows)
	}
	var failed, measured map[string]interface{}
	for _, row := range rows {
		if row["status"] == "failed" {
			failed = row
		} else if row["status"] == "measured" {
			measured = row
		}
	}
	if failed == nil || failed["reason"] != "mount path lookup denied" || failed["provenance"] != "Windows volume path lookup" || failed["filesystem_type"] != "NTFS" {
		t.Fatalf("failed volume enumeration was lost: %+v", rows)
	}
	if measured == nil || measured["mount_point"] != "/data" {
		t.Fatalf("healthy mount was hidden by sibling enumeration failure: %+v", rows)
	}
}
