package collectors

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// DiskCollector collects disk metrics
type DiskCollector struct {
	BaseCollector
}

// NewDiskCollector creates a new disk collector
func NewDiskCollector() *DiskCollector {
	return &DiskCollector{BaseCollector: NewBaseCollector("disk", 30*time.Second)}
}

// Collect gathers disk metrics
func (c *DiskCollector) Collect(ctx context.Context) (*MetricData, error) {
	diskUsage := c.getDiskUsage()
	fileDescriptors := c.getFileDescriptors()
	inotifyStats := c.getInotifyStats()

	return &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     time.Now(),
		Type:          "disk",
		Values: map[string]interface{}{
			"usage":            diskUsage,
			"file_descriptors": fileDescriptors,
			"inotify_watchers": inotifyStats,
		},
		Tags: map[string]string{
			"os":     collectorOS,
			"source": "native filesystem statistics",
		},
	}, nil
}

// getDiskUsage returns disk usage information
func (c *DiskCollector) getDiskUsage() map[string]interface{} {
	measured, err := ReadDiskUsage(RootMountPath())
	if err != nil || measured.TotalBytes <= 0 {
		reason := "disk usage could not be measured"
		if err != nil {
			reason = err.Error()
		}
		return map[string]interface{}{
			"status": "failed", "reason": reason,
			"provenance": "native filesystem statistics",
		}
	}
	return diskUsageObservation(measured, time.Now())
}

func diskUsageObservation(measured DiskUsage, observedAt time.Time) map[string]interface{} {
	return map[string]interface{}{
		"total":     measured.TotalBytes,
		"used":      measured.UsedBytes,
		"available": measured.AvailableBytes,
		"percent":   measured.UsedPercent,
		"status":    "measured", "reason": "",
		"provenance": "native filesystem statistics", "observed_at": observedAt,
	}
}

// getFileDescriptors returns file descriptor usage
func (c *DiskCollector) getFileDescriptors() map[string]interface{} {
	return platformFileDescriptorUsage()
}

func linuxFileDescriptorUsage(readFile func(string) ([]byte, error), observedAt time.Time) map[string]interface{} {
	fileNRPath, fileMaxPath := linuxFileDescriptorPaths()
	const source = "linux /proc/sys/fs/file-nr + /proc/sys/fs/file-max"
	failed := func(reason string) map[string]interface{} {
		return map[string]interface{}{"status": "failed", "reason": reason, "provenance": source}
	}
	fileNR, err := readFile(fileNRPath)
	if err != nil {
		return failed("read /proc/sys/fs/file-nr: " + err.Error())
	}
	fields := strings.Fields(string(fileNR))
	if len(fields) != 3 {
		return failed("/proc/sys/fs/file-nr must contain allocated, unused, and maximum counts")
	}
	allocated, errAllocated := strconv.ParseUint(fields[0], 10, 64)
	unused, errUnused := strconv.ParseUint(fields[1], 10, 64)
	if errAllocated != nil || errUnused != nil || unused > allocated {
		return failed("/proc/sys/fs/file-nr contains invalid descriptor counts")
	}
	maximumBytes, err := readFile(fileMaxPath)
	if err != nil {
		return failed("read /proc/sys/fs/file-max: " + err.Error())
	}
	maximum, err := strconv.ParseUint(strings.TrimSpace(string(maximumBytes)), 10, 64)
	used := allocated - unused
	maxInt := uint64(^uint(0) >> 1)
	if err != nil || maximum == 0 || used > maximum || used > maxInt || maximum > maxInt {
		return failed("Linux file descriptor counts are inconsistent or outside supported bounds")
	}
	if observedAt.IsZero() || observedAt.After(time.Now().Add(time.Second)) {
		return failed("Linux file descriptor observation has an invalid timestamp")
	}
	return map[string]interface{}{
		"used": int(used), "max": int(maximum), "percent": float64(used) / float64(maximum) * 100,
		"status": "measured", "reason": "", "provenance": source, "observed_at": observedAt,
	}
}

