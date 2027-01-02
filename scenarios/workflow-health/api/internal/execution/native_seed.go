package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	"workflow-health/internal/execution/seeds"
)

const maxSeedStateBytes = 1 << 20

type SeedCoordinator interface {
	AcquireSeed(context.Context, string, string, string) (SeedLease, error)
}

type SeedLease interface {
	IsolationLease
	InitialParams() map[string]any
}

type nativeSeedSession struct {
	Version    int    `json:"version"`
	Scenario   string `json:"scenario"`
	TargetBase string `json:"target_base"`
	LeaseID    string `json:"lease_id"`
	BackingDir string `json:"backing_dir"`
	State      string `json:"state"`
}

// NativeSeedCoordinator owns the complete seed lease in Workflow Health. Its
// worker is durable through seeds.Owner; session journals let restart recovery
// clear the exact target lease before retiring its private backing.
type NativeSeedCoordinator struct {
	Owner     *seeds.Owner
	RepoRoot  string
	Isolation *RoutingIsolation
}

// Seed scripts verify this per-lease directory name before writing either
// SQL data or synthetic workspace files. Both live under the journaled root.
func seedStorageRoot(backing, leaseID string) string {
	return filepath.Join(backing, "test-genie-playbooks-"+leaseID)
}

func NewNativeSeedCoordinator(owner *seeds.Owner, repoRoot string) *NativeSeedCoordinator {
	c := &NativeSeedCoordinator{Owner: owner, RepoRoot: repoRoot, Isolation: NewRoutingIsolation()}
	if owner != nil {
		c.Isolation.NewDSN = func(leaseID string) (string, func(), error) {
			if uuid.Validate(leaseID) != nil {
				return "", nil, errors.New("seed lease identity is invalid")
			}
			root := filepath.Join(owner.SessionRoot(), "backing", leaseID)
			if err := os.MkdirAll(filepath.Dir(root), 0700); err != nil {
				return "", nil, err
			}
			// A collision can belong to an active or not-yet-recovered run.
			if err := os.Mkdir(root, 0700); err != nil {
				return "", nil, fmt.Errorf("reserve private seed storage: %w", err)
			}
			if err := os.Mkdir(seedStorageRoot(root, leaseID), 0700); err != nil {
				_ = os.Remove(root)
				return "", nil, err
			}
			dsn, err := storage.SQLiteDSNAt(filepath.Join(seedStorageRoot(root, leaseID), "target.db"), storage.SQLiteTuning{})
			if err != nil {
				_ = os.RemoveAll(root)
				return "", nil, err
			}
			return dsn, func() { _ = os.RemoveAll(root) }, nil
		}
	}
	return c
}

func (c *NativeSeedCoordinator) AcquireSeed(ctx context.Context, scenario, targetDir, requestID string) (SeedLease, error) {
	if c == nil || c.Owner == nil || c.Isolation == nil {
		return nil, errors.New("workflow-health seed owner is unavailable")
	}
	if uuid.Validate(requestID) != nil || strings.ContainsAny(scenario, ":@/\\") {
		return nil, errors.New("seeded validation requires a local scenario and stable run identity")
	}
	manager := seeds.NewManager(targetDir, c.RepoRoot)
	if !manager.HasSeeds() {
		return nil, errors.New("declared seed lifecycle has no supported entrypoint")
	}
	backing := filepath.Join(c.Owner.SessionRoot(), "backing", requestID)
	storageRoot := seedStorageRoot(backing, requestID)
	session := nativeSeedSession{Version: 2, Scenario: scenario, LeaseID: requestID, BackingDir: backing}
	journal := filepath.Join(c.Owner.SessionRoot(), requestID+".json")
	isolation := *c.Isolation
	isolation.BeforeInstall = func(targetBase, leaseID, _ string) error {
		session.TargetBase, session.LeaseID, session.State = targetBase, leaseID, "installing"
		return writeSeedSession(journal, session)
	}
	isolation.InstallRefused = func() error {
		session.State = "allocated"
		return writeSeedSession(journal, session)
	}
	lease, err := isolation.Acquire(ctx, scenario, requestID)
	if err != nil {
		if session.State == "allocated" {
			_ = os.Remove(journal)
			_ = os.RemoveAll(backing)
		}
		return nil, err
	}
	routed, ok := lease.(*routingLease)
	if !ok || routed.dsn == "" {
		if lease != nil {
			_ = lease.Close(context.Background())
		}
		return nil, errors.New("workflow-health routing owner did not expose isolated seed storage")
	}
	session.State = "active"
	if err := writeSeedSession(journal, session); err != nil {
		return nil, errors.Join(fmt.Errorf("persist active workflow-health seed lease: %w", err), retireSeedSession(context.Background(), lease, journal, session))
	}
	// Never unlink, publish or recover seed parameters through a shared
	// scenario path. The target API, its lease and this private backing are
	// a single allocation, including across owner restart.
	statePath := filepath.Join(storageRoot, "seed-state.json")
	manager.WithTargetAPIBase(session.TargetBase).
		WithIsolationEnv(map[string]string{
			"DATABASE_URL":                routed.dsn,
			"PLAYBOOKS_SQLITE_DSN":        routed.dsn,
			"PLAYBOOKS_SQLITE_PATH":       filepath.Join(storageRoot, "target.db"),
			"PLAYBOOKS_SEED_STATE_DIR":    filepath.Dir(statePath),
			"TEST_GENIE_ROUTING_LEASE_ID": routed.leaseID,
			"VROOLI_STORAGE_ROOT":         storageRoot,
		}).
		WithOperationRoot(c.Owner.OperationRoot()).
		WithOperationRecorder(c.Owner.RecordOperation)
	if err := manager.Apply(ctx); err != nil {
		_ = retireSeedSession(context.Background(), lease, journal, session)
		return nil, fmt.Errorf("workflow-health seed execution failed: %w", err)
	}
	params, err := readSeedState(statePath)
	if err != nil {
		_ = retireSeedSession(context.Background(), lease, journal, session)
		return nil, err
	}
	return &nativeSeedLease{IsolationLease: lease, params: params, journal: journal}, nil
}

