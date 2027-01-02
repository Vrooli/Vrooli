CREATE TABLE IF NOT EXISTS recall_projection_revision (
    scope TEXT PRIMARY KEY,
    version INTEGER NOT NULL
);

-- Invalidate only the affected ledger scope. Routine telemetry and derived
-- embeddings or classifications do not change the text projection.
CREATE TRIGGER IF NOT EXISTS recall_append_insert AFTER INSERT ON entries BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT NEW.scope AS scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_context_insert AFTER INSERT ON journal_observation_context BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=NEW.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_context_update AFTER UPDATE ON journal_observation_context BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id IN (NEW.entry_id, OLD.entry_id)) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_context_delete AFTER DELETE ON journal_observation_context BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=OLD.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_facet_insert AFTER INSERT ON facet_assignments BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=NEW.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_facet_update AFTER UPDATE ON facet_assignments BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id IN (NEW.entry_id, OLD.entry_id)) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_facet_delete AFTER DELETE ON facet_assignments BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=OLD.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_policy_insert AFTER INSERT ON facet_policies BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT NEW.scope AS scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_policy_update AFTER UPDATE ON facet_policies BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT NEW.scope AS scope UNION SELECT OLD.scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_policy_delete AFTER DELETE ON facet_policies BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT OLD.scope AS scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_mark_insert AFTER INSERT ON marks BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=NEW.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_mark_update AFTER UPDATE ON marks BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id IN (NEW.entry_id, OLD.entry_id)) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_mark_delete AFTER DELETE ON marks BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=OLD.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_pin_insert AFTER INSERT ON pins BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=NEW.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_pin_update AFTER UPDATE ON pins BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id IN (NEW.entry_id, OLD.entry_id)) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_pin_delete AFTER DELETE ON pins BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM entries WHERE id=OLD.entry_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_summary_insert AFTER INSERT ON summaries BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT NEW.scope AS scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_summary_update AFTER UPDATE OF ID,SCOPE,BODY,FACET_ID,CREATED_AT,DEPTH ON summaries BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT NEW.scope AS scope UNION SELECT OLD.scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_summary_delete AFTER DELETE ON summaries BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT OLD.scope AS scope) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_edge_insert AFTER INSERT ON tree_edges BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM summaries WHERE id=NEW.parent_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_edge_update AFTER UPDATE ON tree_edges BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM summaries WHERE id IN (NEW.parent_id, OLD.parent_id)) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
CREATE TRIGGER IF NOT EXISTS recall_edge_delete AFTER DELETE ON tree_edges BEGIN
    INSERT INTO recall_projection_revision(scope, version)
    SELECT s.scope, 1 FROM (SELECT DISTINCT scope FROM summaries WHERE id=OLD.parent_id) s WHERE s.scope<>''
    ON CONFLICT(scope) DO UPDATE SET version=version+1;
END;
