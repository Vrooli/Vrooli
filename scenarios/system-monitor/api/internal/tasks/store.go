package tasks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
)

// Phases of a run.
const (
	waiting = "waiting"
	sent    = "sent"
	settled = "settled"
)

// What is wanted of a run that its computer has not confirmed.
const (
	withdraw = "withdraw"
	cancel   = "cancel"
	// startOver ends it so that it can start over when its computer is back.
	startOver = "start_over"
	// superseded says a person had another run take its place while its computer
	// was silent. It stays after the run is settled.
	superseded = "replaced"
)

// Place is where work goes: a computer, and how it is reached.
type Place struct {
	ComputerID string
	Name       string
	NodeID     string
	// Local is this computer. It is reached directly, with or without Bridge.
	Local bool
}

// joined says whether work can be sent there yet.
func (p Place) joined() bool { return p.Local || p.NodeID != "" }

func (p Place) same(q Place) bool {
	return p.Local == q.Local && p.NodeID == q.NodeID && (p.Local || p.NodeID != "" || p.ComputerID == q.ComputerID)
}

type task struct {
	ID, Key, Digest string
	Spec            *tasksv1.TaskSpec
	Who             *tasksv1.Who
	Place           Place
	OperationID     string
	OperationState  int32
	// Approval is the rent a person agreed to when each round gets its own
	// computer. Compute Manager rents under it, and this side only looks.
	Approval   string
	FirstRound time.Time
	Canceled   bool
	CreatedAt  time.Time
}

func (t *task) repeats() bool { return t.Spec.GetRepeat().GetRule() != 0 }

type run struct {
	ID, TaskID string
	Seq        int
	Place      Place
	// Start is now, quiet or at, and Round the time it does not start before.
	Start string
	Round time.Time
	Phase string
	// TriedAt is the last send. See schema.sql.
	TriedAt    time.Time
	Wanted     string
	Refusal    string
	Job        *capacityv1.QueuedJob
	ObservedAt time.Time
	CreatedAt  time.Time
}

// mayBeThere says its computer could have this run.
func (r *run) mayBeThere() bool { return r.Phase == sent || r.Phase == waiting && !r.TriedAt.IsZero() }

// began says it ran, for however long.
func (r *run) began() bool { return r.Job.GetStartedAt() != "" }

// withdrawn says it was taken back before it ran, so it says nothing about
// how the task went.
func (r *run) withdrawn() bool { return r.Phase == settled && r.Wanted == withdraw && !r.began() }

type measurement struct {
	RunID, Kind, Series, Failure string
	Seconds                      float64
	AskedMemory, AskedGPUMemory  int64
	CPUMilli, Memory, GPUMemory  int64
	FinishedAt                   time.Time
}

type trial struct {
	ID, Key, Digest string
	Spec            *tasksv1.TaskSpec
	Place           Place
	Job             *capacityv1.QueuedJob
	CreatedAt       time.Time
}

// change is one person's change to a task, remembered by its key.
type change struct {
	Key, TaskID, Digest, Detail string
	Done                        bool
}

var errNotFound = errors.New("not found")

type store struct{ db *database.RoutedDB }

type querier interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s store) tx(ctx context.Context, fn func(querier) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func digestOf(messages ...proto.Message) string {
	hash := sha256.New()
	for _, m := range messages {
		raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		fmt.Fprintf(hash, "%d:", len(raw))
		hash.Write(raw)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func moment(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

const taskColumns = `id, idempotency_key, request_digest, spec, who, computer_id, computer_name, node_id, local, operation_id, operation_state, first_round, canceled, created_at, approval_id`

func scanTask(row interface{ Scan(...any) error }) (*task, error) {
	t := &task{Spec: &tasksv1.TaskSpec{}, Who: &tasksv1.Who{}}
	var spec, who []byte
	var first, created int64
	if err := row.Scan(&t.ID, &t.Key, &t.Digest, &spec, &who, &t.Place.ComputerID, &t.Place.Name, &t.Place.NodeID, &t.Place.Local, &t.OperationID, &t.OperationState, &first, &t.Canceled, &created, &t.Approval); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errNotFound
		}
		return nil, err
	}
	t.FirstRound, t.CreatedAt = moment(first), moment(created)
	return t, errors.Join(proto.Unmarshal(spec, t.Spec), proto.Unmarshal(who, t.Who))
}

func (s store) task(ctx context.Context, id string) (*task, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id))
}

