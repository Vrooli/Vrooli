package portability

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	exportJobs = "/portability/exports/native"
	importJobs = "/portability/imports/native"
)

var jobID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type job struct {
	ID        string         `json:"id"`
	State     string         `json:"state"`
	Records   int            `json:"records"`
	Bytes     int64          `json:"bytes"`
	Failure   string         `json:"failure,omitempty"`
	Preview   *backupPreview `json:"preview,omitempty"`
	ExpiresAt time.Time      `json:"expires_at"`
}

type backupPreview struct {
	Version          int            `json:"version"`
	ExportedAt       time.Time      `json:"exported_at"`
	Timezone         string         `json:"timezone"`
	Digest           string         `json:"digest"`
	Counts           map[string]int `json:"counts"`
	FocusNeedsReview int            `json:"focus_needs_review"`
	CanRestore       bool           `json:"can_restore"`
	AlreadyRestored  bool           `json:"already_restored"`
}

func Register(_ *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadFromManifestPrimitives(manifest, "portability", map[string]cliapp.PrimitiveHandler{
		"backup-start":    cliapp.Action(backupStart, jobReport),
		"backup-status":   cliapp.Action(jobStatus(exportJobs), jobReport),
		"backup-cancel":   cliapp.Action(jobCommand(http.MethodDelete, exportJobs, "", ""), jobReport),
		"backup-download": cliapp.Action(backupDownload, downloadReport),
		"restore-start":   cliapp.Action(restoreStart, jobReport),
		"restore-status":  cliapp.Action(jobStatus(importJobs), jobReport),
		"restore-cancel":  cliapp.Action(jobCommand(http.MethodDelete, importJobs, "", ""), jobReport),
		"restore-apply":   cliapp.Action(jobCommand(http.MethodPost, importJobs, "/apply", "X-Planner-Backup-Digest"), jobReport),
	})
}

func backupStart(op cliapp.OperationContext) (*job, error) {
	return requestJob(op, http.MethodPost, exportJobs, map[string]string{"X-Planner-Export-Key": op.Flag("request-key")})
}

func jobStatus(base string) func(cliapp.OperationContext) (*job, error) {
	return func(op cliapp.OperationContext) (*job, error) {
		if op.FlagProvided("job-id") {
			return jobCommand(http.MethodGet, base, "", "")(op)
		}
		raw, err := op.Core().Get(base, nil)
		if err != nil {
			return nil, cliapp.WrapAPIError("read latest transfer job", err, nil)
		}
		var latest struct {
			Job *job `json:"job"`
		}
		if err := json.Unmarshal(raw, &latest); err != nil {
			return nil, fmt.Errorf("decode latest transfer job: %w", err)
		}
		return latest.Job, nil
	}
}

func jobCommand(method, base, suffix, digestHeader string) func(cliapp.OperationContext) (*job, error) {
	return func(op cliapp.OperationContext) (*job, error) {
		path, err := jobPath(base, op.Flag("job-id"))
		if err != nil {
			return nil, err
		}
		var headers map[string]string
		if digestHeader != "" {
			headers = map[string]string{digestHeader: op.Flag("preview-digest")}
		}
		return requestJob(op, method, path+suffix, headers)
	}
}

func requestJob(op cliapp.OperationContext, method, path string, headers map[string]string) (*job, error) {
	raw, err := op.Core().RequestWithHeaders(method, path, nil, nil, headers)
	if err != nil {
		return nil, cliapp.WrapAPIError("request transfer job", err, nil)
	}
	return decodeJob(raw)
}

func decodeJob(raw []byte) (*job, error) {
	var result job
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode transfer job: %w", err)
	}
	if !jobID.MatchString(result.ID) || result.State == "" {
		return nil, fmt.Errorf("transfer service returned incomplete job metadata")
	}
	return &result, nil
}

func jobPath(base, id string) (string, error) {
	if !jobID.MatchString(id) {
		return "", fmt.Errorf("provide a valid transfer job UUID")
	}
	return base + "/" + id, nil
}

func jobReport(_ cliapp.OperationContext, result *job) cliapp.MutationReport {
	if result == nil {
		return cliapp.MutationReport{Result: []string{"No recent transfer job."}}
	}
	lines := []string{fmt.Sprintf("Job %s is %s (%d records, %d bytes).", result.ID, result.State, result.Records, result.Bytes)}
	if !result.ExpiresAt.IsZero() {
		lines = append(lines, "Expires "+result.ExpiresAt.UTC().Format(time.RFC3339)+".")
	}
	if result.Failure != "" {
		lines = append(lines, result.Failure)
	}
	if preview := result.Preview; preview != nil {
		lines = append(lines, fmt.Sprintf("Backup version %d, timezone %s, exported %s.", preview.Version, preview.Timezone, preview.ExportedAt.UTC().Format(time.RFC3339)))
		lines = append(lines, fmt.Sprintf("Preview digest %s. Can restore: %t. Already restored: %t.", preview.Digest, preview.CanRestore, preview.AlreadyRestored))
		if preview.FocusNeedsReview > 0 {
			lines = append(lines, fmt.Sprintf("%d Focus sessions will require review.", preview.FocusNeedsReview))
		}
		var counts []string
		for collection, count := range preview.Counts {
			if count > 0 {
				counts = append(counts, fmt.Sprintf("%s: %d", collection, count))
			}
		}
		sort.Strings(counts)
		lines = append(lines, counts...)
	}
	return cliapp.MutationReport{Result: lines}
}
