package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	maxFolderImportFileBytes = 64 << 20
	maxImportCandidateBatch  = 500
	maxImportCandidateBytes  = 800 << 10
)

type folderImportSettings struct {
	Recursive         bool     `json:"recursive"`
	MaxDepth          int      `json:"max_depth"`
	PreserveHierarchy bool     `json:"preserve_hierarchy"`
	SuggestCategories bool     `json:"suggest_categories_on_import"`
	IncludePatterns   []string `json:"include_patterns"`
	ExcludePatterns   []string `json:"exclude_patterns"`
	AcceptedFormats   []string `json:"accepted_formats"`
}

type folderImportFolder struct {
	ID       string               `json:"id"`
	Settings folderImportSettings `json:"settings"`
}

type folderImportCandidate struct {
	RelativePath     string    `json:"relative_path"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
	SHA256           string    `json:"sha256,omitempty"`
}

type folderImportEntry struct {
	Candidate folderImportCandidate
	LocalPath string
}

type folderImportRun struct {
	LibraryID  string               `json:"library_id"`
	ID         string               `json:"id"`
	LeaseToken string               `json:"lease_token"`
	FolderID   string               `json:"source_folder_id"`
	Status     string               `json:"status"`
	Settings   folderImportSettings `json:"settings"`
}

type folderImportLease struct {
	RunID      string `json:"run_id"`
	LeaseToken string `json:"lease_token"`
}

type folderImportRunItemsPage struct {
	Items      []folderImportRunItem `json:"items"`
	NextCursor string                `json:"next_cursor"`
}

type folderImportRunItem struct {
	RelativePath  string `json:"relative_path"`
	State         string `json:"state"`
	AssetID       string `json:"asset_id"`
	CategoryState string `json:"category_state"`
}

// A transfer keeps the selected folder, its settings snapshot and its current
// lease together. Absolute paths stay on this host.
type folderTransfer struct {
	client                                      transferClient
	api, library, folder                        string
	run                                         folderImportRun
	categories                                  []folderImportRunItem
	imported, skipped, failed, categoryFailures int
}

func (h *handlers) transfer(c cliapp.RunContext) *folderTransfer {
	client, api := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	return &folderTransfer{client: client, api: api, library: c.Positional("library-id"), folder: c.Positional("folder-id")}
}

func (f *folderTransfer) libraryPath() string {
	return "/api/v1/library/libraries/" + url.PathEscape(f.library)
}
func (f *folderTransfer) folderPath() string {
	return f.libraryPath() + "/folders/" + url.PathEscape(f.folder)
}
func (f *folderTransfer) runPath() string {
	return f.libraryPath() + "/runs/" + url.PathEscape(f.run.ID)
}

func (f *folderTransfer) load(ctx context.Context, resume string) error {
	if resume != "" {
		run, err := folderImportRequest[folderImportRun](ctx, f.client, f.api, "GET", f.libraryPath()+"/runs/"+url.PathEscape(resume), nil)
		if err != nil {
			return err
		}
		if run.ID != resume || run.FolderID != f.folder || run.LibraryID != f.library {
			return fmt.Errorf("import run %q does not belong to source folder %q", resume, f.folder)
		}
		f.run = run
		return nil
	}
	list, err := folderImportRequest[struct{ Folders []folderImportFolder }](ctx, f.client, f.api, "GET", f.libraryPath()+"/folders", nil)
	if err != nil {
		return err
	}
	for _, folder := range list.Folders {
		if folder.ID == f.folder {
			f.run.Settings = folder.Settings
			return nil
		}
	}
	return fmt.Errorf("source folder %q is not configured in collection %q", f.folder, f.library)
}

func (h *handlers) folderImport(c cliapp.RunContext) error {
	return h.transfer(c).scan(c, true, strings.TrimSpace(c.Flag("resume-run")))
}

func (h *handlers) folderReconcile(c cliapp.RunContext) error {
	return h.transfer(c).scan(c, false, "")
}

func (f *folderTransfer) scan(c cliapp.RunContext, upload bool, resume string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := f.load(ctx, resume); err != nil {
		return err
	}
	if f.run.Status == "completed" {
		return f.retryCategories(ctx, c)
	}
	root, err := openFolderRoot(c.Positional("source-dir"))
	if err != nil {
		return f.unavailable(ctx, err)
	}
	defer root.Close()
	entries, items, err := collectFolderImportManifest(ctx, root, f.run.Settings)
	if err != nil {
		return f.unavailable(ctx, err)
	}
	report, err := f.compare(ctx, items)
	if err != nil {
		return err
	}
	if !upload {
		return f.report(c, folderReconciliationSummary(report))
	}
	return f.send(ctx, c, root, entries, folderReconciliationSummary(report))
}

func (f *folderTransfer) send(ctx context.Context, c cliapp.RunContext, root *os.Root, entries []folderImportEntry, report string) error {
	if len(entries) == 0 {
		if f.run.ID != "" {
			return errors.New("the selected folder has no files matching the saved import manifest")
		}
		return f.report(c, report+". No importable regular files matched this folder's path rules")
	}
	total := len(entries)
	if f.run.ID != "" {
		if err := f.manifest(ctx, entries, true); err != nil {
			return fmt.Errorf("verify folder import resume manifest: %w", err)
		}
		pending, err := f.retries(ctx, entries)
		if err != nil {
			return err
		}
		entries = pending
		if err = f.acquire(ctx, "resume"); err != nil {
			return err
		}
	} else if err := f.start(ctx, entries); err != nil {
		return err
	}
	if err := f.deliver(ctx, root, entries, c.Stderr()); err != nil {
		return err
	}
	result := fmt.Sprintf("%s. Folder import %s recorded %d imported, %d skipped, %d failed (%d files total)", report, f.run.ID, f.imported, f.skipped, f.failed, total)
	err := f.report(c, result)
	if f.failed > 0 {
		// The server saved progress even though this invocation was incomplete.
		return errors.Join(err, fmt.Errorf("folder import %s failed for %d files. Check the import report and retry with --resume-run %s", f.run.ID, f.failed, f.run.ID))
	}
	return err
}

func (f *folderTransfer) report(c cliapp.RunContext, message string) error {
	if f.categoryFailures > 0 {
		message += fmt.Sprintf(". %d category suggestion task(s) failed and are available for retry", f.categoryFailures)
	}
	return c.RenderMutation(cliapp.MutationReport{Result: []string{message}})
}

func (f *folderTransfer) start(ctx context.Context, entries []folderImportEntry) error {
	run, err := folderImportRequest[folderImportRun](ctx, f.client, f.api, "POST", f.folderPath()+"/runs", nil)
	if err != nil {
		return err
	}
	if run.ID == "" || run.LeaseToken == "" || run.FolderID != f.folder || run.LibraryID != f.library {
		return errors.New("photo library created an import run without a usable lease")
	}
	f.run.ID, f.run.LeaseToken = run.ID, run.LeaseToken
	err = f.withHeartbeat(ctx, func(ctx context.Context) error { return f.manifest(ctx, entries, false) })
	if err == nil {
		err = f.acquire(ctx, "start")
	}
	if err != nil {
		return f.finish(ctx, err)
	}
	return nil
}

func (f *folderTransfer) acquire(ctx context.Context, action string) error {
	var payload any
	if action == "start" {
		payload = map[string]string{"lease_token": f.run.LeaseToken}
	}
	lease, err := folderImportRequest[folderImportLease](ctx, f.client, f.api, "POST", f.runPath()+"/"+action, payload)
	if err != nil {
		return err
	}
	if lease.LeaseToken == "" || lease.RunID != f.run.ID {
		return errors.New("photo library returned an invalid import lease")
	}
	f.run.LeaseToken = lease.LeaseToken
	return nil
}

// Join the heartbeat before changing or releasing a lease. A failed heartbeat
// cancels outstanding file requests and preserves the underlying cause.
func (f *folderTransfer) withHeartbeat(ctx context.Context, work func(context.Context) error) error {
	active, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-active.Done():
				return
			case <-ticker.C:
				_, err := folderImportRequest[struct{}](active, f.client, f.api, "PATCH", f.runPath()+"/lease", map[string]string{"lease_token": f.run.LeaseToken})
				if err != nil {
					cancel(fmt.Errorf("photo import lease was lost: %w", err))
					return
				}
			}
		}
	}()
	err := work(active)
	if cause := context.Cause(active); cause != nil {
		err = cause
	}
	cancel(nil)
	<-done
	return err
}

func (f *folderTransfer) finish(ctx context.Context, cause error) error {
	state := "completed"
	if f.run.Status != "completed" {
		switch {
		case ctx.Err() != nil:
			state = "cancelled"
		case cause != nil || f.failed != 0:
			state = "failed"
		}
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := folderImportRequest[struct{}](cleanup, f.client, f.api, "PATCH", f.runPath(), map[string]string{"lease_token": f.run.LeaseToken, "status": state})
	if err != nil {
		return errors.Join(cause, fmt.Errorf("finish folder import %s: %w", f.run.ID, err))
	}
	return cause
}

func (f *folderTransfer) retryCategories(ctx context.Context, c cliapp.RunContext) error {
	if !f.run.Settings.SuggestCategories {
		return f.report(c, fmt.Sprintf("Folder import %s is already complete. Saved category suggestions are disabled", f.run.ID))
	}
	if _, err := f.retries(ctx, nil); err != nil {
		return err
	}
	if len(f.categories) == 0 {
		return f.report(c, fmt.Sprintf("Folder import %s is already complete. No category suggestions are pending", f.run.ID))
	}
	if err := f.acquire(ctx, "category-lease"); err != nil {
		return err
	}
	if err := f.deliver(ctx, nil, nil, io.Discard); err != nil {
		return err
	}
	return f.report(c, fmt.Sprintf("Folder import %s category suggestion retry finished", f.run.ID))
}

func (f *folderTransfer) deliver(ctx context.Context, root *os.Root, entries []folderImportEntry, progress io.Writer) error {
	err := f.withHeartbeat(ctx, func(ctx context.Context) error {
		if err := f.upload(ctx, root, entries, progress); err != nil {
			return err
		}
		for _, item := range f.categories {
			if err := ctx.Err(); err != nil {
				return err
			}
			f.suggest(ctx, item.RelativePath, item.AssetID)
		}
		return ctx.Err()
	})
	return f.finish(ctx, err)
}

func (f *folderTransfer) suggest(ctx context.Context, relative, asset string) {
	if !f.run.Settings.SuggestCategories {
		return
	}
	if err := runFolderImportCategoryTask(ctx, f.client, f.api, f.library, f.runPath(), f.run.LeaseToken, relative, asset); err != nil {
		checkpointFolderImportCategoryFailure(ctx, f.client, f.api, f.runPath(), f.run.LeaseToken, relative, err)
		f.categoryFailures++
	}
}
