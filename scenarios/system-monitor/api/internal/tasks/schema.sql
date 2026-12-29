-- What people asked for. What is happening to it is read from the queue of the
-- computer it was sent to; task_runs keeps the last answer and when it came.
CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL UNIQUE,
    request_digest TEXT NOT NULL,
    spec BLOB NOT NULL,
    who BLOB NOT NULL,
    computer_id TEXT NOT NULL DEFAULT '',
    computer_name TEXT NOT NULL DEFAULT '',
    -- Bridge's id for that computer. Empty with a computer_id is this computer
    -- when local is 1, and a computer that has not joined yet when it is 0.
    node_id TEXT NOT NULL DEFAULT '',
    local INTEGER NOT NULL DEFAULT 0,
    operation_id TEXT NOT NULL DEFAULT '',
    operation_state INTEGER NOT NULL DEFAULT 0,
    -- The rent a person agreed to, when a computer is rented for each round.
    approval_id TEXT NOT NULL DEFAULT '',
    -- The first round of a repeating task; later rounds keep its clock time.
    first_round INTEGER NOT NULL DEFAULT 0,
    canceled INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- One time a task runs. Its id is the job's id on that computer, which
-- remembers it for good, so sending it again never runs it twice.
CREATE TABLE IF NOT EXISTS task_runs (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    computer_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    local INTEGER NOT NULL,
    -- now, quiet or at, and the time it does not start before.
    start TEXT NOT NULL,
    round INTEGER NOT NULL DEFAULT 0,
    -- waiting (not on its computer), sent, or settled.
    phase TEXT NOT NULL,
    -- When it was last sent. While it waits, a time here means that no answer
    -- came, so the computer may have it.
    tried_at INTEGER NOT NULL DEFAULT 0,
    -- withdraw, cancel, start_over or replaced: what was asked for. Until the
    -- run is settled, its computer has not confirmed it. A replaced run stays
    -- so marked: a person had another take its place while its computer was
    -- silent, and it is never the current run again.
    wanted TEXT NOT NULL DEFAULT '',
    -- Why its computer refused it, or what went wrong on the last try.
    refusal TEXT NOT NULL DEFAULT '',
    job BLOB,
    observed_at INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    UNIQUE (task_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_task_runs_open ON task_runs(phase) WHERE phase <> 'settled';

-- What finished runs used, which is what the next estimate learns from.
CREATE TABLE IF NOT EXISTS task_measurements (
    run_id TEXT PRIMARY KEY,
    kind_id TEXT NOT NULL,
    series TEXT NOT NULL,
    failure_kind TEXT NOT NULL,
    seconds REAL NOT NULL,
    asked_memory INTEGER NOT NULL,
    asked_gpu_memory INTEGER NOT NULL,
    cpu_milli INTEGER NOT NULL,
    memory INTEGER NOT NULL,
    gpu_memory INTEGER NOT NULL,
    finished_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_task_measurements_series ON task_measurements(series, finished_at);
CREATE INDEX IF NOT EXISTS idx_task_measurements_kind ON task_measurements(kind_id, finished_at);

-- Every change carries a key, so pressing twice changes once. detail keeps
-- what a relative change ("an hour longer") came to the first time.
CREATE TABLE IF NOT EXISTS task_changes (
    idempotency_key TEXT PRIMARY KEY,
    task_id TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    done INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);

-- Rented computers that are given no tasks, because they are being parked or
-- have not come back yet.
CREATE TABLE IF NOT EXISTS task_rests (
    computer_id TEXT PRIMARY KEY,
    since INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS task_trials (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL UNIQUE,
    request_digest TEXT NOT NULL,
    spec BLOB NOT NULL,
    computer_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    local INTEGER NOT NULL,
    job BLOB,
    created_at INTEGER NOT NULL
);
