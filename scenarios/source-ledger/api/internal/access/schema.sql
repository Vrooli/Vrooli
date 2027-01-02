-- Every committed policy is preserved as the authorization audit trail.
CREATE TABLE IF NOT EXISTS corpus_access_revisions (
    scope TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK(revision > 0),
    policy_json TEXT NOT NULL CHECK(json_valid(policy_json)),
    changed_at TEXT NOT NULL,
    changed_by TEXT NOT NULL,
    reason TEXT NOT NULL,
    PRIMARY KEY(scope, revision)
) WITHOUT ROWID;

CREATE TRIGGER IF NOT EXISTS corpus_access_revisions_no_update
BEFORE UPDATE ON corpus_access_revisions BEGIN
    SELECT RAISE(ABORT, 'access revisions are immutable');
END;

CREATE TRIGGER IF NOT EXISTS corpus_access_revisions_no_delete
BEFORE DELETE ON corpus_access_revisions BEGIN
    SELECT RAISE(ABORT, 'access revisions are immutable');
END;
