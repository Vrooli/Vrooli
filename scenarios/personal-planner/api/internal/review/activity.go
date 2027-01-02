package review

// Returns confirmed focus seconds and logged seconds separately, then the
// session start count and unconfirmed seconds.
// Attribute observed work to the civil day containing each part of the
// elapsed segment. Legacy aggregate-only time keeps its original start-day
// attribution because the work intervals are unknown. A replacement report
// suppresses the timer and keeps the date chosen by the user.
const reviewActivityOnDay = `
WITH day(begins, ends, local_date) AS (VALUES(?, ?, ?)),
sessions AS (
  SELECT f.*, COALESCE(r.review_after_seconds, 10800) AS review_limit
  FROM focus_effective_session_actuals f
  LEFT JOIN focus_session_actual_reviews r ON r.session_id = f.id
  CROSS JOIN day d
  WHERE f.started_at < d.ends AND (f.started_at >= d.begins OR f.ended_at > d.begins OR f.ended_at = 0)
),
work_segments AS (
  SELECT s.id,
         CASE WHEN s.unconfirmed_seconds > 0 AND t.ended_at - t.started_at > s.review_limit THEN 1 ELSE 0 END AS needs_review,
         t.ended_at - t.started_at AS elapsed,
         MAX(0, MIN(t.ended_at, d.ends) - MAX(t.started_at, d.begins)) AS overlap
  FROM sessions s
  JOIN focus_session_segments t ON t.session_id = s.id AND t.kind = 'work' AND t.ended_at IS NOT NULL
  CROSS JOIN day d
  WHERE s.active_seconds > 0 OR s.unconfirmed_seconds > 0
),
segment_totals AS (
  SELECT id,
         SUM(CASE WHEN needs_review = 0 THEN elapsed ELSE 0 END) AS confirmed,
         SUM(CASE WHEN needs_review = 1 THEN elapsed ELSE 0 END) AS unconfirmed,
         SUM(CASE WHEN needs_review = 0 THEN overlap ELSE 0 END) AS confirmed_today,
         SUM(CASE WHEN needs_review = 1 THEN overlap ELSE 0 END) AS unconfirmed_today
  FROM work_segments GROUP BY id
),
session_totals AS (
  SELECT
    COALESCE(SUM(MIN(s.active_seconds, COALESCE(t.confirmed_today, 0)) +
      CASE WHEN s.started_at >= d.begins THEN MAX(0, s.active_seconds - COALESCE(t.confirmed, 0)) ELSE 0 END), 0) AS active,
    COALESCE(SUM(s.started_at >= d.begins), 0) AS session_starts,
    COALESCE(SUM(CASE WHEN s.started_at >= d.begins THEN s.unconfirmed_seconds ELSE 0 END), 0) AS unconfirmed_starts,
    COALESCE(SUM(MIN(s.unconfirmed_seconds, COALESCE(t.unconfirmed_today, 0)) +
      CASE WHEN s.started_at >= d.begins THEN MAX(0, s.unconfirmed_seconds - COALESCE(t.unconfirmed, 0)) ELSE 0 END), 0) AS unconfirmed
  FROM sessions s LEFT JOIN segment_totals t ON t.id = s.id CROSS JOIN day d
)
SELECT active, COALESCE((SELECT SUM(reported_minutes * 60)
  FROM focus_effective_manual_actuals m CROSS JOIN day d WHERE m.local_date = d.local_date), 0), session_starts, unconfirmed, unconfirmed_starts
FROM session_totals
`
