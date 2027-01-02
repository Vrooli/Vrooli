package studio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type ResourceUse struct {
	VersionID  string `json:"versionId"`
	WorkID     string `json:"workId"`
	Context    string `json:"context"`
	Kind       string `json:"kind"`
	ResourceID string `json:"resourceId"`
	Revision   string `json:"revision"`
}
type Assessment struct {
	ResourceUse
	Source        string `json:"source"`
	Note          string `json:"note"`
	Fidelity      *int   `json:"fidelity,omitempty"`
	Execution     *int   `json:"execution,omitempty"`
	Effectiveness *int   `json:"effectiveness,omitempty"`
	Reliability   *int   `json:"reliability,omitempty"`
	UpdatedAt     string `json:"updatedAt"`
}

func (a Assessment) valid() bool {
	if (a.Source != "operator" && a.Source != "ai") || strings.TrimSpace(a.Note) == "" {
		return false
	}
	rated := false
	for _, v := range []*int{a.Fidelity, a.Execution, a.Effectiveness, a.Reliability} {
		if v != nil {
			if *v < 1 || *v > 5 {
				return false
			}
			rated = true
		}
	}
	return rated
}

// The trace is mutable. Rejoin it on every read, including the version's
// snapshot hash so replacing a version cannot relabel old assessments.
const confirmedUses = `SELECT DISTINCT 'work' context,v.id version_id,w.id work_id,
 coalesce(v.source_hash,'') snapshot,
 j.value->>'$.kind' kind,j.value->>'$.resourceId' resource_id,j.value->>'$.revision' revision
 FROM inputs i JOIN versions v ON i.version_id=v.id JOIN works w ON v.work_id=w.id,
 json_each(i.payload_json,'$.resourceUses') j
 WHERE w.archived=0 AND json_type(i.payload_json,'$.resourceUses')='array'
 AND CASE WHEN j.type='object' THEN json_type(j.value,'$.confirmed')='true'
 AND json_type(j.value,'$.kind')='text' AND json_type(j.value,'$.resourceId')='text'
 AND json_type(j.value,'$.revision')='text' END`

const showcaseUses = ` UNION SELECT 'showcase',id,id,'',kind,resource_id,revision FROM lab_jobs WHERE status='complete'`

func (s *Studio) handleEvidence(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var a Assessment
	post := r.Method == http.MethodPost
	if post {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		dec.DisallowUnknownFields()
		if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF || !a.valid() {
			writeErr(w, 400, "invalid_assessment", "Provide an AI or operator assessment with a note and at least one integer rating from 1 to 5.")
			return
		}
		// Browser intent guard only. Authentication requires a trusted deployment boundary.
		if a.Source == "operator" && r.Header.Get("Sec-Fetch-Site") != "same-origin" && r.Header.Get("Sec-Fetch-Site") != "same-site" {
			writeErr(w, 403, "browser_required", "Use the Web Studio review interface for operator ratings.")
			return
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		mapErr(w, err)
		return
	}
	defer tx.Rollback()
	query := confirmedUses + showcaseUses
	rows, err := tx.QueryContext(ctx, `WITH uses AS (`+query+`)
 SELECT u.context,u.version_id,u.work_id,u.snapshot,u.kind,u.resource_id,u.revision,coalesce(e.payload,'')
 FROM uses u LEFT JOIN resource_evidence e USING(context,version_id,snapshot,kind,resource_id,revision)
 WHERE trim(u.kind)<>'' AND trim(u.resource_id)<>'' AND lower(trim(u.revision)) NOT IN ('','unknown','current','latest')
 ORDER BY u.context,u.version_id,u.kind,u.resource_id,u.revision,e.source`)
	if err != nil {
		mapErr(w, err)
		return
	}
	defer rows.Close()
	uses := []ResourceUse{}
	entries := []Assessment{}
	q := r.URL.Query()
	found := false
	var snapshot string
	for rows.Next() {
		var u ResourceUse
		var hash, payload string
		if err = rows.Scan(&u.Context, &u.VersionID, &u.WorkID, &hash, &u.Kind, &u.ResourceID, &u.Revision, &payload); err != nil {
			mapErr(w, err)
			return
		}
		if post {
			a.WorkID = u.WorkID
			if a.ResourceUse == u {
				found = true
				snapshot = hash
				break
			}
			continue
		}
		if q.Get("kind") != "" && q.Get("kind") != u.Kind || q.Get("resourceId") != "" && q.Get("resourceId") != u.ResourceID || q.Get("revision") != "" && q.Get("revision") != u.Revision || q.Get("versionId") != "" && q.Get("versionId") != u.VersionID || q.Get("context") != "" && q.Get("context") != u.Context {
			continue
		}
		if len(uses) == 0 || uses[len(uses)-1] != u {
			uses = append(uses, u)
		}
		if payload != "" {
			var entry Assessment
			if err = json.Unmarshal([]byte(payload), &entry); err != nil {
				mapErr(w, err)
				return
			}
			entries = append(entries, entry)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		mapErr(w, err)
		return
	}
	if !post {
		writeJSON(w, 200, map[string]any{"uses": uses, "entries": entries, "support": summarizeAssessments(entries)})
		return
	}
	if !found {
		writeErr(w, 422, "unconfirmed_use", "No confirmed use matches this exact version, resource and revision.")
		return
	}
	a.UpdatedAt = nowISO()
	raw, _ := json.Marshal(a)
	_, err = tx.ExecContext(ctx, `INSERT INTO resource_evidence(context,version_id,snapshot,kind,resource_id,revision,source,payload) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET payload=excluded.payload`, a.Context, a.VersionID, snapshot, a.Kind, a.ResourceID, a.Revision, a.Source, string(raw))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, 200, a)
}

// Preserve the original full legacy score maps. Only the old five-axis
// summaries could include placeholders. Explicit entry ratings take priority.
func (s *Studio) migrateLegacyScores(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var done bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='legacy_score_backup')").Scan(&done); err != nil || done {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE TABLE legacy_score_backup AS
 SELECT version_id,scores_json FROM feedback WHERE json_valid(scores_json)
 AND json_type(scores_json,'$.clarity') IS NOT NULL AND json_type(scores_json,'$.art') IS NOT NULL
 AND json_type(scores_json,'$.motion') IS NOT NULL AND json_type(scores_json,'$.craft') IS NOT NULL
 AND json_type(scores_json,'$.conversion') IS NOT NULL`)
	if err != nil {
		return err
	}
	for axis, placeholder := range legacyDefaultScores {
		_, err = tx.ExecContext(ctx, `UPDATE feedback SET scores_json=json_remove(scores_json,?)
 WHERE version_id IN (SELECT version_id FROM legacy_score_backup)
 AND json_extract(scores_json,?)=? AND NOT EXISTS (
 SELECT 1 FROM feedback_entries e WHERE e.version_id=feedback.version_id
 AND json_valid(e.ratings_json) AND json_type(e.ratings_json,?) IS NOT NULL)`, "$."+axis, "$."+axis, placeholder, "$."+axis)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
