package eval

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/vrooli/api-core/database"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	"google.golang.org/protobuf/encoding/protojson"
)

type SuiteQuality struct {
	Suite      *evalv1.EvalSuite
	Runs       []*evalv1.EvalRun
	Validation *CorpusValidationRecord
}

// ReadProviderQuality takes one snapshot for the requested providers. Empty
// histories are explicit. A malformed suite invalidates only its owner.
func ReadProviderQuality(ctx context.Context, db database.SchemaQuerier, ids []string) (map[string][]SuiteQuality, error) {
	out := make(map[string][]SuiteQuality, len(ids))
	for _, id := range ids {
		out[id] = nil
	}
	if len(ids) == 0 {
		return out, nil
	}
	scope, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, providerQualitySQL, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, key, descriptor, history string
		var created, validation sql.NullString
		if err := rows.Scan(&id, &key, &descriptor, &created, &validation, &history); err != nil {
			return nil, err
		}
		if _, ok := out[id]; !ok {
			continue
		}
		suite, err := unmarshalSuite(descriptor)
		if err != nil || suite.GetSuiteId() != key || suite.GetProviderId() != id {
			delete(out, id)
			continue
		}
		var list evalv1.ListRunsResponse
		if err := protojson.Unmarshal([]byte(`{"runs":`+history+`}`), &list); err != nil {
			delete(out, id)
			continue
		}
		q := SuiteQuality{Suite: suite, Runs: list.Runs}
		if created.Valid {
			q.Validation, err = decodeCorpusValidation(created.String, validation.String)
			if err != nil {
				delete(out, id)
				continue
			}
		}
		out[id] = append(out[id], q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Limit each indexed history before aggregation. Keep malformed rows
// visible as null so decoding fails closed without aborting sibling reads.
const providerQualitySQL = `
 SELECT s.provider_id,s.suite_id,s.descriptor,v.created_at,v.result,
 (SELECT json_group_array(CASE WHEN json_valid(result) THEN ` + runSummaryProjection + ` END)
 FROM (SELECT result FROM eval_runs r WHERE r.suite_id=s.suite_id
 AND CASE WHEN json_valid(result) THEN json_extract(result,'$.tier')='provider_direct' ELSE 1 END
 ORDER BY r.created_at DESC,r.run_id DESC LIMIT 20))
 FROM eval_suites s
 LEFT JOIN eval_corpus_validations v ON v.id=(
 SELECT id FROM eval_corpus_validations WHERE suite_id=s.suite_id ORDER BY created_at DESC,id DESC LIMIT 1)
 WHERE s.provider_id IN (SELECT value FROM json_each(?))
 ORDER BY s.suite_id`
