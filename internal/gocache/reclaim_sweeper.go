package gocache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (s *sweeper) lockExclusive() (bool, error) {
	wait := time.Millisecond
	limit := s.now().Add(30 * time.Second)
	if !s.deadline.IsZero() && s.deadline.Before(limit) {
		limit = s.deadline
	}
	for {
		acquired, err := tryLock(s.state.coord, true)
		if err != nil || acquired {
			return acquired, err
		}
		if !s.now().Before(limit) {
			return false, nil
		}
		time.Sleep(wait)
		wait = min(wait*2, 50*time.Millisecond)
	}
}

func unmediatedReason(report AuditReport) string {
	first := report.Unmediated[0]
	reason := fmt.Sprintf("%d go command(s) may use the store outside the protocol; pid %d: %s", len(report.Unmediated), first.PID, first.Reason)
	if first.Command != "" {
		reason += " (" + first.Command + ")"
	}
	return reason
}

// auditStore runs a one-off audit and reports why reclaim must wait, if it
// must.
func auditStore(store Store, program string, now func() time.Time) (string, *AuditReport) {
	audit, err := newStoreAuditor(store, program, now)
	if err != nil {
		return err.Error(), nil
	}
	report, err := audit.run()
	if err != nil {
		return "go-command audit failed: " + err.Error(), &report
	}
	if !report.Clear() {
		return unmediatedReason(report), &report
	}
	return "", &report
}

type bucket struct {
	bytes   int64
	entries int
}

type storeScan struct {
	bytes   int64
	entries int
	buckets []bucket // index = age / bucketWidth
}

func scanStore(store Store, now func() time.Time, alternate bool) (storeScan, error) {
	at := now()
	scan := storeScan{buckets: make([]bucket, int(maxBucketAge/bucketWidth)+1)}
	for shard := range shardCount {
		dir := filepath.Join(store.Root, shardName(byte(shard)))
		entries, err := readCacheShard(dir, alternate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return storeScan{}, fmt.Errorf("list cache shard %s: %w", shardName(byte(shard)), err)
		}
		for _, entry := range entries {
			if _, _, ok := parseEntryName(entry.Name()); !ok {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			size := treeBytes(filepath.Join(dir, entry.Name()), info)
			index := min(max(int(at.Sub(info.ModTime())/bucketWidth), 0), len(scan.buckets)-1)
			scan.buckets[index].bytes += size
			scan.buckets[index].entries++
			scan.bytes += size
			scan.entries++
		}
	}
	return scan, nil
}

func readCacheShard(dir string, alternate bool) ([]os.DirEntry, error) {
	if alternate {
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("alternate cache shard is not a real directory: %s", dir)
		}
	}
	return os.ReadDir(dir)
}

// cutoff finds the newest last-use time such that removing every entry used
// at or before it brings the store within budget, never reaching into the
// minimum idle window. It reports false when nothing needs removing.
func (s storeScan) cutoff(now time.Time, policy Policy) (time.Time, int64, int, bool) {
	excess := s.bytes - policy.BudgetBytes
	if excess <= 0 {
		return time.Time{}, 0, 0, false
	}
	if policy.TrimToBytes > 0 {
		excess = s.bytes - policy.TrimToBytes
	}
	floor := int((policy.MinIdle + bucketWidth - 1) / bucketWidth)
	var bytes int64
	entries, chosen := 0, -1
	for index := len(s.buckets) - 1; index >= floor; index-- {
		if s.buckets[index].entries == 0 {
			continue
		}
		bytes += s.buckets[index].bytes
		entries += s.buckets[index].entries
		chosen = index
		if bytes >= excess {
			break
		}
	}
	if chosen < 0 {
		return time.Time{}, 0, 0, false
	}
	return now.Add(-time.Duration(chosen) * bucketWidth), bytes, entries, true
}

// treeBytes sizes a cache entry; native executable-cache entries are
// directories.
func treeBytes(path string, info os.FileInfo) int64 {
	if !info.IsDir() {
		return allocatedBytes(info)
	}
	var total int64
	_ = filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if child, err := entry.Info(); err == nil {
			total += allocatedBytes(child)
		}
		return nil
	})
	return total
}

func encodeToken(storeID string, cutoff, scannedAt time.Time) string {
	return fmt.Sprintf("v1.%s.%d.%d", storeID, cutoff.UnixNano(), scannedAt.UnixNano())
}

func decodeToken(token string) (string, time.Time, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "v1" || parts[1] == "" {
		return "", time.Time{}, errors.New("malformed plan token")
	}
	cutoff, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return "", time.Time{}, errors.New("malformed plan token")
	}
	if _, err := strconv.ParseInt(parts[3], 10, 64); err != nil {
		return "", time.Time{}, errors.New("malformed plan token")
	}
	return parts[1], time.Unix(0, cutoff), nil
}

func clock(now func() time.Time) func() time.Time {
	if now == nil {
		return time.Now
	}
	return now
}
