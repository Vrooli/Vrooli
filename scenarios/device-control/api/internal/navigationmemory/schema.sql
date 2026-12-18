CREATE TABLE IF NOT EXISTS device_navigation_transitions (
    sequence INTEGER PRIMARY KEY,
    device_id TEXT NOT NULL,
    from_fingerprint TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    to_fingerprint TEXT NOT NULL,
    evidence TEXT NOT NULL,
    observed_at_ms INTEGER NOT NULL,
    confirmed INTEGER NOT NULL CHECK (confirmed IN (0, 1)),
    UNIQUE (device_id, from_fingerprint, action, target, to_fingerprint)
);

CREATE INDEX IF NOT EXISTS device_navigation_transitions_lookup
    ON device_navigation_transitions (device_id, from_fingerprint, confirmed, sequence DESC);

CREATE TABLE IF NOT EXISTS device_navigation_goal_screens (
    device_id TEXT NOT NULL,
    goal_key TEXT NOT NULL,
    screen_fingerprint TEXT NOT NULL,
    evidence TEXT NOT NULL,
    observed_at_ms INTEGER NOT NULL,
    PRIMARY KEY (device_id, goal_key, screen_fingerprint)
);

CREATE INDEX IF NOT EXISTS device_navigation_goal_screens_lookup
    ON device_navigation_goal_screens (device_id, goal_key, observed_at_ms DESC);

CREATE TRIGGER IF NOT EXISTS device_navigation_goal_screens_retention
AFTER INSERT ON device_navigation_goal_screens
BEGIN
    DELETE FROM device_navigation_goal_screens
    WHERE device_id = NEW.device_id AND goal_key = NEW.goal_key
      AND screen_fingerprint IN (
          SELECT screen_fingerprint FROM device_navigation_goal_screens
          WHERE device_id = NEW.device_id AND goal_key = NEW.goal_key
          ORDER BY observed_at_ms DESC LIMIT -1 OFFSET 20
      );
END;

CREATE TRIGGER IF NOT EXISTS device_navigation_transitions_retention
AFTER INSERT ON device_navigation_transitions
BEGIN
    DELETE FROM device_navigation_transitions
    WHERE device_id = NEW.device_id AND sequence IN (
        SELECT sequence FROM device_navigation_transitions
        WHERE device_id = NEW.device_id
        ORDER BY observed_at_ms DESC, sequence DESC LIMIT -1 OFFSET 4000
    );
END;
