-- The origin and check rows must be claimed before the asynchronous browser
-- launch creates the execution. A foreign key to executions cannot enforce
-- that ordering. Retire those links with the execution in the same commit
-- for every owner deletion path. The independent device receipt remains.
CREATE TRIGGER IF NOT EXISTS workbench_release_browser_run
AFTER DELETE ON executions
WHEN EXISTS (SELECT 1 FROM workbench_browser_origins WHERE execution_id=OLD.id)
BEGIN
  DELETE FROM workbench_browser_checks WHERE execution_id=OLD.id;
  DELETE FROM workbench_guest_checks WHERE execution_id=OLD.id;
  DELETE FROM workbench_browser_origins WHERE execution_id=OLD.id;
END;
