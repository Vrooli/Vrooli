package prose

import "context"

// RunSummary is a separate projection so new fields on a run cannot leak into
// the list by default. Fetch the complete record only when opening a draft.
type RunSummary struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	Status    string `json:"status"`
	Summary   bool   `json:"summary"`
	Request   struct {
		Message      string `json:"message"`
		Mode         string `json:"mode,omitempty"`
		Model        string `json:"model,omitempty"`
		Research     bool   `json:"research,omitempty"`
		LocalOnly    bool   `json:"localOnly,omitempty"`
		Count        int    `json:"count,omitempty"`
		MaterialFrom string `json:"materialFrom,omitempty"`
		RevisionOf   string `json:"revisionOf,omitempty"`
		Version      int    `json:"version,omitempty"`
	} `json:"request"`
}

func (s *Studio) History(ctx context.Context) ([]RunSummary, error) {
	rows, err := s.service.db.QueryContext(ctx, `SELECT id,created,status,
 substr(coalesce(payload->>'$.request.message',''),1,120),
 coalesce(payload->>'$.request.mode',''), coalesce(payload->>'$.request.model',''),
 coalesce(payload->>'$.request.research',0), coalesce(payload->>'$.request.localOnly',0),
 coalesce(json_array_length(payload,'$.drafts'),case when status='done' then 0 else payload->>'$.request.count' end,0),
 coalesce(payload->>'$.request.materialFrom',''),coalesce(payload->>'$.request.revisionOf',''), coalesce(payload->>'$.request.version',0)
 FROM studio_runs WHERE NOT EXISTS (SELECT 1 FROM desk_requests WHERE run_id=studio_runs.id) AND coalesce(json_extract(payload,'$.request.showcase'),0)=0 ORDER BY created DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunSummary{}
	for rows.Next() {
		v := RunSummary{Summary: true}
		b := &v.Request
		if err = rows.Scan(&v.ID, &v.CreatedAt, &v.Status, &b.Message, &b.Mode, &b.Model, &b.Research, &b.LocalOnly, &b.Count, &b.MaterialFrom, &b.RevisionOf, &b.Version); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
