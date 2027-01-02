package studio

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// reviewPayloadTool is the shared design-proposal payload tool, relative to the repository root. Web Studio
// renders what it returns; it owns none of the data (the ledger does), so it calls the tool rather than
// reimplementing the join.
const reviewPayloadTool = "tools/design-proposal/review_payload.py"

// repoRoot walks up from the working directory and the executable to the repository that holds the tool.
func repoRoot() string {
	starts := make([]string, 0, 2)
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, start := range starts {
		dir := start
		for range 8 {
			if _, err := os.Stat(filepath.Join(dir, reviewPayloadTool)); err == nil {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

// ledgerRoots are the only folders a payload may be read from: the runtime home, the repository, and any
// explicitly configured roots. Confining the read keeps the endpoint from becoming an arbitrary file reader.
func ledgerRoots(repo string) []string {
	roots := make([]string, 0, 4)
	if home, err := os.UserHomeDir(); err == nil {
		if root, err := repocontract.VrooliUserRoot(home); err == nil {
			roots = append(roots, root)
		}
	}
	if repo != "" {
		roots = append(roots, repo)
	}
	for _, extra := range strings.Split(os.Getenv("WEB_STUDIO_LEDGER_ROOTS"), ":") {
		if extra = strings.TrimSpace(extra); extra != "" {
			roots = append(roots, extra)
		}
	}
	return roots
}

func under(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// handleReviewPayload returns one work folder's review payload (tools/design-proposal/review_payload.py): the
// version's number, evidence, ratings (prior score + AI marks) and findings, so the studio is a view over the
// one ledger. `folder` is the work's owner home; `work` optionally narrows to one deliverable_id.
func (s *Studio) handleReviewPayload(w http.ResponseWriter, r *http.Request) {
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		writeErr(w, http.StatusBadRequest, "missing_folder", "folder is required (the work folder that holds .deliverables)")
		return
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_folder", err.Error())
		return
	}
	repo := repoRoot()
	if repo == "" {
		writeErr(w, http.StatusServiceUnavailable, "tool_missing", "the design-proposal tool was not found on this host")
		return
	}
	allowed := false
	for _, root := range ledgerRoots(repo) {
		if under(abs, root) {
			allowed = true
			break
		}
	}
	if !allowed {
		writeErr(w, http.StatusForbidden, "folder_not_allowed",
			"folder is outside the allowed ledger roots (the runtime home, the repo, or WEB_STUDIO_LEDGER_ROOTS)")
		return
	}
	args := []string{filepath.Join(repo, reviewPayloadTool), "--folder", abs}
	if work := strings.TrimSpace(r.URL.Query().Get("work")); work != "" {
		args = append(args, "--work", work)
	}
	cmd := exec.Command("python3", args...)
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			msg = strings.TrimSpace(string(exit.Stderr))
		}
		if msg == "" {
			msg = "the review payload tool produced no output"
		}
		writeErr(w, http.StatusBadGateway, "payload_failed", msg)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}
