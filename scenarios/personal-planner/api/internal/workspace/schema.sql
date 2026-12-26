CREATE TABLE IF NOT EXISTS planning_profiles (
  id TEXT PRIMARY KEY,
  timezone TEXT NOT NULL,
  week_start TEXT NOT NULL,
  daily_capacity_minutes INTEGER NOT NULL,
  reserve_minutes INTEGER NOT NULL,
  focus_session_minutes INTEGER NOT NULL,
  revision INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS availability_rules (
  id TEXT PRIMARY KEY,
  weekday INTEGER NOT NULL,
  start_minute INTEGER NOT NULL,
  end_minute INTEGER NOT NULL,
  timezone TEXT NOT NULL,
  effective_start_date TEXT NOT NULL DEFAULT '',
  effective_end_date TEXT NOT NULL DEFAULT '',
  priority INTEGER NOT NULL DEFAULT 0,
  revision INTEGER NOT NULL,
  UNIQUE (weekday, start_minute, end_minute, effective_start_date, effective_end_date, priority)
);

CREATE TABLE IF NOT EXISTS availability_exceptions (
  id TEXT PRIMARY KEY,
  date TEXT NOT NULL,
  start_minute INTEGER NOT NULL,
  end_minute INTEGER NOT NULL,
  kind TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL
);

-- Authenticated workspace state is stored separately from the historical,
-- ownerless singleton tables above. Legacy rows are deliberately not mapped.
CREATE TABLE IF NOT EXISTS actor_planning_profiles (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL,
  timezone TEXT NOT NULL,
  week_start TEXT NOT NULL,
  daily_capacity_minutes INTEGER NOT NULL,
  reserve_minutes INTEGER NOT NULL,
  focus_session_minutes INTEGER NOT NULL,
  revision INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner_subject, id)
);

CREATE TABLE IF NOT EXISTS actor_availability_rules (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL,
  weekday INTEGER NOT NULL,
  start_minute INTEGER NOT NULL,
  end_minute INTEGER NOT NULL,
  timezone TEXT NOT NULL,
  effective_start_date TEXT NOT NULL DEFAULT '',
  effective_end_date TEXT NOT NULL DEFAULT '',
  priority INTEGER NOT NULL DEFAULT 0,
  revision INTEGER NOT NULL,
  PRIMARY KEY (owner_subject, id),
  UNIQUE (owner_subject, weekday, start_minute, end_minute, effective_start_date, effective_end_date, priority)
);

CREATE TABLE IF NOT EXISTS actor_availability_exceptions (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL,
  date TEXT NOT NULL,
  start_minute INTEGER NOT NULL,
  end_minute INTEGER NOT NULL,
  kind TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL,
  PRIMARY KEY (owner_subject, id)
);

-- Accepted learning adjustments preserve the reserve on earlier civil days.
CREATE TABLE IF NOT EXISTS actor_planning_reserve_adjustments (
  owner_subject TEXT NOT NULL,
  profile_revision INTEGER NOT NULL CHECK(profile_revision>1),
  effective_from TEXT NOT NULL,
  previous_reserve_minutes INTEGER NOT NULL CHECK(previous_reserve_minutes>=0),
  PRIMARY KEY(owner_subject,profile_revision)
);
CREATE INDEX IF NOT EXISTS actor_reserve_effective ON actor_planning_reserve_adjustments(owner_subject,effective_from,profile_revision);

-- One versioned preferences document per workspace (appearance, navigation,
-- calendar view, planning habits). Absent until first changed.
CREATE TABLE IF NOT EXISTS workspace_preferences (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL CHECK(id = 'default'),
  document TEXT NOT NULL CHECK(json_valid(document)),
  revision INTEGER NOT NULL CHECK(revision >= 2),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner_subject, id)
);

-- Present once the owner has saved weekly hours, even every day off. Until
-- then the workspace uses the default week (Mon-Fri 09:00-18:00).
CREATE TABLE IF NOT EXISTS actor_weekly_hours_state (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL CHECK(id = 'default'),
  set_at INTEGER NOT NULL,
  PRIMARY KEY (owner_subject, id)
);

-- The length the planner gives flexible work with no estimate (Settings >
-- Planning). Absent means DefaultFlexibleMinutes.
CREATE TABLE IF NOT EXISTS actor_flexible_defaults (
  owner_subject TEXT NOT NULL,
  id TEXT NOT NULL CHECK(id='default'),
  minutes INTEGER NOT NULL CHECK(minutes BETWEEN 5 AND 480),
  PRIMARY KEY(owner_subject, id)
);
