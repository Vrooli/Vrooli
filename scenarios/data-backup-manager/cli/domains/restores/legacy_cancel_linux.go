//go:build linux

package restores

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	legacyWriterGrace = 5 * time.Second
	legacyWriterWait  = 10 * time.Minute
)

type legacyWriter struct {
	APIPID      int    `json:"api_pid"`
	ResourcePID int    `json:"resource_pid"`
	KopiaPID    int    `json:"kopia_pid"`
	KopiaStart  uint64 `json:"kopia_start_ticks"`
	Repo        string `json:"repository"`
	Snapshot    string `json:"snapshot_id"`
	Scratch     string `json:"scratch_path"`
}

type procSnapshot struct {
	PID, PPID, PGID int
	StartTicks      uint64
	State, Exe      string
	Args            []string
}

// cancelLegacyScratchWriter stops exactly the Kopia leaf owned by a legacy
// resource-kopia restore worker. It never signals the shared API process group
// or the resource-kopia/API parents. The old worker remains responsible for
// scratch cleanup and the terminal restore write; this function only returns
// success after the caller observes that terminal result and cleanup.
func cancelLegacyScratchWriter(ctx context.Context, apiPID int, restoreID, snapshotID, repoName, expectedTarget, receiptPath, reason string, terminal func(context.Context) (bool, error)) (legacyWriter, bool, error) {
	if apiPID < 2 || restoreID == "" || snapshotID == "" || repoName == "" || reason == "" || receiptPath == "" {
		return legacyWriter{}, false, fmt.Errorf("legacy cancellation requires API PID, restore identity, repository, reason and receipt path")
	}
	writer, err := locateLegacyScratchWriter("/proc", apiPID, restoreID, snapshotID, repoName, expectedTarget)
	if err != nil {
		return legacyWriter{}, false, err
	}
	receipt, err := os.OpenFile(receiptPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return legacyWriter{}, false, fmt.Errorf("create cancellation receipt without overwriting: %w", err)
	}
	defer receipt.Close()
	writeEvent := func(event string) error {
		row := map[string]any{"at": time.Now().UTC().Format(time.RFC3339Nano), "event": event, "restore_id": restoreID, "reason": reason, "writer": writer}
		if err := json.NewEncoder(receipt).Encode(row); err != nil {
			return err
		}
		if err := receipt.Sync(); err != nil {
			return err
		}
		return nil
	}
	if err := writeEvent("validated_exact_legacy_scratch_writer"); err != nil {
		return writer, false, err
	}
	fd, err := unix.PidfdOpen(writer.KopiaPID, 0)
	if err != nil {
		return writer, false, fmt.Errorf("open pinned Kopia process handle: %w", err)
	}
	defer unix.Close(fd)
	current, err := readProcSnapshot("/proc", writer.KopiaPID)
	if err != nil || current.StartTicks != writer.KopiaStart || current.PPID != writer.ResourcePID || !matchesKopia(current, writer.Snapshot, writer.Scratch, writer.Repo) {
		return writer, false, fmt.Errorf("Kopia process identity changed before cancellation; no signal sent")
	}
	if err := writeEvent("sending_sigterm_to_pinned_kopia_pid_only"); err != nil {
		return writer, false, err
	}
	if err := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); err != nil && !errors.Is(err, syscall.ESRCH) {
		return writer, false, fmt.Errorf("signal exact Kopia process: %w", err)
	}
	if !waitPidfd(ctx, fd, legacyWriterGrace) {
		if err := writeEvent("grace_expired_escalating_sigkill_to_same_pinned_pid"); err != nil {
			return writer, false, err
		}
		if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil && !errors.Is(err, syscall.ESRCH) {
			return writer, false, fmt.Errorf("kill exact Kopia process after grace: %w", err)
		}
	}
	if !waitPidfd(ctx, fd, legacyWriterWait) {
		if err := writeEvent("pending_kopia_process_not_exited_gate_must_remain_held"); err != nil {
			return writer, false, err
		}
		return writer, true, nil
	}
	if err := writeEvent("kopia_process_exited_waiting_for_owning_worker_terminal_and_cleanup"); err != nil {
		return writer, false, err
	}
	deadline := time.NewTimer(legacyWriterWait)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		complete, err := terminal(ctx)
		if err == nil && complete {
			if _, err := os.Lstat(filepath.Dir(writer.Scratch)); !errors.Is(err, os.ErrNotExist) {
				return writer, false, fmt.Errorf("owning worker reported terminal but scratch envelope remains or is unreadable: %v", err)
			}
			if err := writeEvent("owning_worker_persisted_terminal_and_removed_scratch"); err != nil {
				return writer, false, err
			}
			return writer, false, nil
		}
		select {
		case <-ctx.Done():
			if err := writeEvent("pending_caller_deadline_worker_may_still_be_cleaning"); err != nil {
				return writer, false, err
			}
			return writer, true, nil
		case <-deadline.C:
			if err := writeEvent("pending_terminal_restore_not_observed_worker_may_still_be_cleaning"); err != nil {
				return writer, false, err
			}
			return writer, true, nil
		case <-ticker.C:
		}
	}
}

