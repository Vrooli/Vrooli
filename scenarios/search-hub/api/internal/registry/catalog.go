package registry

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	"google.golang.org/protobuf/proto"
)

// Only static descriptors are shared. Eligibility, health and demotion remain
// request decisions. Concurrent readers never wait for another reader's clones.
type descriptorCatalog struct {
	rebuild chan struct{}
	current atomic.Pointer[descriptorSnapshot]
}

type descriptorSnapshot struct {
	revision  string
	providers []*registryv1.ProviderDescriptor
	byID      map[string]*registryv1.ProviderDescriptor
}

func (s *sqliteStore) List(ctx context.Context, filter ListFilter) ([]*registryv1.ProviderDescriptor, error) {
	snapshot, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	candidates := snapshot.providers
	if id := strings.TrimSpace(filter.ProviderID); id != "" {
		candidates = nil
		if d := snapshot.byID[id]; d != nil {
			candidates = []*registryv1.ProviderDescriptor{d}
		}
	}
	out := make([]*registryv1.ProviderDescriptor, 0, len(candidates))
	hasType := strings.TrimSpace(filter.Type) != ""
	for _, d := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if filter.State != 0 && int32(d.State) != filter.State || filter.Bucket != 0 && int32(d.Bucket) != filter.Bucket || hasType && filter.Type != d.Type {
			continue
		}
		out = append(out, proto.CloneOf(d))
	}
	return out, nil
}

func (s *sqliteStore) revision(ctx context.Context) (string, error) {
	var revision string
	if err := s.db.QueryRowContext(ctx, "SELECT revision FROM provider_registry_revision WHERE singleton=1").Scan(&revision); err != nil {
		return "", fmt.Errorf("read provider registry revision: %w", err)
	}
	return revision, nil
}

func (s *sqliteStore) snapshot(ctx context.Context) (*descriptorSnapshot, error) {
	revision, err := s.revision(ctx)
	if err != nil {
		return nil, err
	}
	if current := s.catalog.current.Load(); current != nil && current.revision == revision {
		return current, nil
	}
	select {
	case s.catalog.rebuild <- struct{}{}:
		defer func() { <-s.catalog.rebuild }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Bracket the ordered SQLite read with revision checks. A registration or
	// withdrawal during decoding invalidates the whole candidate. Bound retries
	// under sustained churn and never fall back to a stale generation.
	for range 3 {
		before, err := s.revision(ctx)
		if err != nil {
			return nil, err
		}
		if current := s.catalog.current.Load(); current != nil && current.revision == before {
			return current, nil
		}
		next, err := s.loadDescriptors(ctx, before)
		if err != nil {
			return nil, err
		}
		after, err := s.revision(ctx)
		if err != nil {
			return nil, err
		}
		if before == after {
			s.catalog.current.Store(next)
			return next, nil
		}
	}
	return nil, fmt.Errorf("provider registry changed during three successive reads")
}

func (s *sqliteStore) loadDescriptors(ctx context.Context, revision string) (*descriptorSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT provider_id,provider_group,bucket,type,state,scope,descriptor FROM providers ORDER BY provider_id")
	if err != nil {
		return nil, fmt.Errorf("query providers: %w", err)
	}
	defer rows.Close()
	snapshot := &descriptorSnapshot{revision: revision, byID: make(map[string]*registryv1.ProviderDescriptor)}
	for rows.Next() {
		var id, group, typ, blob string
		var bucket, state, scope int32
		if err := rows.Scan(&id, &group, &bucket, &typ, &state, &scope, &blob); err != nil {
			return nil, fmt.Errorf("scan provider: %w", err)
		}
		d, err := unmarshalDescriptor(blob)
		if err != nil {
			return nil, err
		}
		if id != d.ProviderId || id != strings.TrimSpace(id) || group != d.ProviderGroup || typ != d.Type || bucket != int32(d.Bucket) || state != int32(d.State) || scope != int32(d.Scope) {
			return nil, fmt.Errorf("provider %q has inconsistent registry columns", id)
		}
		if err := Validate(d); err != nil {
			return nil, fmt.Errorf("invalid stored provider %q: %w", id, err)
		}
		snapshot.providers = append(snapshot.providers, d)
		snapshot.byID[id] = d
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate providers: %w", err)
	}
	return snapshot, nil
}
