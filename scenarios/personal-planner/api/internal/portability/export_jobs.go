package portability

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

//go:embed export_jobs.sql
var exportJobsSchema string

const (
	jobLifetime       = 24 * time.Hour
	maxExportQueue    = 16
	maxReadyExports   = 32
	maxExportReceipts = 1024
)

var (
	ErrExportMissing  = errors.New("this backup job is unavailable")
	ErrExportNotReady = errors.New("this backup is not ready to download")
	ErrExportBusy     = errors.New("backup preparation capacity is full; try again later")
	ErrExportKey      = errors.New("provide a UUID backup request key")
)

type workspaceTransferStore interface {
	WithExistingWorkspace(context.Context, string, func(*database.RoutedDB) error) error
	WithBackgroundWorkspace(context.Context, string, func(*database.RoutedDB) error) error
}

type TransferJobs struct {
	db           *sql.DB
	workspaces   workspaceTransferStore
	uploadSlots  chan struct{}
	files        *os.Root
	clock        schedule.Clock
	logger       *log.Logger
	wake         chan struct{}
	stop         context.CancelFunc
	done         chan struct{}
	activeMu     sync.Mutex
	activeID     string
	activeCancel context.CancelFunc
	closeOnce    sync.Once
	closeErr     error
}

type ExportJob struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	Records   int       `json:"records"`
	Bytes     int64     `json:"bytes"`
	Failure   string    `json:"failure,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

const selectJob = "SELECT id,state,records,bytes,failure,expires_at FROM workspace_export_jobs"

func NewTransferJobs(ctx context.Context, db *sql.DB, workspaces workspaceTransferStore, cacheDir string, clock schedule.Clock, logger *log.Logger) (*TransferJobs, error) {
	if logger == nil {
		logger = log.Default()
	}
	if !filepath.IsAbs(cacheDir) {
		return nil, errors.New("Planner export cache must use the resolved cache directory")
	}
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(func() string { return exportJobsSchema + importJobsSchema })); err != nil {
		return nil, err
	}
	dir := filepath.Join(cacheDir, "workspace-exports")
	if err := storage.EnsureDirectory(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Planner export directory must be a private directory")
	}
	files, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	jobContext, cancel := context.WithCancel(ctx)
	s := &TransferJobs{db: db, workspaces: workspaces, files: files, clock: clock, logger: logger, wake: make(chan struct{}, 1), uploadSlots: make(chan struct{}, 2), stop: cancel, done: make(chan struct{})}
	if err := s.requeueClaims(ctx); err != nil {
		cancel()
		_ = files.Close()
		return nil, err
	}

	if err := s.reconcileFiles(ctx); err != nil {
		cancel()
		_ = files.Close()
		return nil, err
	}
	go s.run(jobContext)
	return s, nil
}

// Only startup and the single transfer worker requeue claims. Any in-process
// operation has already returned by the time the worker calls this.
func (s *TransferJobs) requeueClaims(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE workspace_export_jobs SET state='queued',records=0,bytes=0 WHERE state='running'`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspace_import_jobs SET state=CASE WHEN state='validating' THEN 'queued' ELSE 'apply_queued' END
		WHERE state IN ('validating','applying','committing')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *TransferJobs) Close() error {
	s.closeOnce.Do(func() {
		s.stop()
		<-s.done
		s.closeErr = s.files.Close()
	})
	return s.closeErr
}

