package portability

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func (s *Store) ActualsCSV(ctx context.Context, owner string) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	loc, err := workspaceLocation(ctx, tx, owner)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.local_date,0,'manual',a.id,a.work_item_id,a.title,a.reported_minutes*60,a.certainty,w.original_estimate_minutes,a.revision
		FROM focus_effective_manual_actuals a LEFT JOIN work_items w ON w.id=a.work_item_id WHERE a.reported_minutes>0
		UNION ALL SELECT '',s.started_at,'focus',s.id,s.work_item_id,s.title,s.active_seconds,'timed_observed',w.original_estimate_minutes,s.revision
		FROM focus_effective_session_actuals s LEFT JOIN work_items w ON w.id=s.work_item_id WHERE s.state='ended' AND s.active_seconds>0
		ORDER BY 1 DESC,2 DESC,4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	w.UseCRLF = true
	_ = w.Write([]string{"local_date", "kind", "actual_id", "work_item_id", "title", "active_seconds", "certainty", "original_estimate_minutes", "revision"})
	count := 0
	for rows.Next() {
		count++
		if count > maxRecords || out.Len() > MaxBytes {
			return nil, ErrTooLarge
		}
		var date, kind, id, workID, title, certainty string
		var started, seconds, revision int64
		var estimate sql.NullInt64
		if err := rows.Scan(&date, &started, &kind, &id, &workID, &title, &seconds, &certainty, &estimate, &revision); err != nil {
			return nil, err
		}
		if kind == "focus" {
			date = time.Unix(started, 0).In(loc).Format(dateLayout)
		}
		estimateText := ""
		if estimate.Valid && estimate.Int64 > 0 {
			estimateText = strconv.FormatInt(estimate.Int64, 10)
		}
		if err := w.Write([]string{date, kind, safeCSV(id), safeCSV(workID), safeCSV(title),
			strconv.FormatInt(seconds, 10), certainty, estimateText, strconv.FormatInt(revision, 10)}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if out.Len() > MaxBytes {
		return nil, ErrTooLarge
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out.Bytes(), w.Error()
}

func safeCSV(s string) string {
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") || strings.HasPrefix(s, "\n") ||
		(len(trimmed) > 0 && strings.ContainsRune("=+-@", rune(trimmed[0]))) {
		return "'" + s
	}
	return s
}

func workspaceLocation(ctx context.Context, tx *sql.Tx, owner string) (*time.Location, error) {
	var zone string
	query := `SELECT COALESCE((SELECT timezone FROM actor_planning_profiles WHERE owner_subject=? AND id='default'),'UTC')`
	if err := tx.QueryRowContext(ctx, query, owner).Scan(&zone); err != nil {
		return nil, err
	}
	return time.LoadLocation(zone)
}

type CalendarSelection struct {
	From, Through                  string
	IncludeSessions, IncludeTitles bool
}

func (s *Store) CalendarICS(ctx context.Context, owner string, selection CalendarSelection) ([]byte, error) {
	from, firstErr := time.Parse(dateLayout, selection.From)
	through, lastErr := time.Parse(dateLayout, selection.Through)
	if firstErr != nil || lastErr != nil || through.Before(from) || through.After(from.AddDate(2, 0, 0)) {
		return nil, InvalidSnapshot{"choose an ordered calendar date range of up to two years"}
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var out bytes.Buffer
	out.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Vrooli//Personal Planner//EN\r\n")
	stamp := s.clock.Now().UTC().Format(icsStamp)
	count, err := writeNativeEvents(ctx, tx, owner, selection, &out, stamp)
	if err != nil {
		return nil, err
	}
	if selection.IncludeSessions {
		if err := writeAcceptedSessions(ctx, tx, owner, selection, &out, stamp, count); err != nil {
			return nil, err
		}
	}
	out.WriteString("END:VCALENDAR\r\n")
	return out.Bytes(), nil
}

const icsStamp = "20060102T150405Z"

func writeNativeEvents(ctx context.Context, tx *sql.Tx, owner string, selection CalendarSelection, out *bytes.Buffer, stamp string) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.title,e.availability,e.all_day,e.start_date,e.end_date_exclusive,e.start_at,e.end_at
		FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id
		WHERE o.owner_subject=? AND e.range_start<=? AND e.range_end>?
			AND e.provider='' AND e.provider_event_id='' AND e.provider_calendar_id='' AND e.occurrence_id=''
			AND NOT EXISTS(SELECT 1 FROM calendar_event_cancellations c WHERE c.event_id=e.id)
		ORDER BY e.range_start,e.id`, owner, selection.Through, selection.From)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
		if count > maxRecords || out.Len() > MaxBytes {
			return 0, ErrTooLarge
		}
		var id, title, availability, startDate, endDate, startAt, endAt string
		var day bool
		if err := rows.Scan(&id, &title, &availability, &day, &startDate, &endDate, &startAt, &endAt); err != nil {
			return 0, err
		}
		if !selection.IncludeTitles {
			title = "Calendar event"
		}
		startLine, endLine := "DTSTART;VALUE=DATE:"+strings.ReplaceAll(startDate, "-", ""), "DTEND;VALUE=DATE:"+strings.ReplaceAll(endDate, "-", "")
		if day {
			if !validDate(startDate) || !validDate(endDate) {
				return 0, InvalidSnapshot{"an event contains an invalid calendar date"}
			}
		} else {
			start, firstErr := time.Parse(time.RFC3339Nano, startAt)
			end, lastErr := time.Parse(time.RFC3339Nano, endAt)
			if firstErr != nil || lastErr != nil {
				return 0, InvalidSnapshot{"an event contains an invalid calendar time"}
			}
			startLine, endLine = "DTSTART:"+start.UTC().Format(icsStamp), "DTEND:"+end.UTC().Format(icsStamp)
		}
		writeICSComponent(out, "event", id, stamp, title, startLine, endLine, availability == "free")
	}
	if out.Len() > MaxBytes {
		return 0, ErrTooLarge
	}
	return count, rows.Err()
}

func writeAcceptedSessions(ctx context.Context, tx *sql.Tx, owner string, selection CalendarSelection, out *bytes.Buffer, stamp string, count int) error {
	loc, err := workspaceLocation(ctx, tx, owner)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,w.title,a.local_date,a.start_minutes,a.duration_minutes+COALESCE(d.setup_minutes,0)
		FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE a.state='accepted' AND a.start_minutes>=0 AND a.local_date>=? AND a.local_date<=?
		ORDER BY a.local_date,a.start_minutes,a.id`, selection.From, selection.Through)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		count++
		if count > maxRecords || out.Len() > MaxBytes {
			return ErrTooLarge
		}
		var id, title, date string
		var minute, duration int
		if err := rows.Scan(&id, &title, &date, &minute, &duration); err != nil {
			return err
		}
		if !selection.IncludeTitles {
			title = "Planning session"
		}
		day, err := time.Parse(dateLayout, date)
		if err != nil || minute < 0 || minute >= 1440 || duration <= 0 || duration > 1440 {
			return InvalidSnapshot{"an accepted session contains invalid timing"}
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, loc)
		if start.Format(dateLayout) != date || start.Hour()*60+start.Minute() != minute {
			return InvalidSnapshot{"an accepted session starts in a daylight-saving time gap"}
		}
		end := start.Add(time.Duration(duration) * time.Minute)
		writeICSComponent(out, "session", id, stamp, title, "DTSTART:"+start.UTC().Format(icsStamp), "DTEND:"+end.UTC().Format(icsStamp), false)
	}
	if out.Len() > MaxBytes {
		return ErrTooLarge
	}
	return rows.Err()
}

func writeICSComponent(out *bytes.Buffer, kind, id, stamp, title, start, end string, free bool) {
	uid := sha256.Sum256([]byte(kind + "\x00" + id))
	transparency := "OPAQUE"
	if free {
		transparency = "TRANSPARENT"
	}
	for _, line := range []string{"BEGIN:VEVENT", fmt.Sprintf("UID:%x@personal-planner", uid), "DTSTAMP:" + stamp,
		start, end, "SUMMARY:" + escapeICSText(title), "TRANSP:" + transparency, "END:VEVENT"} {
		foldICSLine(out, line)
	}
}

func escapeICSText(text string) string {
	text = strings.NewReplacer("\\", "\\\\", "\r\n", "\\n", "\n", "\\n", "\r", "\\n", ";", "\\;", ",", "\\,").Replace(text)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return -1
		}
		return r
	}, text)
}

func foldICSLine(out *bytes.Buffer, line string) {
	for len(line) > 75 {
		index := 75
		for !utf8.RuneStart(line[index]) {
			index--
		}
		out.WriteString(line[:index])
		out.WriteString("\r\n")
		line = " " + line[index:]
	}
	out.WriteString(line)
	out.WriteString("\r\n")
}
