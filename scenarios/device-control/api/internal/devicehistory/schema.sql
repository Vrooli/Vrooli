CREATE TABLE IF NOT EXISTS device_target_checkpoints (
    sequence INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    owner_key TEXT NOT NULL,
    target_id TEXT NOT NULL,
    agent_run_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('attach', 'tap')),
    captured_at_ms INTEGER NOT NULL,
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    availability TEXT NOT NULL CHECK (availability IN ('available', 'unavailable', 'withheld')),
    png BLOB,
    CHECK ((availability = 'available' AND png IS NOT NULL AND length(png) BETWEEN 1 AND 2097152 AND width > 0 AND height > 0)
        OR (availability != 'available' AND png IS NULL AND width = 0 AND height = 0))
);

CREATE INDEX IF NOT EXISTS device_target_checkpoints_owner_target
    ON device_target_checkpoints (owner_key, target_id, sequence DESC);
CREATE UNIQUE INDEX IF NOT EXISTS device_target_checkpoints_attachment
    ON device_target_checkpoints (turn_id) WHERE action = 'attach';
CREATE INDEX IF NOT EXISTS device_target_checkpoints_expiry
    ON device_target_checkpoints (captured_at_ms);

CREATE TRIGGER IF NOT EXISTS device_target_checkpoints_retention
AFTER INSERT ON device_target_checkpoints
BEGIN
    DELETE FROM device_target_checkpoints WHERE sequence IN (
        SELECT sequence FROM device_target_checkpoints
        WHERE owner_key = NEW.owner_key AND target_id = NEW.target_id
        ORDER BY sequence DESC LIMIT -1 OFFSET 40
    );
    DELETE FROM device_target_checkpoints WHERE sequence IN (
        SELECT sequence FROM device_target_checkpoints ORDER BY sequence DESC LIMIT -1 OFFSET 120
    );
END;
