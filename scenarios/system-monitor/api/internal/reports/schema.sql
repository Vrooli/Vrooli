CREATE TABLE IF NOT EXISTS report_schedule_runs (
	run_id TEXT PRIMARY KEY,
	schedule_name TEXT NOT NULL,
	scheduled_at DATETIME NOT NULL,
	scheduler_instance TEXT NOT NULL,
	build_identity TEXT NOT NULL,
	status TEXT NOT NULL,
	started_at DATETIME,
	completed_at DATETIME,
	report_id TEXT,
	report_window_start DATETIME,
	report_window_end DATETIME,
	error TEXT NOT NULL DEFAULT '',
	next_scheduled_at DATETIME NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_report_schedule_runs_schedule_time
	ON report_schedule_runs(schedule_name, scheduled_at DESC);
