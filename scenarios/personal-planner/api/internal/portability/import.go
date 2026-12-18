package portability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
)

type snapshotReader struct {
	raw     io.ReadSeeker
	offsets map[string]int64
}

func (s snapshotReader) rows(name string) (*json.Decoder, error) {
	if _, err := s.raw.Seek(s.offsets[name], io.SeekStart); err != nil {
		return nil, err
	}
	d := json.NewDecoder(s.raw)
	d.UseNumber()
	if err := expectToken(d, json.Delim('[')); err != nil {
		return nil, err
	}
	return d, nil
}

var invalidDocument = InvalidSnapshot{"backup must be one supported native JSON document"}

func expectToken(d *json.Decoder, want json.Token) error {
	token, err := d.Token()
	if err != nil || token != want {
		return invalidDocument
	}
	return nil
}

func decodeMetadata(d *json.Decoder, value any) error {
	if err := d.Decode(value); err != nil {
		return invalidDocument
	}
	return nil
}

// readSnapshot validates one record at a time, retaining collection offsets
// and only the typed fields used for cross-record validation. Replaying the
// original bytes in catalog order keeps inserts independent of JSON key order.
func readSnapshot(ctx context.Context, raw io.ReadSeeker, report func(int) error) (snapshotReader, Preview, error) {
	s := snapshotReader{raw: raw, offsets: make(map[string]int64, len(catalog))}
	p := Preview{Counts: make(map[string]int, len(catalog))}
	hash := sha256.New()
	d := json.NewDecoder(io.TeeReader(io.LimitReader(raw, MaxBytes+1), hash))
	d.UseNumber()
	if err := expectToken(d, json.Delim('{')); err != nil {
		return s, p, err
	}
	projections := make(map[string][]record)
	seen := make(map[string]bool, 5)
	var format string
	total := 0
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return s, p, invalidDocument
		}
		seen[name] = true
		switch name {
		case "format":
			err = decodeMetadata(d, &format)
		case "version":
			err = decodeMetadata(d, &p.Version)
		case "exported_at":
			err = decodeMetadata(d, &p.ExportedAt)
		case "timezone":
			err = decodeMetadata(d, &p.Timezone)
		case "collections":
			err = readCollections(ctx, d, &s, &p, projections, &total, report)
		default:
			return s, p, invalidDocument
		}
		if err != nil {
			return s, p, err
		}
	}
	if expectToken(d, json.Delim('}')) != nil {
		return s, p, invalidDocument
	}
	if _, err := d.Token(); err != io.EOF {
		return s, p, invalidDocument
	}
	if d.InputOffset() > MaxBytes {
		return s, p, ErrTooLarge
	}
	if format != Format || p.Version != Version || p.ExportedAt.IsZero() {
		return s, p, InvalidSnapshot{"backup format or version is unsupported"}
	}
	if !validZone(p.Timezone) {
		return s, p, InvalidSnapshot{"backup timezone is invalid"}
	}
	for _, table := range catalog {
		if _, present := p.Counts[table.name]; present {
			continue
		}
		if !table.optionalInV1 {
			return s, p, InvalidSnapshot{"backup collection is missing or invalid: " + table.name}
		}
		p.Counts[table.name] = 0
	}
	if err := validateRelationships(projections); err != nil {
		return s, p, err
	}
	if profiles := projections["actor_planning_profiles"]; len(profiles) > 0 && profiles[0].text("timezone") != p.Timezone {
		return s, p, InvalidSnapshot{"backup timezone disagrees with the planning profile"}
	}
	if report != nil {
		if err := report(total); err != nil {
			return s, p, err
		}
	}
	p.Digest = hex.EncodeToString(hash.Sum(nil))
	return s, p, nil
}

func readCollections(ctx context.Context, d *json.Decoder, s *snapshotReader, p *Preview, projections map[string][]record, total *int, report func(int) error) error {
	if err := expectToken(d, json.Delim('{')); err != nil {
		return err
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return invalidDocument
		}
		table, ok := restoreCatalog[name]
		if !ok {
			return InvalidSnapshot{"backup contains unsupported collections"}
		}
		if _, duplicate := s.offsets[name]; duplicate {
			return invalidDocument
		}
		if err := expectToken(d, json.Delim('[')); err != nil {
			return InvalidSnapshot{"backup collection is missing or invalid: " + name}
		}
		s.offsets[name] = d.InputOffset() - 1
		count := 0
		for d.More() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if *total == maxRecords {
				return ErrTooLarge
			}
			var row record
			if err := d.Decode(&row); err != nil || !normalizeFields(table, row) || !validRecord(name, row) {
				return invalidRecord(name, count, "has invalid or unsupported fields")
			}
			if name == "focus_sessions" && row.text("state") == "needs_review" {
				p.FocusNeedsReview++
			}
			if fields := validationFields[name]; len(fields) != 0 {
				value := make(record, len(fields))
				for _, field := range fields {
					value[field] = row[field]
				}
				projections[name] = append(projections[name], value)
			}
			count++
			*total += 1
			if report != nil && *total%256 == 0 {
				if err := report(*total); err != nil {
					return err
				}
			}
		}
		if err := expectToken(d, json.Delim(']')); err != nil {
			return err
		}
		p.Counts[name] = count
	}
	return expectToken(d, json.Delim('}'))
}

var restoreCatalog = func() map[string]collection {
	result := make(map[string]collection, len(catalog))
	for _, table := range catalog {
		result[table.name] = table
	}
	return result
}()

// Relationship checks consume these selected fields alongside the IDs and
// references declared in the shared relationship table.
var validationFields = func() map[string][]string {
	result := map[string][]string{
		"work_items":                   {"id", "status"},
		"work_item_archives":           {"work_item_id"},
		"work_dependency_sets":         {"work_item_id", "revision"},
		"work_dependencies":            {"work_item_id", "position", "lag_minutes", "predecessor_id", "wait_label", "release_earliest", "release_latest"},
		"calendar_schedule_state":      {"revision"},
		"actor_planning_profiles":      {"timezone"},
		"reminder_preferences":         {"id"},
		"placement_proposals":          {"base_revision"},
		"schedule_proposals":           {"base_revision"},
		"milestones":                   {"goal_id"},
		"focus_sessions":               {"mode", "state", "started_at", "ended_at", "active_seconds"},
		"focus_session_timers":         {"phase", "cycle_count", "cycle_index", "work_seconds", "break_seconds"},
		"focus_session_segments":       {"started_at", "ended_at"},
		"focus_session_actual_reviews": {"unconfirmed_seconds"},
		"focus_actual_evidence":        {"attribution", "interval_start", "interval_end"},
		"manual_actuals":               {"reported_minutes", "work_item_id"},
		"review_learning_evidence":     {"work_item_id"},
	}
	add := func(table, field string) {
		for _, existing := range result[table] {
			if existing == field {
				return
			}
		}
		result[table] = append(result[table], field)
	}
	for _, ref := range relationships {
		add(ref.parent, "id")
		add(ref.child, ref.field)
	}
	return result
}()