func locateLegacyScratchWriter(procRoot string, apiPID int, id, snapshotID, repo, expectedTarget string) (legacyWriter, error) {
	if !validLegacyScratchTarget(id, expectedTarget) {
		return legacyWriter{}, fmt.Errorf("target is outside the DBM per-restore verify scratch contract")
	}
	api, err := readProcSnapshot(procRoot, apiPID)
	if err != nil {
		return legacyWriter{}, fmt.Errorf("read API process identity: %w", err)
	}
	if filepath.Base(strings.TrimSuffix(api.Exe, " (deleted)")) != "data-backup-manager-api" {
		return legacyWriter{}, fmt.Errorf("API PID %d is not the data-backup-manager API executable", apiPID)
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return legacyWriter{}, err
	}
	processes := make(map[int]procSnapshot)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid < 2 {
			continue
		}
		p, err := readProcSnapshot(procRoot, pid)
		if err == nil {
			processes[pid] = p
		}
	}
	var parents []procSnapshot
	for _, p := range processes {
		if p.PPID == apiPID && filepath.Base(strings.TrimSuffix(p.Exe, " (deleted)")) == "resource-kopia" && matchesResourceRestore(p, snapshotID, expectedTarget, repo) {
			parents = append(parents, p)
		}
	}
	if len(parents) != 1 {
		return legacyWriter{}, fmt.Errorf("expected exactly one matching resource-kopia child of API PID %d, found %d", apiPID, len(parents))
	}
	parent := parents[0]
	var leaves []procSnapshot
	resourceChildCount := 0
	for _, p := range processes {
		if p.PPID == parent.PID {
			resourceChildCount++
			if filepath.Base(strings.TrimSuffix(p.Exe, " (deleted)")) == "kopia" && matchesKopia(p, snapshotID, expectedTarget, repo) {
				leaves = append(leaves, p)
			}
		}
	}
	if resourceChildCount != 1 || len(leaves) != 1 {
		return legacyWriter{}, fmt.Errorf("expected exactly one resource-kopia child and one matching Kopia writer for PID %d; children=%d matches=%d", parent.PID, resourceChildCount, len(leaves))
	}
	leaf := leaves[0]
	for _, p := range processes {
		if p.PPID == leaf.PID {
			return legacyWriter{}, fmt.Errorf("Kopia PID %d has child PID %d; refusing single-process cancellation", leaf.PID, p.PID)
		}
	}
	if parent.PGID != api.PGID || leaf.PGID != api.PGID || parent.PPID != api.PID {
		return legacyWriter{}, fmt.Errorf("legacy process grouping changed; refusing cancellation")
	}
	return legacyWriter{APIPID: api.PID, ResourcePID: parent.PID, KopiaPID: leaf.PID, KopiaStart: leaf.StartTicks, Repo: repo, Snapshot: snapshotID, Scratch: expectedTarget}, nil
}

func readProcSnapshot(root string, pid int) (procSnapshot, error) {
	dir := filepath.Join(root, strconv.Itoa(pid))
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return procSnapshot{}, err
	}
	close := strings.LastIndexByte(string(stat), ')')
	if close < 0 {
		return procSnapshot{}, fmt.Errorf("malformed proc stat for PID %d", pid)
	}
	fields := strings.Fields(string(stat[close+1:]))
	if len(fields) < 20 {
		return procSnapshot{}, fmt.Errorf("short proc stat for PID %d", pid)
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return procSnapshot{}, err
	}
	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return procSnapshot{}, err
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return procSnapshot{}, err
	}
	cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return procSnapshot{}, err
	}
	args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	if len(args) == 1 && args[0] == "" {
		args = nil
	}
	exe, err := os.Readlink(filepath.Join(dir, "exe"))
	if err != nil {
		return procSnapshot{}, err
	}
	return procSnapshot{PID: pid, PPID: ppid, PGID: pgid, State: fields[0], StartTicks: start, Exe: exe, Args: args}, nil
}

func matchesResourceRestore(p procSnapshot, snapshot, target, repo string) bool {
	return len(p.Args) > 2 && p.Args[0] == "resource-kopia" && p.Args[1] == "snapshot" && p.Args[2] == "restore" &&
		optionValue(p.Args, "--repo") == repo && optionValue(p.Args, "--snapshot") == snapshot && optionValue(p.Args, "--target") == target
}

func matchesKopia(p procSnapshot, snapshot, target, repo string) bool {
	if len(p.Args) < 2 || filepath.Base(p.Args[0]) != "kopia" {
		return false
	}
	joined := strings.Join(p.Args, "\x00")
	return strings.Contains(joined, "\x00snapshot\x00restore\x00") && strings.Contains(joined, "\x00"+snapshot+"\x00") &&
		strings.HasSuffix(joined, "\x00"+target) && strings.Contains(joined, "/repos/"+repo+"/repository.config")
}

func optionValue(args []string, name string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name {
			return args[i+1]
		}
	}
	return ""
}

func validLegacyScratchTarget(id, target string) bool {
	if strings.TrimSpace(target) == "" || !filepath.IsAbs(target) {
		return false
	}
	clean := filepath.Clean(target)
	parts := strings.Split(clean, string(filepath.Separator))
	if len(parts) < 5 {
		return false
	}
	n := len(parts)
	return parts[n-4] == ".vrooli-data-backup-manager-scratch" && parts[n-3] == "verify" && parts[n-2] == "dbm-verify-"+id && parts[n-1] == "dbm-verify-snapshot"
}

func waitPidfd(ctx context.Context, fd int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 100)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return false
		}
		if n > 0 && fds[0].Revents&(unix.POLLIN|unix.POLLHUP) != 0 {
			return true
		}
	}
	return false
}
