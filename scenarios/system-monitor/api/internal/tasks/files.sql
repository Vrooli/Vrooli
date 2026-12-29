-- The folder of one run: sent before it starts, returned after it. Bridge
-- carries it, and remembers each move by a key made from the run's id.
CREATE TABLE IF NOT EXISTS task_files (
    run_id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    -- none, sending, sent, returning, home, waiting or failed.
    state TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    -- The computer the files wait on when they are not home.
    place TEXT NOT NULL DEFAULT '',
    -- Where the folder really is on the run's computer.
    dir TEXT NOT NULL DEFAULT '',
    return_path TEXT NOT NULL DEFAULT '',
    send_id TEXT NOT NULL DEFAULT '',
    return_id TEXT NOT NULL DEFAULT '',
    -- When the files leave a rented computer by themselves, and who takes them
    -- when this computer is off.
    leave_at INTEGER NOT NULL DEFAULT 0,
    standby TEXT NOT NULL DEFAULT '',
    -- The run is over and its files were told to come back.
    called INTEGER NOT NULL DEFAULT 0,
    -- When the folder made on the run's computer is taken away again. 0 means
    -- that it stays for now: its files are not home, or its time came while it
    -- was the newest round of a task that repeats. Once asked, Bridge goes on
    -- by itself.
    goes_at INTEGER NOT NULL DEFAULT 0,
    removal_asked INTEGER NOT NULL DEFAULT 0,
    open INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_task_files_open ON task_files(open) WHERE open = 1;
CREATE INDEX IF NOT EXISTS idx_task_files_left ON task_files(goes_at) WHERE open = 0 AND removal_asked = 0;