// getInotifyStats refuses the inotify usage ratio until it can attribute
// kernel-owned instances and watches to the UID that owns each inotify group.
// Summing visible process descriptors double-counts shared descriptors and
// comparing that sum to max_user_* (per UID) can report a false percentage.
func (c *DiskCollector) getInotifyStats() map[string]interface{} {
	if collectorOS != "linux" {
		return map[string]interface{}{"supported": false, "status": "unsupported", "reason": "inotify is Linux-specific", "provenance": "platform backend"}
	}
	return map[string]interface{}{
		"supported": false, "status": "unsupported",
		"reason":     "per-user inotify limits cannot be matched reliably to unique kernel-owned instances in this collector",
		"provenance": "Linux max_user_* limits and /proc fdinfo do not expose sufficient owner identity",
	}
}

func cloneMap(source map[string]interface{}) map[string]interface{} {
	if source == nil {
		return map[string]interface{}{}
	}
	clone := make(map[string]interface{}, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

// DiskInventory keeps scan boundaries separate from user-visible volumes.
// A filtered pseudo filesystem, bind alias or snapshot still ends a walk.
type DiskInventory struct {
	Partitions []map[string]interface{}
	MountPaths []string
}

func GetDiskInventory() (DiskInventory, error) {
	mounts, err := readPlatformMounts()
	if err != nil {
		return DiskInventory{}, err
	}
	return diskInventory(mounts, ReadDiskUsage), nil
}

func diskInventory(mounts []procMount, readUsage func(string) (DiskUsage, error)) DiskInventory {
	inventory := DiskInventory{Partitions: diskPartitionsFromMounts(mounts, readUsage)}
	for _, mount := range mounts {
		if mount.mountPoint != "" {
			inventory.MountPaths = append(inventory.MountPaths, mount.mountPoint)
		}
	}
	return inventory
}

func diskPartitionsFromMounts(mounts []procMount, readUsage func(string) (DiskUsage, error)) []map[string]interface{} {
	partitions := make([]map[string]interface{}, 0, len(mounts))
	seen := make(map[string]struct{}, len(mounts))
	ordered := append([]procMount(nil), mounts...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].mountPoint == RootMountPath() {
			return ordered[j].mountPoint != RootMountPath()
		}
		if ordered[j].mountPoint == RootMountPath() {
			return false
		}
		if len(ordered[i].mountPoint) != len(ordered[j].mountPoint) {
			return len(ordered[i].mountPoint) < len(ordered[j].mountPoint)
		}
		return ordered[i].mountPoint < ordered[j].mountPoint
	})
	for _, mount := range ordered {
		if mount.mountPoint == "" {
			continue
		}
		if isPseudoFilesystem(mount.filesystemType) || isSnapshotMount(mount) {
			continue
		}
		if _, exists := seen[mount.mountPoint]; exists {
			continue
		}
		seen[mount.mountPoint] = struct{}{}
		identity := mount.deviceID
		if mount.mountRoot != "" {
			// A single block device can expose distinct filesystem roots (for
			// example, Btrfs subvolumes). Collapse bind aliases only when both
			// the device and mounted root match.
			identity += "\x00" + mount.mountRoot
		} else if identity == "" {
			identity = mount.device
		}
		if identity != "" {
			key := "device:" + identity
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
		}
		provenance := mount.provenance
		if provenance == "" {
			provenance = "native filesystem statistics"
		}
		if mount.status != "" && mount.status != "measured" {
			partitions = append(partitions, map[string]interface{}{
				"device": mount.device, "mount_point": mount.mountPoint, "filesystem_type": mount.filesystemType,
				"status": mount.status, "reason": mount.reason,
				"provenance": provenance, "observed_at": time.Now(),
			})
			continue
		}
		measured, err := readUsage(mount.mountPoint)
		if err == nil && measured.TotalBytes <= 0 {
			err = fmt.Errorf("filesystem returned non-positive total capacity %d", measured.TotalBytes)
		}
		if err != nil {
			partitions = append(partitions, map[string]interface{}{
				"device": mount.device, "mount_point": mount.mountPoint, "filesystem_type": mount.filesystemType,
				"status": "failed", "reason": err.Error(),
				"provenance": provenance, "observed_at": time.Now(),
			})
			continue
		}

		partitions = append(partitions, map[string]interface{}{
			"device":          mount.device,
			"filesystem_type": mount.filesystemType,
			"size_bytes":      measured.TotalBytes,
			"size_human":      formatBytesHuman(measured.TotalBytes),
			"used_bytes":      measured.UsedBytes,
			"used_human":      formatBytesHuman(measured.UsedBytes),
			"available_bytes": measured.AvailableBytes,
			"available_human": formatBytesHuman(measured.AvailableBytes),
			"use_percent":     measured.UsedPercent,
			"mount_point":     mount.mountPoint,
			"status":          "measured", "reason": "",
			"provenance": provenance, "observed_at": time.Now(),
		})
	}
	sort.Slice(partitions, func(i, j int) bool {
		iRoot := partitions[i]["mount_point"] == RootMountPath()
		jRoot := partitions[j]["mount_point"] == RootMountPath()
		if iRoot != jRoot {
			return iRoot
		}
		return partitions[i]["mount_point"].(string) < partitions[j]["mount_point"].(string)
	})
	return partitions
}

