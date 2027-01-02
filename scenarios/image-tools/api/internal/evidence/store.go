package evidence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"image-tools/internal/access"
)

type Database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Store struct{ db Database }

func New(db Database) *Store { return &Store{db} }

var ErrPair = errors.New("choose two different models that finished the same task, with a new result from each")

// Prefer records a Studio choice as one positive signal. A typed note or
// explicit score always wins, even if both requests reach storage together.
func (s *Store) Prefer(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `
 INSERT INTO model_evidence (kind,owner_key,operation,model_id,job_id,recorded_at,actor,score)
 SELECT 'rating',owner_key,operation,model_id,job_id,?,?,4 FROM model_evidence
 WHERE owner_key=? AND kind='run' AND job_id=? AND state='succeeded' AND result_ref<>''
 ON CONFLICT(owner_key,kind,job_id) DO NOTHING`, time.Now().UTC().Format(time.RFC3339Nano), access.Caller(ctx).Kind+"-choice", access.Owner(ctx), id)
	return err
}

// Pick binds both sides in one SQL statement. The server owns actor, model
// and task. Repeating a vote is idempotent and never creates extra wins.
func (s *Store) Pick(ctx context.Context, left, right, winner string) error {
	if left == right || (winner != "" && winner != left && winner != right) {
		return ErrPair
	}
	result, err := s.db.ExecContext(ctx, `
 INSERT INTO model_evidence (kind,owner_key,operation,model_id,job_id,recorded_at,actor,score,evidence)
 SELECT 'pick',a.owner_key,a.operation,a.model_id,a.job_id,?,?,CASE ? WHEN '' THEN 3 WHEN a.job_id THEN 5 ELSE 1 END,b.job_id
 FROM model_evidence a JOIN model_evidence b ON a.owner_key=b.owner_key AND a.operation=b.operation AND a.model_id<>b.model_id
 WHERE a.owner_key=? AND a.kind='run' AND b.kind='run' AND a.model_id<>'' AND b.model_id<>''
 AND a.state='succeeded' AND b.state='succeeded' AND a.result_ref<>'' AND b.result_ref<>''
 AND a.job_id IN (?,?) AND b.job_id IN (?,?)
 AND NOT EXISTS (SELECT 1 FROM model_evidence p WHERE p.owner_key=a.owner_key AND p.kind='pick'
   AND ((p.job_id=a.job_id AND p.evidence<>b.job_id) OR (p.job_id=b.job_id AND p.evidence<>a.job_id) OR (p.job_id IN (a.job_id,b.job_id) AND p.actor<>?)))
 ON CONFLICT(owner_key,kind,job_id) DO UPDATE SET score=excluded.score`,
		time.Now().UTC().Format(time.RFC3339Nano), access.Caller(ctx).Kind, winner, access.Owner(ctx), left, right, left, right, access.Caller(ctx).Kind)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 2 {
		return ErrPair
	}
	return nil
}

