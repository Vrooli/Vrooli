package registry_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"search-hub/internal/registry"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestCatalogInvalidationAndRecovery(t *testing.T) {
	store, db, _, _ := newStoreWithAuthority(t)
	d := validActive()
	_, _, err := store.Upsert(t.Context(), d, "")
	require.NoError(t, err)
	read := func() []*registryv1.ProviderDescriptor {
		all, err := store.List(t.Context(), registry.ListFilter{})
		require.NoError(t, err)
		return all
	}
	read()[0].Endpoint.GetHttpJson().Path = "mutated"
	require.Equal(t, d.Endpoint.GetHttpJson().Path, read()[0].Endpoint.GetHttpJson().Path)
	_, err = db.Exec("UPDATE providers SET scope=99")
	require.NoError(t, err)
	for range 2 {
		rows, err := store.List(t.Context(), registry.ListFilter{})
		require.ErrorContains(t, err, "inconsistent registry columns")
		require.Nil(t, rows)
	}
	_, err = db.Exec("UPDATE providers SET scope=?", d.Scope)
	require.NoError(t, err)
	require.Len(t, read(), 1)
	_, err = db.Exec("DELETE FROM providers")
	require.NoError(t, err)
	require.Empty(t, read())
}

// Simulate a second writer withdrawing a provider after the rows were
// decoded, immediately before the reader's publication check.
type revokeAfterScan struct {
	*sql.DB
	scanned bool
}

func (d *revokeAfterScan) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	d.scanned = true
	return d.DB.QueryContext(ctx, q, args...)
}
func (d *revokeAfterScan) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	if d.scanned {
		d.scanned = false
		if _, err := d.DB.Exec("DELETE FROM providers WHERE provider_id='cli-health.commands'"); err != nil {
			panic(err)
		}
	}
	return d.DB.QueryRowContext(ctx, q, args...)
}

func TestCatalogRevocationDuringPublication(t *testing.T) {
	store, db, authority, clock := newStoreWithAuthority(t)
	_, _, err := store.Upsert(t.Context(), validActive(), "")
	require.NoError(t, err)
	reader := registry.NewSQLiteStoreWithCredentialAuthority(&revokeAfterScan{DB: db}, clock, authority, nil)
	got, err := reader.List(t.Context(), registry.ListFilter{})
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestCatalogConcurrentRegistration(t *testing.T) {
	writer, db, authority, clock := newStoreWithAuthority(t)
	reader := registry.NewSQLiteStoreWithCredentialAuthority(db, clock, authority, nil)
	var wg sync.WaitGroup
	for n := range 12 {
		wg.Go(func() {
			d := validActive()
			d.ProviderId = fmt.Sprintf("provider-%02d", n)
			if _, _, err := writer.Upsert(t.Context(), d, ""); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			all, err := reader.List(t.Context(), registry.ListFilter{})
			if err != nil {
				t.Error(err)
				return
			}
			for i := 1; i < len(all); i++ {
				if all[i-1].ProviderId >= all[i].ProviderId {
					t.Error("invalid ordering")
				}
			}
		})
	}
	wg.Wait()
	all, err := reader.List(t.Context(), registry.ListFilter{})
	require.NoError(t, err)
	require.Len(t, all, 12)
}

func BenchmarkRegistryRead(b *testing.B) {
	dsn, err := storage.SQLiteDSNAt(filepath.Join(b.TempDir(), "registry.db"), storage.SQLiteTuning{})
	require.NoError(b, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(b, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(registry.Schema())
	require.NoError(b, err)
	store := registry.NewSQLiteStoreWithCredentialAuthority(db, schedule.System(), newMemoryCredentialAuthority(), nil)
	for n := range 100 {
		d := validActive()
		d.ProviderId = fmt.Sprintf("provider-%02d", n)
		_, _, err := store.Upsert(b.Context(), d, "")
		require.NoError(b, err)
	}
	// The previous List path is retained only as a benchmark control.
	decode := func(ctx context.Context) error {
		rows, err := db.QueryContext(ctx, "SELECT descriptor FROM providers WHERE state=1 ORDER BY provider_id")
		if err != nil {
			return err
		}
		defer rows.Close()
		var all []*registryv1.ProviderDescriptor
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			d := new(registryv1.ProviderDescriptor)
			if err := protojson.Unmarshal([]byte(raw), d); err != nil {
				return err
			}
			all = append(all, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(all) != 100 {
			return fmt.Errorf("decoded %d providers", len(all))
		}
		return nil
	}
	snapshot := func(ctx context.Context) error {
		all, err := store.List(ctx, registry.ListFilter{State: 1})
		if err != nil {
			return err
		}
		if len(all) != 100 {
			return fmt.Errorf("listed %d providers", len(all))
		}
		return nil
	}
	write := func() error {
		_, err := db.Exec("UPDATE providers SET descriptor=descriptor WHERE provider_id='provider-00'")
		return err
	}
	for _, tc := range []struct {
		name string
		read func(context.Context) error
	}{{"decode", decode}, {"snapshot", snapshot}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := tc.read(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"-parallel-1pct-writes", func(b *testing.B) {
			b.ReportAllocs()
			var n atomic.Uint64
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if n.Add(1)%100 == 0 {
						if err := write(); err != nil {
							b.Error(err)
							return
						}
					}
					if err := tc.read(b.Context()); err != nil {
						b.Error(err)
						return
					}
				}
			})
		})
	}
	b.Run("snapshot-one-owner", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			selected, err := store.List(b.Context(), registry.ListFilter{State: 1, ProviderID: "provider-50"})
			if err != nil || len(selected) != 1 || selected[0].ProviderId != "provider-50" {
				b.Fatal("expected provider-50", err)
			}
		}
	})
	b.Run("snapshot-reload", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := write(); err != nil {
				b.Fatal(err)
			}
			if err := snapshot(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

type pausedCatalogDB struct {
	*sql.DB
	entered, release chan struct{}
	scans            atomic.Int32
	waiting          chan struct{}
}

func (d *pausedCatalogDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if d.scans.Add(1) == 1 {
		close(d.entered)
		select {
		case <-d.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return d.DB.QueryContext(ctx, q, args...)
}
func (d *pausedCatalogDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	row := d.DB.QueryRowContext(ctx, q, args...)
	if d.scans.Load() == 1 {
		select {
		case d.waiting <- struct{}{}:
		default:
		}
	}
	return row
}

func TestCatalogCancellationWhileAnotherReaderRebuilds(t *testing.T) {
	_, db, authority, clock := newStoreWithAuthority(t)
	paused := &pausedCatalogDB{DB: db, entered: make(chan struct{}), release: make(chan struct{}), waiting: make(chan struct{}, 1)}
	reader := registry.NewSQLiteStoreWithCredentialAuthority(paused, clock, authority, nil)
	read := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() { _, err := reader.List(ctx, registry.ListFilter{}); done <- err }()
		return done
	}
	first := read(t.Context())
	defer func() { close(paused.release); require.NoError(t, <-first) }()
	select {
	case <-paused.entered:
	case <-time.After(time.Second):
		t.Fatal("rebuild not started")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	second := read(ctx)
	select {
	case <-paused.waiting:
	case <-time.After(time.Second):
		t.Fatal("waiter did not read revision")
	}
	select {
	case err := <-second:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("cancelled waiter stuck behind registry rebuild")
	}
	require.EqualValues(t, 1, paused.scans.Load())
}