type procMount struct {
	device, deviceID, mountRoot, mountPoint, filesystemType, status, reason, provenance string
}

func parseProcMountInfo(reader io.Reader) ([]procMount, error) {
	var mounts []procMount
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if separator < 6 || len(fields) < separator+4 {
			continue
		}
		mounts = append(mounts, procMount{
			deviceID:       fields[2],
			mountRoot:      unescapeProcMount(fields[3]),
			mountPoint:     unescapeProcMount(fields[4]),
			filesystemType: fields[separator+1],
			device:         unescapeProcMount(fields[separator+2]),
		})
	}
	return mounts, scanner.Err()
}

var pseudoFilesystemTypes = map[string]struct{}{
	"autofs": {}, "binfmt_misc": {}, "bpf": {}, "cgroup": {}, "cgroup2": {},
	"configfs": {}, "debugfs": {}, "devfs": {}, "devpts": {}, "devtmpfs": {},
	"efivarfs": {}, "fdesc": {}, "fusectl": {}, "hugetlbfs": {}, "kernfs": {},
	"fuse.lxcfs": {}, "lxcfs": {}, "mqueue": {}, "nsfs": {}, "overlay": {}, "pstore": {}, "proc": {},
	"procfs": {}, "ramfs": {}, "rpc_pipefs": {}, "securityfs": {}, "squashfs": {},
	"sysfs": {}, "tmpfs": {}, "tracefs": {},
}

func isPseudoFilesystem(filesystemType string) bool {
	_, excluded := pseudoFilesystemTypes[strings.ToLower(strings.TrimSpace(filesystemType))]
	return excluded
}

func isSnapshotMount(mount procMount) bool {
	for _, path := range []string{mount.mountPoint, mount.mountRoot} {
		parts := strings.Split(strings.ToLower(path), "/")
		for i, part := range parts {
			if part == ".snapshot" || part == ".snapshots" || (part == "snapshot" && i > 0 && parts[i-1] == ".zfs") {
				return true
			}
		}
	}
	return false
}

func unescapeProcMount(value string) string {
	replacer := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return replacer.Replace(value)
}

