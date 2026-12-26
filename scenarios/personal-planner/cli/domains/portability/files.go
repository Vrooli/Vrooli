package portability

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"

	"personal-planner/cli/internal/inputfile"
)

func restoreStart(op cliapp.OperationContext) (*job, error) {
	file, size, err := inputfile.Open(op.Flag("file"))
	if err != nil {
		return nil, fmt.Errorf("open backup: %w", err)
	}
	defer file.Close()
	if size == 0 {
		return nil, fmt.Errorf("provide a nonempty backup file")
	}

	// SectionReader bounds the upload to the inspected size and keeps the
	// original backup bytes unchanged for the server's preview digest.
	path := op.Core().APIPrefix() + importJobs
	request, err := http.NewRequest(http.MethodPost, path, io.NewSectionReader(file, 0, size))
	if err != nil {
		return nil, err
	}
	request.ContentLength = size
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Planner-Import-Key", op.Flag("request-key"))
	response, err := cliapp.NewRelativeConnectHTTPClient(op.Core()).Do(request)
	if err != nil {
		return nil, fmt.Errorf("upload backup: %w", err)
	}
	defer response.Body.Close()
	const maxJobMetadata = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxJobMetadata+1))
	if err != nil {
		return nil, fmt.Errorf("read upload result: %w", err)
	}
	if len(raw) > maxJobMetadata {
		return nil, fmt.Errorf("transfer job metadata exceeds %d bytes", maxJobMetadata)
	}
	if response.StatusCode != http.StatusAccepted {
		return nil, cliapp.WrapAPIError("upload backup", cliutil.ParseAPIError(response.StatusCode, raw), nil)
	}
	return decodeJob(raw)
}

type downloadResult struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func backupDownload(op cliapp.OperationContext) (downloadResult, error) {
	path, err := jobPath(exportJobs, op.Flag("job-id"))
	if err != nil {
		return downloadResult{}, err
	}
	destination := op.Flag("output")
	dir, name := filepath.Split(destination)
	if name == "" || name == "." || name == ".." {
		return downloadResult{}, fmt.Errorf("provide a backup output filename")
	}
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return downloadResult{}, fmt.Errorf("open backup output directory: %w", err)
	}
	defer root.Close()

	temporary := ".planner-backup-" + rand.Text()
	target, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return downloadResult{}, fmt.Errorf("create private backup file: %w", err)
	}
	defer root.Remove(temporary)
	defer target.Close()

	core := op.Core()
	written, err := core.APIClient.WithoutRedirects().DownloadTo(context.Background(), core.APIPath(path+"/download"), target)
	if err != nil {
		return downloadResult{}, cliapp.WrapAPIError("download backup", err, nil)
	}
	if written == 0 {
		return downloadResult{}, fmt.Errorf("downloaded backup is empty")
	}
	if err := target.Sync(); err != nil {
		return downloadResult{}, fmt.Errorf("sync backup file: %w", err)
	}
	if err := target.Close(); err != nil {
		return downloadResult{}, fmt.Errorf("close backup file: %w", err)
	}
	opened, err := root.Stat(".")
	if err != nil {
		return downloadResult{}, fmt.Errorf("inspect backup output directory: %w", err)
	}
	current, err := os.Stat(dir)
	if err != nil || !os.SameFile(opened, current) {
		return downloadResult{}, fmt.Errorf("backup output directory changed during download")
	}
	// Publish the complete mode-0600 file atomically without replacing any
	// existing path, even when two downloads target it at the same time.
	if err := root.Link(temporary, name); err != nil {
		return downloadResult{}, fmt.Errorf("save backup to %q: %w", destination, err)
	}
	return downloadResult{Path: destination, Bytes: written}, nil
}

func downloadReport(_ cliapp.OperationContext, result downloadResult) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved %d bytes to %q.", result.Bytes, result.Path)}}
}
