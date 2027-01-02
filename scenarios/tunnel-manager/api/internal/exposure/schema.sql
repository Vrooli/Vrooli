-- Leases table — owned by internal/exposure/. One row per on-demand
-- exposure grant: which scenario, who asked, when it expires, how many
-- times it was extended, and its lifecycle status. A route that a
-- person published for good (CORE) has no lease. Embedded by schema.go and applied via
-- database.EnsureSchemas at boot. Times are RFC3339Nano strings matching
-- the wire format and the time.Time round-trip in sqlite.go::scanLease.
-- CREATE TABLE IF NOT EXISTS so re-runs are no-ops; add columns with
-- ALTER TABLE ... ADD COLUMN (migrate, never recreate).
CREATE TABLE IF NOT EXISTS leases (
  id             TEXT PRIMARY KEY,
  scenario       TEXT NOT NULL,
  requested_by   TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  expires_at     TEXT NOT NULL,
  extended_count INTEGER NOT NULL DEFAULT 0,
  status         TEXT NOT NULL DEFAULT 'active'
);

CREATE INDEX IF NOT EXISTS idx_leases_scenario ON leases(scenario);
CREATE INDEX IF NOT EXISTS idx_leases_status ON leases(status);

-- TM fixed-port ownership ledger — owned by internal/exposure/. One row per
-- scenario whose UI port Tunnel Manager switched from a range to a fixed port
-- (via structure-health) so it could be exposed as a scenario route. Revoke
-- releases the fixed port back to a range ONLY for scenarios recorded here, so
-- a hand-pinned fixed port is never reverted. Absence of a row means TM did not
-- assign the port (the safe default: never release it). CREATE TABLE IF NOT
-- EXISTS so re-runs are no-ops.
CREATE TABLE IF NOT EXISTS tm_port_assignments (
  scenario    TEXT PRIMARY KEY,
  assigned_at TEXT NOT NULL DEFAULT ''
);

-- Ingress ownership ledger — only records who owns each live ingress hostname.
-- Absence of a row means UNMANAGED and is never auto-removed.
CREATE TABLE IF NOT EXISTS ingress_ownership (
  hostname    TEXT PRIMARY KEY,
  owner       TEXT NOT NULL,
  scenario    TEXT NOT NULL DEFAULT '',
  note        TEXT NOT NULL DEFAULT '',
  adopted_at  TEXT NOT NULL DEFAULT ''
);

-- DNS ownership ledger — only records proxied CNAMEs Tunnel Manager created.
CREATE TABLE IF NOT EXISTS dns_ownership (
  hostname    TEXT PRIMARY KEY,
  record_id   TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL DEFAULT ''
);

-- Access ownership ledger — only records Access apps Tunnel Manager created.
CREATE TABLE IF NOT EXISTS access_ownership (
  host        TEXT PRIMARY KEY,
  app_id      TEXT NOT NULL DEFAULT '',
  policy_id   TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL DEFAULT ''
);

-- New writes only. A historical lease has no reliable timestamp for its last
-- change. The event is committed or rolled back with the lease, including for
-- scheduler writes. Grant records describe intent, not verified reachability.
CREATE TABLE IF NOT EXISTS lease_activity (
  id          INTEGER PRIMARY KEY,
  at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  lease_id    TEXT NOT NULL,
  scenario    TEXT NOT NULL,
  kind        TEXT NOT NULL,
  expires_at  TEXT NOT NULL
);

CREATE TRIGGER IF NOT EXISTS lease_granted
AFTER INSERT ON leases WHEN NEW.status = 'active'
BEGIN
  INSERT INTO lease_activity (lease_id, scenario, kind, expires_at)
  VALUES (NEW.id, NEW.scenario, 'granted', NEW.expires_at);
END;

CREATE TRIGGER IF NOT EXISTS lease_changed
AFTER UPDATE OF status, expires_at ON leases
WHEN NEW.status <> OLD.status OR (NEW.status = 'active' AND NEW.expires_at <> OLD.expires_at)
BEGIN
  INSERT INTO lease_activity (lease_id, scenario, kind, expires_at)
  VALUES (NEW.id, NEW.scenario,
          CASE WHEN NEW.status = OLD.status THEN 'deadline' ELSE NEW.status END,
          NEW.expires_at);
END;

CREATE TRIGGER IF NOT EXISTS lease_activity_retention
AFTER INSERT ON lease_activity
BEGIN
  DELETE FROM lease_activity WHERE id <= NEW.id - 1000;
END;
