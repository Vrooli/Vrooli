package scenarioruntime

import (
	"context"
	"regexp"
)

var retainedID = regexp.MustCompile(`[a-f0-9]{64}`)

// RuntimeReleaseReferences reads the registry in one snapshot. Include older
// generations and rollback evidence embedded in steps, even when the latest
// generation appears healthy. Extra hashes conservatively retain a release.
func (s *SQLiteStore) RuntimeReleaseReferences(ctx context.Context, scenario, variant string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
WITH generations AS (
 SELECT instance_id, runtime_release_id, working_dir, build_identity FROM runtime_instances
 WHERE scenario = ? AND variant = ?
)
SELECT runtime_release_id || ' ' || working_dir || ' ' || build_identity FROM generations
UNION ALL SELECT h.runtime_release_id || ' ' || h.build_identity FROM runtime_health_snapshots h JOIN generations USING (instance_id)
UNION ALL SELECT p.command FROM runtime_process_refs p JOIN generations USING (instance_id)
UNION ALL SELECT steps_json || ' ' || initiator_argv FROM runtime_start_operations WHERE scenario = ? AND variant = ?`, scenario, variant, scenario, variant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var evidence string
		if err := rows.Scan(&evidence); err != nil {
			return nil, err
		}
		ids = append(ids, retainedID.FindAllString(evidence, -1)...)
	}
	return ids, rows.Err()
}
