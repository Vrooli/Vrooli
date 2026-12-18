package aidoor

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"sync"
	"time"
)

const batchRunningCheckPageSize = 128
const batchRunningCheckTimeout = time.Second

type batchRunningWatch struct {
	binding batchBinding
	context context.Context
	cancel  context.CancelFunc
}

type batchRunningMonitor struct {
	stop    context.CancelFunc
	watches map[*batchRunningWatch]struct{}
}

// A local monitor shares reads across the active requests on one database
// pool. PostgreSQL remains the authority for cross-replica cancellation.
var batchRunningMonitors = struct {
	sync.Mutex
	byPool map[*sql.DB]*batchRunningMonitor
}{byPool: make(map[*sql.DB]*batchRunningMonitor)}

func (s BatchStore) watchRunning(ctx context.Context, b batchBinding, cancel context.CancelFunc) func() {
	watch := &batchRunningWatch{binding: b, context: ctx, cancel: cancel}
	batchRunningMonitors.Lock()
	monitor := batchRunningMonitors.byPool[s.DB]
	if monitor == nil {
		poolContext, stop := context.WithCancel(context.Background())
		monitor = &batchRunningMonitor{stop: stop, watches: make(map[*batchRunningWatch]struct{})}
		batchRunningMonitors.byPool[s.DB] = monitor
		go s.monitorRunning(poolContext, monitor)
	}
	monitor.watches[watch] = struct{}{}
	batchRunningMonitors.Unlock()

	return func() {
		batchRunningMonitors.Lock()
		defer batchRunningMonitors.Unlock()
		if _, active := monitor.watches[watch]; !active {
			return
		}
		delete(monitor.watches, watch)
		if len(monitor.watches) == 0 {
			delete(batchRunningMonitors.byPool, s.DB)
			monitor.stop()
		}
	}
}

func (s BatchStore) monitorRunning(ctx context.Context, monitor *batchRunningMonitor) {
	ticker := time.NewTicker(batchCancellationCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			batchRunningMonitors.Lock()
			watches := make([]*batchRunningWatch, 0, len(monitor.watches))
			for watch := range monitor.watches {
				if watch.context.Err() == nil {
					watches = append(watches, watch)
				}
			}
			batchRunningMonitors.Unlock()
			sort.Slice(watches, func(i, j int) bool { return watches[i].binding.ID < watches[j].binding.ID })
			for page := range slices.Chunk(watches, batchRunningCheckPageSize) {
				s.checkRunningPage(ctx, page)
			}
		}
	}
}

func (s BatchStore) checkRunningPage(ctx context.Context, watches []*batchRunningWatch) {
	ids := make([]string, 0, len(watches))
	for _, watch := range watches {
		ids = append(ids, watch.binding.ID)
	}
	check, stop := context.WithTimeout(ctx, batchRunningCheckTimeout)
	defer stop()
	running, err := s.runningScopes(check, ids)
	for _, watch := range watches {
		scope, found := running[watch.binding.ID]
		if err != nil || !found || scope != watch.binding.BatchScope {
			watch.cancel()
		}
	}
}

func (s BatchStore) runningScopes(ctx context.Context, ids []string) (map[string]BatchScope, error) {
	if len(ids) == 0 {
		return map[string]BatchScope{}, nil
	}
	placeholders, args := batchTextPlaceholders(ids, 1)
	rows, err := s.DB.QueryContext(ctx, `SELECT d.operation_id,d.account_id,d.actor_id,d.app_key,d.feature_id,r.livemode
		FROM ai_batch_deliveries d`+batchReservationJoin+`
		WHERE d.operation_id IN (`+placeholders+`) AND d.phase='running' AND d.expires_at>statement_timestamp()
		AND r.livemode IS NOT NULL AND r.status='pending' AND r.expires_at>statement_timestamp()`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scopes := make(map[string]BatchScope, len(ids))
	for rows.Next() {
		var id string
		var scope BatchScope
		if err := rows.Scan(&id, &scope.Account, &scope.Actor, &scope.App, &scope.Feature, &scope.liveMode); err != nil {
			return nil, err
		}
		scopes[id] = scope
	}
	return scopes, rows.Err()
}
