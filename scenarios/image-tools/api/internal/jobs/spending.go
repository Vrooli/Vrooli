package jobs

import (
	"context"
	"fmt"
	"time"
)

// Share this exact predicate with the partial index. Reading a budget must
// not scan every local edit or mistake route_estimated_cost_usd for a charge.
const chargeRows = `finished_at<>'' AND (instr(meta,'"cost_usd"') OR instr(meta,'\"cost_usd\"'))`

// CloudLedger reads pending and finished costs in one SQLite snapshot. A job
// finishing between two reads could otherwise vanish from both. Host limits
// span every owner. Only the admission engine can see the unpartitioned rows.
func (m *Manager) CloudLedger(ctx context.Context, limit int) (finished, pending []Job, err error) {
	if limit <= 0 {
		limit = 1000
	}
	// Sort parsed timestamps because historical rows can have different offsets.
	// A quote alone (route_estimated_cost_usd) must not exhaust the history limit.
	// Failed attempts carry their costs inside a JSON-encoded evidence string.
	const query = `WITH charges AS (
 SELECT id, owner_key, state, created_at, finished_at, meta, NULL AS payload
 FROM jobs WHERE ` + chargeRows + `
 ORDER BY julianday(finished_at) DESC, id LIMIT ?
 ) SELECT * FROM charges UNION ALL
 SELECT id, owner_key, state, created_at, '', '', payload FROM jobs WHERE state IN (?,?,?,?)`
	rows, err := m.st.db.QueryContext(ctx, query, limit, string(StateQueued), string(StateAdmitting), string(StateRunning), string(StateCanceling))
	if err != nil {
		return nil, nil, fmt.Errorf("jobs: read cloud ledger: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var j Job
		var created, at, meta string
		if err := rows.Scan(&j.ID, &j.Owner, &j.State, &created, &at, &meta, &j.Payload); err != nil {
			return nil, nil, err
		}
		if at == "" {
			j.CreatedAt, err = time.Parse(jobTimeFormat, created)
			if err != nil {
				return nil, nil, err
			}
			pending = append(pending, j)
			continue
		}
		j.Meta = decodeMeta(meta)
		j.FinishedAt = parseTimePtr(at)
		if j.Meta == nil || j.FinishedAt == nil {
			return nil, nil, fmt.Errorf("jobs: incomplete cloud receipt")
		}
		finished = append(finished, j)
	}
	return finished, pending, rows.Err()
}
