package workspaceaccess

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

const maxOpenWorkspaces = 32

var ErrWorkspaceMissing = errors.New("workspace is missing")

// ExistingKeys discovers durable private partitions for background work. Test
// leases use a separate routing database and cannot appear in this list.
func (s *Store) ExistingKeys() ([]string, error) {
	if err := s.checkRoot(); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, entry := range entries {
		key, databaseFile := strings.CutSuffix(entry.Name(), ".db")
		if _, valid := parsePartitionKey(key); databaseFile && valid && entry.Type().IsRegular() {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

type handle struct {
	db *database.RoutedDB
	http.Handler
	active  int
	lastUse uint64
}

// Store keeps the active database and the modules built over it together. No
// module can accidentally select a different owner's storage for a join or
// a second operation inside the same request.
type Store struct {
	root        *os.Root
	rootInfo    os.FileInfo
	schemas     []database.SchemaProvider
	mount       func(*database.RoutedDB) http.Handler
	testHandler http.Handler
	logger      *log.Logger
	mu          sync.Mutex
	handles     map[string]*handle
	sequence    uint64
	closed      bool
}

func PrepareRoot(root string) error {
	if err := storage.EnsureDirectory(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("planner workspace directory must be a private directory")
	}
	return nil
}

func NewStore(root string, schemas []database.SchemaProvider, mount func(*database.RoutedDB) http.Handler, testHandler http.Handler, logger *log.Logger) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := PrepareRoot(root); err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	info, err := dir.Stat(".")
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	s := &Store{root: dir, rootInfo: info, schemas: schemas, mount: mount, testHandler: testHandler, logger: logger, handles: make(map[string]*handle)}
	if err := s.checkRoot(); err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return s, nil
}

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key, err := RequestKey(r.Context(), r.Header)
	if err != nil {
		code := connect.CodeUnauthenticated
		if errors.Is(err, ErrPermissionDenied) {
			code = connect.CodePermissionDenied
		}
		refuse(w, r, code, err)
		return
	}
	if _, ok := r.Context().Value(testWorkspaceKey{}).(string); ok {
		s.testHandler.ServeHTTP(w, r)
		return
	}
	workspace, err := s.acquire(r.Context(), key, true, true)
	if err != nil {
		s.logger.Printf("open private planner workspace: %v", err)
		refuse(w, r, connect.CodeUnavailable, errors.New("your private workspace is temporarily unavailable"))
		return
	}
	defer s.release(workspace)
	workspace.ServeHTTP(w, r)
}

// WithExistingWorkspace lends an existing workspace to a narrow cross-workspace
// projection. Its caller must authorize the projection independently of routing.
// HTTP callers cannot substitute this path for their ordinary private workspace.
func (s *Store) WithExistingWorkspace(ctx context.Context, key string, use func(*database.RoutedDB) error) error {
	return s.withExisting(ctx, key, false, use)
}

// WithBackgroundWorkspace lends an existing private writer to a server-owned
// job. The caller selects its partition from server configuration or storage.
func (s *Store) WithBackgroundWorkspace(ctx context.Context, key string, use func(*database.RoutedDB) error) error {
	return s.withExisting(ctx, key, true, use)
}

func (s *Store) withExisting(ctx context.Context, key string, write bool, use func(*database.RoutedDB) error) error {
	if database.IsTestMode(ctx) {
		return ErrWorkspaceMissing
	}
	workspace, err := s.acquire(ctx, key, write, false)
	if errors.Is(err, os.ErrNotExist) {
		return ErrWorkspaceMissing
	}
	if err != nil {
		return err
	}
	defer s.release(workspace)
	return use(workspace.db)
}

func (s *Store) acquire(ctx context.Context, key string, write, create bool) (*handle, error) {
	digest, valid := parsePartitionKey(key)
	if !valid {
		return nil, ErrWorkspaceMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("planner workspace store is closed")
	}
	if err := s.checkRoot(); err != nil {
		return nil, err
	}
	cacheKey := key
	if !write {
		cacheKey = "reader:" + key
	}
	if item, ok := s.handles[cacheKey]; ok {
		item.active++
		return item, nil
	}
	// Only the canonical encoding of the decoded hash becomes a filename.
	name := hex.EncodeToString(digest[:]) + ".db"
	if err := s.checkDatabaseFiles(name, create); err != nil {
		return nil, err
	}
	path := filepath.Join(s.root.Name(), name)
	if len(s.handles) >= maxOpenWorkspaces {
		if err := s.evictIdle(); err != nil {
			return nil, err
		}
	}
	var dsn string
	var err error
	if write {
		dsn, err = storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
		if !create {
			dsn += "&mode=rw"
		}
	} else {
		// Keep SQLite WAL locking active so the next query observes a
		// committed revoke. The reader cannot create or modify the file.
		dsn, err = storage.SQLiteReadPoolDSNAt(path, storage.SQLiteTuning{})
		dsn += "&mode=ro"
	}
	if err != nil {
		return nil, err
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return nil, err
	}
	item := &handle{db: db, active: 1}
	if write {
		if err := database.EnsureSchemas(ctx, db.Primary(), s.schemas...); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("initialize planner workspace: %w", err)
		}
		item.Handler = s.mount(db)
	}
	s.handles[cacheKey] = item
	return item, nil
}

// SQLite opens databases by pathname. Check that its directory still names
// the same private directory used for the rooted file inspection.
func (s *Store) checkRoot() error {
	parent, name := filepath.Split(s.root.Name())
	info, err := fs.Lstat(os.DirFS(parent), name)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || !os.SameFile(s.rootInfo, info) {
		return errors.New("planner workspace directory changed or is no longer private")
	}
	return nil
}

func (s *Store) checkDatabaseFiles(name string, create bool) error {
	info, err := s.root.Lstat(name)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && (!missing || !create) {
		return err
	}
	if !missing && !info.Mode().IsRegular() {
		return errors.New("planner workspace database is not a regular file")
	}
	// SQLite opens these paths itself for locking and recovery. A new
	// database must not inherit sidecars from a prior installation.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		info, err := s.root.Lstat(name + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if missing || !info.Mode().IsRegular() {
			return errors.New("planner workspace has an invalid SQLite sidecar")
		}
	}
	return nil
}

func (s *Store) evictIdle() error {
	var oldestKey string
	var oldest *handle
	for key, item := range s.handles {
		if item.active == 0 && (oldest == nil || item.lastUse < oldest.lastUse) {
			oldestKey, oldest = key, item
		}
	}
	if oldest == nil {
		return errors.New("all open planner workspaces are busy")
	}
	delete(s.handles, oldestKey)
	return oldest.db.Close()
}

func (s *Store) release(item *handle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item.active--
	s.sequence++
	item.lastUse = s.sequence
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var errs []error
	for key, item := range s.handles {
		errs = append(errs, item.db.Close())
		delete(s.handles, key)
	}
	return errors.Join(append(errs, s.root.Close())...)
}