func formatBytesHuman(bytesValue int64) string {
	if bytesValue <= 0 {
		return "0 B"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	value := float64(bytesValue)
	index := 0
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	if index == 0 {
		return fmt.Sprintf("%d %s", bytesValue, units[index])
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", value, units[index])
	}
	return fmt.Sprintf("%.1f %s", value, units[index])
}

// The root separator belongs to the first component, including on /.
func directoryDepth(root, path string) int {
	relative := strings.TrimPrefix(path, strings.TrimSuffix(root, string(filepath.Separator)))
	return strings.Count(relative, string(filepath.Separator))
}

// GetLargestDirectories returns the heaviest directories inside mount up to
// the specified depth, excluding nested mounts and honoring cancellation.
func GetLargestDirectories(ctx context.Context, mount string, depth, limit int, excludedMounts []string) ([]models.DiskUsageEntry, error) {
	entries := []models.DiskUsageEntry{}
	if collectorOS != "linux" {
		return entries, nil
	}
	if mount == "" {
		mount = "/"
	}
	if depth <= 0 {
		depth = 2
	}
	if limit <= 0 {
		limit = 8
	}
	sizes := map[string]int64{}
	root := filepath.Clean(mount)
	excluded := excludedMountSet(root, excludedMounts)
	skipped := 0
	var firstSkipped error
	recordSkipped := func(err error) {
		skipped++
		if firstSkipped == nil {
			firstSkipped = err
		}
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			recordSkipped(walkErr)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if excluded[path] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if directoryDepth(root, path) > depth {
				return filepath.SkipDir
			}
			return nil
		}
		info, e := d.Info()
		if e != nil {
			recordSkipped(e)
			return nil
		}
		for dir := filepath.Dir(path); strings.HasPrefix(dir, root); dir = filepath.Dir(dir) {
			sizes[dir] += info.Size()
			if dir == root {
				break
			}
		}
		return nil
	})
	if err != nil {
		return entries, err
	}
	for path, size := range sizes {
		if path != root {
			entries = append(entries, models.DiskUsageEntry{Path: path, SizeBytes: size, SizeHuman: formatBytesHuman(size), Category: "directory"})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].SizeBytes > entries[j].SizeBytes })
	if len(entries) > limit {
		entries = entries[:limit]
	}
	if skipped > 0 {
		return entries, fmt.Errorf("directory attribution skipped %d unreadable paths: %w", skipped, firstSkipped)
	}
	return entries, nil
}

// GetLargestFiles returns the largest files within a mount point (size
// threshold 50 MiB), excluding nested mounts and honoring cancellation.
func GetLargestFiles(ctx context.Context, mount string, limit int, excludedMounts []string) ([]models.DiskUsageEntry, error) {
	entries := []models.DiskUsageEntry{}
	if collectorOS != "linux" {
		return entries, nil
	}
	if mount == "" {
		mount = "/"
	}
	if limit <= 0 {
		limit = 8
	}
	root := filepath.Clean(mount)
	excluded := excludedMountSet(root, excludedMounts)
	skipped := 0
	var firstSkipped error
	recordSkipped := func(err error) {
		skipped++
		if firstSkipped == nil {
			firstSkipped = err
		}
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			recordSkipped(walkErr)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if excluded[path] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			recordSkipped(e)
			return nil
		}
		if info.Size() > 50*1024*1024 {
			entries = append(entries, models.DiskUsageEntry{Path: path, SizeBytes: info.Size(), SizeHuman: formatBytesHuman(info.Size()), Category: "file"})
		}
		return nil
	})
	if err != nil {
		return entries, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].SizeBytes > entries[j].SizeBytes })
	if len(entries) > limit {
		entries = entries[:limit]
	}
	if skipped > 0 {
		return entries, fmt.Errorf("largest-file attribution skipped %d unreadable paths: %w", skipped, firstSkipped)
	}
	return entries, nil
}

func excludedMountSet(root string, mounts []string) map[string]bool {
	excluded := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		clean := filepath.Clean(mount)
		rel, err := filepath.Rel(root, clean)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		excluded[clean] = true
	}
	return excluded
}