func (s store) taskByKey(ctx context.Context, key string) (*task, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE idempotency_key = ?`, key))
}

func (s store) tasks(ctx context.Context) ([]*task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM tasks ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func putTask(ctx context.Context, q querier, t *task, now time.Time) error {
	spec, err := proto.Marshal(t.Spec)
	if err != nil {
		return err
	}
	who, err := proto.Marshal(t.Who)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO tasks (`+taskColumns+`, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET spec=excluded.spec, computer_id=excluded.computer_id, computer_name=excluded.computer_name,
		node_id=excluded.node_id, local=excluded.local, operation_id=excluded.operation_id, operation_state=excluded.operation_state,
		first_round=excluded.first_round, approval_id=excluded.approval_id, canceled=excluded.canceled, updated_at=excluded.updated_at`,
		t.ID, t.Key, t.Digest, spec, who, t.Place.ComputerID, t.Place.Name, t.Place.NodeID, t.Place.Local, t.OperationID, t.OperationState,
		unix(t.FirstRound), t.Canceled, unix(t.CreatedAt), t.Approval, unix(now))
	return err
}

const runColumns = `id, task_id, seq, computer_id, node_id, local, start, round, phase, tried_at, wanted, refusal, job, observed_at, created_at`

func scanRun(row interface{ Scan(...any) error }) (*run, error) {
	r := &run{}
	var job []byte
	var round, tried, observed, created int64
	if err := row.Scan(&r.ID, &r.TaskID, &r.Seq, &r.Place.ComputerID, &r.Place.NodeID, &r.Place.Local, &r.Start, &round, &r.Phase, &tried, &r.Wanted, &r.Refusal, &job, &observed, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errNotFound
		}
		return nil, err
	}
	r.Round, r.TriedAt, r.ObservedAt, r.CreatedAt = moment(round), moment(tried), moment(observed), moment(created)
	if len(job) > 0 {
		r.Job = &capacityv1.QueuedJob{}
		if err := proto.Unmarshal(job, r.Job); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func putRun(ctx context.Context, q querier, r *run) error {
	var job []byte
	if r.Job != nil {
		var err error
		if job, err = proto.Marshal(r.Job); err != nil {
			return err
		}
	}
	_, err := q.ExecContext(ctx, `INSERT INTO task_runs (`+runColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET computer_id=excluded.computer_id, node_id=excluded.node_id, local=excluded.local, start=excluded.start, round=excluded.round,
		phase=excluded.phase, tried_at=excluded.tried_at, wanted=excluded.wanted, refusal=excluded.refusal, job=excluded.job, observed_at=excluded.observed_at`,
		r.ID, r.TaskID, r.Seq, r.Place.ComputerID, r.Place.NodeID, r.Place.Local, r.Start, unix(r.Round), r.Phase, unix(r.TriedAt), r.Wanted, r.Refusal, job, unix(r.ObservedAt), unix(r.CreatedAt))
	return err
}

func (s store) runsWhere(ctx context.Context, where string, args ...any) ([]*run, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM task_runs WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ofTask returns a task's last runs, newest first.
func (s store) ofTask(ctx context.Context, taskID string) ([]*run, error) {
	return s.runsWhere(ctx, `task_id = ? ORDER BY seq DESC LIMIT 20`, taskID)
}

// recent returns the last runs of every task: the current one, and enough
// before it to show how the last round went.
func (s store) recent(ctx context.Context) (map[string][]*run, error) {
	runs, err := s.runsWhere(ctx, `seq > (SELECT MAX(seq) - 6 FROM task_runs newest WHERE newest.task_id = task_runs.task_id) ORDER BY task_id, seq DESC`)
	if err != nil {
		return nil, err
	}
	out := map[string][]*run{}
	for _, r := range runs {
		out[r.TaskID] = append(out[r.TaskID], r)
	}
	return out, nil
}

// saving is what one step changes. All of it is kept, or none.
type saving struct {
	task     *task
	runs     []*run
	measured *measurement
	// change is the key of the person's change this step completes.
	change string
	// drop removes a task that never came to be.
	drop string
	// folder names a run, and the one that goes on in its folder.
	folder [2]string
}

func (s store) save(ctx context.Context, now time.Time, v saving) error {
	return s.tx(ctx, func(q querier) error {
		if v.drop != "" {
			if _, err := q.ExecContext(ctx, `DELETE FROM task_runs WHERE task_id = ?`, v.drop); err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, v.drop); err != nil {
				return err
			}
		}
		if v.task != nil {
			if err := putTask(ctx, q, v.task, now); err != nil {
				return err
			}
		}
		if v.measured != nil {
			if err := putMeasurement(ctx, q, v.measured); err != nil {
				return err
			}
		}
		for _, r := range v.runs {
			if err := putRun(ctx, q, r); err != nil {
				return err
			}
		}
		if v.folder[1] != "" {
			if _, err := q.ExecContext(ctx, `UPDATE task_files SET run_id = ? WHERE run_id = ? AND dir <> ''`, v.folder[1], v.folder[0]); err != nil {
				return err
			}
		}
		if v.change != "" {
			_, err := q.ExecContext(ctx, `UPDATE task_changes SET done = 1 WHERE idempotency_key = ?`, v.change)
			return err
		}
		return nil
	})
}

func putMeasurement(ctx context.Context, q querier, m *measurement) error {
	_, err := q.ExecContext(ctx, `INSERT INTO task_measurements (run_id, kind_id, series, failure_kind, seconds, asked_memory, asked_gpu_memory, cpu_milli, memory, gpu_memory, finished_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(run_id) DO NOTHING`,
		m.RunID, m.Kind, m.Series, m.Failure, m.Seconds, m.AskedMemory, m.AskedGPUMemory, m.CPUMilli, m.Memory, m.GPUMemory, unix(m.FinishedAt))
	return err
}

// measured returns the newest measurements of one series, or of one kind.
func (s store) measured(ctx context.Context, column, value string, n int) ([]measurement, error) {
	if column != "series" && column != "kind_id" {
		return nil, fmt.Errorf("measurements are not kept by %q", column)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT run_id, kind_id, series, failure_kind, seconds, asked_memory, asked_gpu_memory, cpu_milli, memory, gpu_memory, finished_at
		FROM task_measurements WHERE `+column+` = ? ORDER BY finished_at DESC, run_id LIMIT ?`, value, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []measurement
	for rows.Next() {
		var m measurement
		var finished int64
		if err := rows.Scan(&m.RunID, &m.Kind, &m.Series, &m.Failure, &m.Seconds, &m.AskedMemory, &m.AskedGPUMemory, &m.CPUMilli, &m.Memory, &m.GPUMemory, &finished); err != nil {
			return nil, err
		}
		m.FinishedAt = moment(finished)
		out = append(out, m)
	}
	return out, rows.Err()
}

// finished counts the runs that worked, by task and by kind.
func (s store) finished(ctx context.Context) (map[string]int32, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT 'task:' || r.task_id, COUNT(*) FROM task_measurements m JOIN task_runs r ON r.id = m.run_id WHERE m.failure_kind = '' GROUP BY r.task_id
		UNION ALL SELECT 'kind:' || kind_id, COUNT(*) FROM task_measurements WHERE failure_kind = '' GROUP BY kind_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int32{}
	for rows.Next() {
		var key string
		var n int32
		if err := rows.Scan(&key, &n); err != nil {
			return nil, err
		}
		out[key] = n
	}
	return out, rows.Err()
}

// begin remembers a change before it is made, and returns the first one with
// the same key.
func (s store) begin(ctx context.Context, c change, now time.Time) (change, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO task_changes (idempotency_key, task_id, request_digest, detail, created_at) VALUES (?,?,?,?,?) ON CONFLICT(idempotency_key) DO NOTHING`,
		c.Key, c.TaskID, c.Digest, c.Detail, unix(now)); err != nil {
		return change{}, err
	}
	var first change
	err := s.db.QueryRowContext(ctx, `SELECT idempotency_key, task_id, request_digest, detail, done FROM task_changes WHERE idempotency_key = ?`, c.Key).
		Scan(&first.Key, &first.TaskID, &first.Digest, &first.Detail, &first.Done)
	return first, err
}

// forget drops a change that was refused, so the same press may be tried again.
func (s store) forget(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM task_changes WHERE idempotency_key = ? AND done = 0`, key)
	return err
}

const trialColumns = `id, idempotency_key, request_digest, spec, computer_id, node_id, local, job, created_at`

func (s store) trialWhere(ctx context.Context, column, value string) (*trial, error) {
	t := &trial{Spec: &tasksv1.TaskSpec{}}
	var spec, job []byte
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT `+trialColumns+` FROM task_trials WHERE `+column+` = ?`, value).
		Scan(&t.ID, &t.Key, &t.Digest, &spec, &t.Place.ComputerID, &t.Place.NodeID, &t.Place.Local, &job, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt = moment(created)
	if len(job) > 0 {
		t.Job = &capacityv1.QueuedJob{}
		err = proto.Unmarshal(job, t.Job)
	}
	return t, errors.Join(err, proto.Unmarshal(spec, t.Spec))
}

// trialsSince are the trials asked for after a moment.
func (s store) trialsSince(ctx context.Context, after time.Time) ([]*trial, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM task_trials WHERE created_at >= ?`, unix(after))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make([]*trial, len(ids))
	for i, id := range ids {
		if out[i], err = s.trialWhere(ctx, "id", id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s store) putTrial(ctx context.Context, t *trial) error {
	spec, err := proto.Marshal(t.Spec)
	if err != nil {
		return err
	}
	var job []byte
	if t.Job != nil {
		if job, err = proto.Marshal(t.Job); err != nil {
			return err
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO task_trials (`+trialColumns+`) VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET job=excluded.job`,
		t.ID, t.Key, t.Digest, spec, t.Place.ComputerID, t.Place.NodeID, t.Place.Local, job, unix(t.CreatedAt))
	return err
}
