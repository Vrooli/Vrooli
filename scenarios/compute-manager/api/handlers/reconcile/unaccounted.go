package reconcile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/provider"
	internalreconcile "compute-manager/internal/reconcile"
	reconcilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile"
)

const insertFinding = `INSERT INTO reconcile_findings
 (id,observed_at,kind,provider,provider_instance_id,instance_id,status,detail_json)
 SELECT ?,?,?,?,?,?,?,?`

const activeUnaccounted = `kind='unaccounted_at_provider' AND status IN ('open','quarantined') AND instance_id=''`

// One active finding per provider target. Keep the first observation and any
// operator mark across restarts. SQLite serializes the guarded insert.
func recordUnaccounted(ctx context.Context, database db, item *reconcilev1.Finding) error {
	if item.ProviderInstanceId == "" {
		return errors.New("missing provider identity in reconciliation")
	}
	const target = activeUnaccounted + ` AND provider=? AND provider_instance_id=?`
	_, err := database.ExecContext(ctx, insertFinding+` WHERE NOT EXISTS (SELECT 1 FROM reconcile_findings WHERE `+target+`)`,
		item.Id, item.ObservedAt.AsTime().Format(time.RFC3339Nano), "unaccounted_at_provider", item.Provider, item.ProviderInstanceId, "", "open", fmt.Sprintf(`{"detail":%q}`, item.Detail), item.Provider, item.ProviderInstanceId)
	if err != nil {
		return err
	}
	var observed string
	err = database.QueryRowContext(ctx, `SELECT id,observed_at,status FROM reconcile_findings WHERE `+target+`
 ORDER BY status='quarantined' DESC,observed_at DESC LIMIT 1`, item.Provider, item.ProviderInstanceId).Scan(&item.Id, &observed, &item.Status)
	if err == nil {
		item.ObservedAt = stamp(observed)
	}
	return err
}

// An omitted inventory row is insufficient to close a provider-only finding.
// A matched local record ends the discrepancy, not the provider's billing.
func checkUnaccounted(ctx context.Context, database db, p provider.Provider, local []internalreconcile.Local, observed []internalreconcile.Finding) error {
	present := make(map[string]bool, len(observed))
	for _, item := range observed {
		if item.Kind == internalreconcile.ProviderOnly {
			present[item.ProviderID] = true
		}
	}
	matched := make(map[string]bool, len(local))
	for _, item := range local {
		matched[item.ProviderID] = true
	}
	rows, err := database.QueryContext(ctx, `SELECT DISTINCT provider_instance_id FROM reconcile_findings WHERE provider=? AND `+activeUnaccounted, p.Name())
	if err != nil {
		return err
	}
	var missing []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if id != "" && !present[id] {
			missing = append(missing, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range missing {
		status := "matched"
		if !matched[id] {
			if _, err := p.Describe(ctx, id); !errors.Is(err, provider.ErrInstanceNotFound) {
				continue
			}
			status = "absent"
		}
		if _, err := database.ExecContext(ctx, `UPDATE reconcile_findings SET status=? WHERE provider=? AND provider_instance_id=? AND `+activeUnaccounted, status, p.Name(), id); err != nil {
			return err
		}
	}
	return ctx.Err()
}
