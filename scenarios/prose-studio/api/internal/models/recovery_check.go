package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s trainingStore) checkResumeReview(plan, jobID, manifest, submitted, review string, revoked bool) reviewResumeCheck {
	out := reviewResumeCheck{Changes: map[string]reviewFieldChange{}}
	if revoked {
		out.Changes["snapshotRevoked"] = reviewFieldChange{From: "false", To: "true"}
		return out
	}
	var stored storedReview
	if review == "" || json.Unmarshal([]byte(review), &stored) != nil || stored.Fields == nil {
		out.Err = errors.New("the reviewed training context is unavailable. Prepare a fresh plan and review.")
		return out
	}
	body := resumeSubmission(stored.Fields)
	snap := loadResumeSnapshot(s.db, manifest)
	if snap.Revoked {
		out.Changes["snapshotRevoked"] = reviewFieldChange{From: stored.Fields["snapshotRevoked"], To: "true"}
		return out
	}
	ev := collectReviewEvidence(body, plan, manifest, snap)
	current := compareStoredReview(review, ev.Fields)
	var stale *staleReviewError
	if errors.As(current, &stale) {
		out.Changes = stale.Changes
	} else if current != nil {
		out.Err = current
	}
	out.Expired = resumeReviewExpired(submitted, stored.Fields["windowBy"])
	return out
}

func resumeSubmission(fields map[string]string) submission {
	return submission{
		JobID: fields["jobId"], PlanSHA256: fields["planSha256"],
		Estimate: fields["runEstimate"], Reclaim: fields["allowReclaim"] == "true",
		StartNow: fields["windowStartNow"] == "true", After: fields["windowAfter"], By: fields["windowBy"],
	}
}

func loadResumeSnapshot(db *sql.DB, manifest string) reviewSnapshot {
	var snap reviewSnapshot
	snap.Manifest = manifest
	_ = db.QueryRow("SELECT corpus,revision,coalesce(digest,''),revoked FROM training_snapshots WHERE manifest=?", manifest).Scan(&snap.Corpus, &snap.Revision, &snap.Digest, &snap.Revoked)
	return snap
}

func resumeReviewExpired(submitted, by string) bool {
	at, err := time.Parse(time.RFC3339Nano, submitted)
	if err != nil || time.Since(at) > resumeReviewMaxAge {
		return true
	}
	if by == "" {
		return false
	}
	if deadline, err := time.Parse(time.RFC3339, by); err == nil && time.Now().After(deadline) {
		return true
	}
	return false
}

func reviewedTiming(review string) map[string]any {
	var stored storedReview
	if json.Unmarshal([]byte(review), &stored) != nil || stored.Fields == nil {
		return nil
	}
	return map[string]any{
		"startNow": stored.Fields["windowStartNow"] == "true",
		"after":    stored.Fields["windowAfter"],
		"by":       stored.Fields["windowBy"],
		"estimate": stored.Fields["runEstimate"],
		"reclaim":  stored.Fields["allowReclaim"] == "true",
	}
}

func resumeHardwareFits(ctx context.Context, jobID, planPath, planSHA string) (bool, string) {
	pin, err := loadEvaluationPlan(jobID, planPath)
	if err != nil || pin.SHA != planSHA {
		return false, "The reviewed plan is unavailable or its digest changed."
	}
	disk := pin.Capacity.Disk
	if reviewed, ok := loadReviewPlan(jobID, planPath); ok {
		var paths int64
		for _, p := range reviewed.Capacity.DiskPaths {
			paths += p.PeakBytes
		}
		if paths > disk {
			disk = paths
		}
	}
	h := resumeHostReport(ctx)
	if !h.fits(pin.Capacity.RAM, pin.Capacity.VRAM, disk) {
		return false, "Current hardware no longer fits the reviewed plan's RAM, GPU and disk envelope."
	}
	return true, ""
}

func verifyResumeCheckpoint(jobID, planPath string) (string, error) {
	path, err := resumeCheckpointPath(jobID, planPath)
	if err != nil {
		return "", err
	}
	if err := verifyCheckpointDir(path); err != nil {
		return "", err
	}
	return filepath.Base(path), nil
}

func resumeCheckpointPath(jobID, planPath string) (string, error) {
	if !resourceID.MatchString(jobID) {
		return "", errors.New("invalid job")
	}
	pin, ok := loadReviewPlan(jobID, planPath)
	if !ok || !filepath.IsAbs(pin.Output.Path) {
		return "", errors.New("the plan output path cannot be verified")
	}
	root := filepath.Clean(pin.Output.Path)
	if !withinPath(root, filepath.Join(forgeRoot(), "work")) {
		return "", errors.New("the plan output path is outside Studio storage")
	}
	for _, sub := range []string{".checkpoints", "checkpoints"} {
		if found := latestVerifiedCheckpoint(filepath.Join(root, sub), root); found != "" {
			return found, nil
		}
	}
	return "", errors.New("no checkpoint found. This job cannot be resumed from scratch.")
}

func latestVerifiedCheckpoint(dir, root string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type item struct {
		path string
		step int
	}
	items := []item{}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		step, ok := checkpointStep(entry.Name())
		if !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if !withinPath(path, root) || verifyCheckpointDir(path) != nil {
			continue
		}
		items = append(items, item{path, step})
	}
	if len(items) == 0 {
		return ""
	}
	sort.Slice(items, func(i, j int) bool { return items[i].step > items[j].step })
	return items[0].path
}

func checkpointStep(name string) (int, bool) {
	for _, prefix := range []string{"checkpoint-", "step-"} {
		if strings.HasPrefix(name, prefix) {
			n, err := strconv.Atoi(strings.TrimPrefix(name, prefix))
			return n, err == nil
		}
	}
	return 0, false
}

func withinPath(path, root string) bool {
	cleanRoot := filepath.Clean(root)
	rel, err := filepath.Rel(cleanRoot, filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func verifyCheckpointDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("the checkpoint directory is unavailable")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return errors.New("the checkpoint directory cannot be read")
	}
	nonempty, err := scanCheckpointEntries(path, entries)
	if err != nil {
		return err
	}
	if !nonempty {
		return errors.New("the checkpoint is empty or corrupt")
	}
	return verifyCheckpointState(path)
}

func scanCheckpointEntries(path string, entries []os.DirEntry) (bool, error) {
	nonempty := false
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return false, errors.New("the checkpoint contains an unsupported link")
		}
		child, err := os.Lstat(filepath.Join(path, entry.Name()))
		if err != nil {
			return false, errors.New("the checkpoint contents cannot be verified")
		}
		if child.Mode().IsRegular() && child.Size() > 0 {
			nonempty = true
		}
	}
	return nonempty, nil
}

func verifyCheckpointState(path string) error {
	data, err := os.ReadFile(filepath.Join(path, "trainer_state.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !json.Valid(data) {
		return errors.New("the checkpoint state is corrupt")
	}
	return nil
}