func (c *NativeSeedCoordinator) Recover(ctx context.Context) error {
	if c == nil || c.Owner == nil {
		return nil
	}
	root := c.Owner.SessionRoot()
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || rootInfo.Mode().Perm()&0077 != 0 {
		return errors.Join(errors.New("workflow-health seed session root is not private real state"), err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() != "backing" {
				return errors.New("unexpected workflow-health seed session directory")
			}
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		var session nativeSeedSession
		if err := readPrivateSeedSession(path, &session); err != nil {
			return err
		}
		if err := validateNativeSeedSession(root, path, session); err != nil {
			return err
		}
		if session.State == "allocated" {
			if err := os.RemoveAll(session.BackingDir); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err := c.clearSession(ctx, path, session); err != nil {
			return fmt.Errorf("recover workflow-health seed lease %q: %w", session.LeaseID, err)
		}
	}
	return nil
}

func (c *NativeSeedCoordinator) clearSession(ctx context.Context, journal string, session nativeSeedSession) error {
	client := newLeaseClient(session.TargetBase)
	clearCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	resp, err := client.ClearTestPool(clearCtx, connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: session.LeaseID}))
	if err != nil {
		return err
	}
	if resp == nil || resp.Msg == nil {
		return errors.New("target did not confirm clearing the exact workflow-health seed lease")
	}
	if err := os.RemoveAll(session.BackingDir); err != nil {
		return err
	}
	if err := os.Remove(journal); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func retireSeedSession(ctx context.Context, lease IsolationLease, journal string, session nativeSeedSession) error {
	evidence := lease.Close(ctx)
	if evidence.ClearError != "" {
		return errors.New(evidence.ClearError)
	}
	if err := os.Remove(journal); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeSeedSession(path string, session nativeSeedSession) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	if err := storage.WriteFileAtomic(path, data, 0600); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func readPrivateSeedSession(path string, session *nativeSeedSession) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return errors.New("workflow-health seed session is not bounded private state")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("workflow-health seed session identity changed")
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, session)
}
func validateNativeSeedSession(root, path string, s nativeSeedSession) error {
	if (s.Version != 1 && s.Version != 2) || uuid.Validate(s.LeaseID) != nil || filepath.Base(path) != s.LeaseID+".json" || s.TargetBase == "" || s.Scenario == "" || (s.State != "installing" && s.State != "active" && s.State != "allocated") {
		return errors.New("workflow-health seed session identity is invalid")
	}
	if _, err := leasedOrigin(s.TargetBase); err != nil {
		return err
	}
	want := filepath.Join(root, "backing", s.LeaseID)
	if s.BackingDir != want {
		return errors.New("workflow-health seed session paths escape their identity")
	}
	return nil
}
func readSeedState(path string) (map[string]any, error) {
	info, err := os.Lstat(path)
	// Database-only setup may succeed without producing browser inputs.
	// Declared seed keys are checked independently before any dispatch.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load seed state: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxSeedStateBytes {
		return nil, errors.New("seed state is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var values map[string]any
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("seed state changed before opening")
	}
	limited := &io.LimitedReader{R: file, N: maxSeedStateBytes + 1}
	decoder := json.NewDecoder(limited)
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return nil, fmt.Errorf("decode seed state: %w", err)
	}
	if values == nil || decoder.Decode(new(any)) != io.EOF || limited.N == 0 {
		return nil, errors.New("seed state must contain exactly one parameter object")
	}
	return values, nil
}

type nativeSeedLease struct {
	IsolationLease
	params  map[string]any
	journal string
}

func (l *nativeSeedLease) InitialParams() map[string]any { return l.params }
func (l *nativeSeedLease) Close(ctx context.Context) IsolationEvidence {
	evidence := l.IsolationLease.Close(ctx)
	if evidence.ClearError == "" {
		if err := os.Remove(l.journal); err != nil && !errors.Is(err, os.ErrNotExist) {
			evidence.ClearError = err.Error()
		}
	}
	return evidence
}

var _ SeedCoordinator = (*NativeSeedCoordinator)(nil)
