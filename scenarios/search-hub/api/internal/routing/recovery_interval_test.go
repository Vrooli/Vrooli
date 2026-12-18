package routing

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	internalregistry "search-hub/internal/registry"
)

type slowSweep struct{ starts []time.Time }

func (l *slowSweep) List(ctx context.Context, _ internalregistry.ListFilter) ([]*registryv1.ProviderDescriptor, error) {
	l.starts = append(l.starts, time.Now())
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(2 * time.Minute):
		return nil, nil
	}
}

func TestRecoverySweepsWaitAfterSlowCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &slowSweep{}
		r := NewRouter(Deps{Lister: l})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		go r.RunRecoveryProbes(ctx, 0, "")
		time.Sleep(253 * time.Second)
		synctest.Wait()
		require.Len(t, l.starts, 2)
		for _, stamp := range l.starts {
			delay := stamp.Sub(start)
			require.GreaterOrEqual(t, delay, time.Minute)
			require.LessOrEqual(t, delay, 66*time.Second)
			start = stamp.Add(2 * time.Minute)
		}
		cancel()
		synctest.Wait()
		time.Sleep(5 * time.Minute)
		require.Len(t, l.starts, 2)
	})
}