// ObserveQuality keeps the sealed report reference. Only a completed
// evaluation that passed its own promotion gate can count in favor.
func (s *Store) ObserveQuality(ctx context.Context, id, ref string, meta map[string]string) error {
	model, op := meta["evaluated_model"], meta["evaluated_operation"]
	if model == "" || op == "" || meta["quality_complete"] != "true" {
		return nil
	}
	score := 3
	if meta["quality_passed"] == "false" {
		score = 1
	} else if meta["quality_passed"] == "true" && meta["quality_promotion_eligible"] == "true" {
		score = 5
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO model_evidence(kind,owner_key,job_id,operation,model_id,recorded_at,result_ref,evidence,actor,score)
 VALUES('quality',?,?,?,?,?,?,?,'evaluator',?) ON CONFLICT(owner_key,kind,job_id) DO NOTHING`,
		access.Owner(ctx), id, op, model, time.Now().UTC().Format(time.RFC3339Nano), ref, meta["quality_report_sha256"], score)
	return err
}

// Wait reports the median observed time to a successful result on the same
// hardware path. The first run is unknown. No made-up default duration.
func (s *Store) Wait(ctx context.Context, operation, model, tier string) int {
	if s == nil {
		return 0
	}
	rows, err := s.db.QueryContext(ctx, `SELECT duration_ms+queue_wait_ms FROM model_evidence
 WHERE owner_key=? AND operation=? AND model_id=? AND kind='run' AND tier=? AND state='succeeded' AND duration_ms>0
 ORDER BY recorded_at DESC,id DESC LIMIT 21`, access.Owner(ctx), operation, model, tier)
	if err != nil {
		return 0
	}
	defer rows.Close()
	var times []int64
	for rows.Next() {
		var ms int64
		if rows.Scan(&ms) != nil {
			return 0
		}
		times = append(times, ms)
	}
	if rows.Err() != nil || len(times) == 0 {
		return 0
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	n := len(times)
	median := (times[n/2] + times[(n-1)/2]) / 2
	return int((median + 999) / 1000)
}

type History struct {
	Wins                                         int
	Picks                                        int
	ratings, delta, quality, failures, successes int
}

// Rank summarizes an observation for display. Better compares the exact
// fractions before considering secondary signals such as ordinary ratings.
func (h History) Rank() (int, string) {
	switch {
	case h.unreliable():
		return -100, fmt.Sprintf("%d recent runs failed", h.failures)
	case h.Picks > 0 && 2*h.Wins != h.Picks:
		why := fmt.Sprintf("You picked it %d of %d times", h.Wins, h.Picks)
		if h.Picks == 1 {
			if h.Wins == 1 {
				why = "You picked it in your first comparison"
			} else {
				why = "You picked the other result in your first comparison"
			}
		}
		return 50 * (2*h.Wins - h.Picks) / (h.Picks + 2), why
	case h.quality < 0:
		return -4, "It missed a quality target"
	case h.quality > 0:
		return 4, "It passed a comparison against the previous model"
	case h.ratings >= 3:
		return h.delta / h.ratings, fmt.Sprintf("Rated %.1f out of 5 across %d results", 3+float64(h.delta)/float64(h.ratings), h.ratings)
	}
	return 0, ""
}

// HistoryFor bounds each stream independently so automated comparisons
// cannot evict a person's choices. A refusal is never a model fault.
func (s *Store) HistoryFor(ctx context.Context, operation string) map[string]History {
	if s == nil {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT model_id,kind,actor,coalesce(score,3),state FROM (
 SELECT model_id,kind,actor,score,state,row_number() OVER(
  PARTITION BY model_id,kind,(kind='pick' AND actor='owner') ORDER BY recorded_at DESC,id DESC
 ) AS recent
 FROM model_evidence WHERE owner_key=? AND operation=? AND model_id<>'' AND
 (kind IN ('pick','rating','quality') OR (kind='run' AND (state='succeeded' OR (state='failed' AND failure_kind IN ('','fault'))))))
 WHERE recent<=CASE kind WHEN 'quality' THEN 1 ELSE 20 END`, access.Owner(ctx), operation)
	if err != nil {
		return nil
	}
	defer rows.Close()
	history := map[string]History{}
	for rows.Next() {
		var id, kind, actor, state string
		var score int
		if rows.Scan(&id, &kind, &actor, &score, &state) != nil {
			return nil
		}
		h := history[id]
		switch {
		case kind == "pick" && actor == "owner":
			if score != 3 {
				h.Picks++
			}
			if score == 5 {
				h.Wins++
			}
		case kind == "quality":
			h.quality = score - 3
		case kind == "run":
			if state == "failed" {
				h.failures++
			} else {
				h.successes++
			}
		default:
			h.ratings++
			h.delta += score - 3
		}
		history[id] = h
	}
	if rows.Err() != nil {
		return nil
	}
	return history
}
