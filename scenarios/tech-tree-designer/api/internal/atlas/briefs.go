package atlas

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

// A worksheet numbers its checks. A changed requirement under an existing ID
// would give an earlier observation a different meaning. Editing the scope is
// a new brief-event. Redo can restore the original document after an undo.
func checkBriefIdentity(ctx context.Context, tx *sql.Tx, world string, c *pb.Change) error {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT b.json FROM atlas_document d JOIN atlas_body b ON b.digest=d.digest
 WHERE d.world_id=? AND d.kind=? AND d.id=? ORDER BY d.revision DESC LIMIT 1`, world, c.Kind, c.Id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if raw == c.Json {
		return nil
	}
	before, err := object(raw)
	if err != nil {
		return err
	}
	after, err := object(c.Json)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return invalid("%s %q already identifies different work. Keep the original and record a new event or issue a new brief", c.Kind, c.Id)
	}
	return nil
}

// Check the final state so undo can remove the first event and its brief
// together. An event left alone could attach to unrelated work after a fork.
func validateBriefLinks(ctx context.Context, tx *sql.Tx, world string, revision uint32) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT e.id FROM atlas_document e JOIN atlas_body b ON b.digest=e.digest
 WHERE e.world_id=? AND e.kind='brief-event' AND e.until_revision IS NULL
 AND (json_type(b.json,'$.brief') IS NOT 'text' OR NOT EXISTS (
 SELECT 1 FROM atlas_document p WHERE p.world_id=e.world_id AND p.kind='brief'
 AND p.id=json_extract(b.json,'$.brief') AND p.until_revision IS NULL
 )) LIMIT 1`, world).Scan(&id)
	if err == nil {
		return invalid("brief event %q needs its original work plan", id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// A release or undo retires a ticket. Only a redo of the same immutable
	// event can bring it back. Previous replies must never fit another plan.
	err = tx.QueryRowContext(ctx, `SELECT min(e.id)
        FROM atlas_document e JOIN atlas_body b ON b.digest=e.digest
        WHERE e.world_id=? AND e.kind='brief-event'
          AND json_extract(b.json,'$.action.type') IN ('claim','correct')
          AND json_type(b.json,'$.action.ticket')='text'
        GROUP BY json_extract(b.json,'$.action.ticket')
        HAVING max(e.revision)=? AND count(DISTINCT e.id)>1 LIMIT 1`, world, revision).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return invalid("use a fresh ticket, event %q conflicts with a prior claim or correction", id)
}