func (s *TransferJobs) Start(ctx context.Context, ownerKey, ownerSubject, key string) (ExportJob, error) {
	if !validUUID(key) {
		return ExportJob{}, ErrExportKey
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ExportJob{}, err
	}
	defer tx.Rollback()
	// The routing database has one writer. Checking both the replay key and
	// active-job limits in its transaction makes concurrent start safe.
	existing, err := scanJob(tx.QueryRowContext(ctx, selectJob+` WHERE owner_key=? AND command_key=?`, ownerKey, key))
	if err == nil && !s.clock.Now().Before(existing.ExpiresAt) {
		return ExportJob{}, ErrExportMissing
	}
	if err == nil || !errors.Is(err, ErrExportMissing) {
		return existing, err
	}
	existing, err = scanJob(tx.QueryRowContext(ctx, selectJob+` WHERE owner_key=? AND state IN ('queued','running')`, ownerKey))
	if err == nil || !errors.Is(err, ErrExportMissing) {
		return existing, err
	}
	now := s.clock.Now()
	var waiting, ready, receipts int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM workspace_export_jobs WHERE state IN ('queued','running')),
		(SELECT COUNT(*) FROM workspace_export_jobs WHERE state='ready' AND expires_at>?),
		(SELECT COUNT(*) FROM workspace_export_jobs)`, now.Unix()).Scan(&waiting, &ready, &receipts); err != nil {
		return ExportJob{}, err
	}
	if waiting >= maxExportQueue || ready+waiting >= maxReadyExports || receipts >= maxExportReceipts {
		return ExportJob{}, ErrExportBusy
	}
	job := ExportJob{ID: uuid.NewString(), State: "queued", ExpiresAt: now.Add(jobLifetime).Truncate(time.Second).UTC()}

	_, err = tx.ExecContext(ctx, `INSERT INTO workspace_export_jobs(id,owner_key,owner_subject,command_key,state,created_at,expires_at)
		VALUES(?,?,?,?,'queued',?,?)`, job.ID, ownerKey, ownerSubject, key, now.Unix(), job.ExpiresAt.Unix())
	if err != nil {
		return ExportJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return ExportJob{}, err
	}
	s.signal()
	return job, nil
}

func (s *TransferJobs) Latest(ctx context.Context, ownerKey string) (ExportJob, error) {
	return scanJob(s.db.QueryRowContext(ctx, selectJob+` WHERE owner_key=? AND expires_at>? ORDER BY created_at DESC,rowid DESC LIMIT 1`, ownerKey, s.clock.Now().Unix()))
}

func (s *TransferJobs) Get(ctx context.Context, ownerKey, id string) (ExportJob, error) {
	if !validUUID(id) {
		return ExportJob{}, ErrExportMissing
	}
	return scanJob(s.db.QueryRowContext(ctx, selectJob+` WHERE owner_key=? AND id=? AND expires_at>?`, ownerKey, id, s.clock.Now().Unix()))
}

func (s *TransferJobs) Cancel(ctx context.Context, ownerKey, id string) (ExportJob, error) {
	if !validUUID(id) {
		return ExportJob{}, ErrExportMissing
	}
	now := s.clock.Now()
	result := s.db.QueryRowContext(ctx, `UPDATE workspace_export_jobs SET state='canceled',owner_subject='',expires_at=?
		WHERE owner_key=? AND id=? AND expires_at>? AND state IN ('queued','running','ready')
		RETURNING id,state,records,bytes,failure,expires_at`, now.Add(jobLifetime).Unix(), ownerKey, id, now.Unix())
	job, err := scanJob(result)
	if errors.Is(err, ErrExportMissing) {
		return s.Get(ctx, ownerKey, id)
	}
	if err != nil {
		return ExportJob{}, err
	}
	s.activeMu.Lock()
	if s.activeID == id {
		s.activeCancel()
	}
	s.activeMu.Unlock()
	s.removeFile(jobFile(id))
	return job, nil
}

func (s *TransferJobs) Download(ctx context.Context, ownerKey, id string) (*os.File, ExportJob, error) {
	job, err := s.Get(ctx, ownerKey, id)
	if err != nil {
		return nil, job, err
	}
	if job.State != "ready" {
		return nil, job, ErrExportNotReady
	}
	file, err := s.files.Open(jobFile(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, job, ErrExportMissing
	}
	if err != nil {
		return nil, job, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != job.Bytes {
		_ = file.Close()
		return nil, job, ErrExportMissing
	}
	return file, job, nil
}

func scanJob(row interface{ Scan(...any) error }) (ExportJob, error) {
	var job ExportJob
	var expiry int64
	err := row.Scan(&job.ID, &job.State, &job.Records, &job.Bytes, &job.Failure, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return job, ErrExportMissing
	}
	job.ExpiresAt = time.Unix(expiry, 0).UTC()
	return job, err
}

func validUUID(value string) bool {
	parsed, err := uuid.Parse(value)
	return err == nil && parsed.String() == value
}

func jobFile(id string) string     { return id + ".json" }
func partialFile(id string) string { return id + ".partial" }

func (s *TransferJobs) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *TransferJobs) reconcileFiles(ctx context.Context) error {
	if err := s.prune(ctx); err != nil {
		return err
	}
	if err := s.pruneImports(ctx); err != nil {
		return err
	}
	entries, err := fs.ReadDir(s.files.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if err := s.reconcileImportFile(ctx, name); err != nil {
			return err
		}
		id, ready := strings.CutSuffix(name, ".json")
		if !ready {
			var partial bool
			id, partial = strings.CutSuffix(name, ".partial")
			if partial && validUUID(id) {
				s.removeFile(name)
			}
			continue
		}
		if !validUUID(id) {
			continue
		}
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_export_jobs WHERE id=? AND state='ready')`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			s.removeFile(name)
		}
	}
	return nil
}

func (s *TransferJobs) prune(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `DELETE FROM workspace_export_jobs WHERE expires_at<=? RETURNING id`, s.clock.Now().Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	var expired []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if validUUID(id) {
			expired = append(expired, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range expired {
		s.removeFile(jobFile(id))
		s.removeFile(partialFile(id))
	}
	return nil
}

func (s *TransferJobs) removeFile(name string) {
	if err := s.files.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logger.Print("Planner could not remove a private export artifact")
	}
}
