package quality

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"video-studio/internal/store"
)

type QualityError struct {
	Status  int
	Message string
}

func (e *QualityError) Error() string { return e.Message }

func badRequest(format string, args ...any) error {
	return &QualityError{Status: 422, Message: fmt.Sprintf(format, args...)}
}

func notFound(message string) error {
	return &QualityError{Status: 404, Message: message}
}

func newHex(n int) string {
	buf := make([]byte, n/2)
	if _, err := rand.Read(buf); err != nil {
		return strings.ReplaceAll(time.Now().UTC().Format("20060102150405.000000000"), ".", "")
	}
	return hex.EncodeToString(buf)
}

func containsValue(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func copyMap(src map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (s *Service) DefaultSkills(ctx context.Context, formatKey string) []string {
	skills := []string{}
	defaults := s.cfg.GuidanceDefaults
	skills = append(skills, defaults.CoreSkills...)
	if defaults.IncludeCapabilitySkills {
		if capabilities, err := s.store.ListCapabilities(ctx); err == nil {
			for _, cap := range capabilities {
				if skill := strings.TrimSpace(stringFrom(cap["skill"])); skill != "" {
					skills = append(skills, skill)
				}
			}
		}
	}
	if defaults.IncludeFormatSkill && strings.TrimSpace(formatKey) != "" {
		prefix := defaults.FormatSkillPrefix
		if prefix == "" {
			prefix = "video-format-"
		}
		skills = append(skills, prefix+formatKey)
	}
	return uniqueStrings(skills)
}

func (s *Service) BuildGuidance(ctx context.Context, existing, incoming map[string]any, posture, formatKey string) (string, map[string]any, error) {
	merged := copyMap(existing)
	for key, value := range incoming {
		merged[key] = value
	}
	if strings.TrimSpace(posture) == "" {
		if fromGuidance := stringFrom(merged["posture"]); fromGuidance != "" {
			posture = fromGuidance
		} else if fromExisting := stringFrom(existing["posture"]); fromExisting != "" {
			posture = fromExisting
		} else {
			posture = s.cfg.DefaultPosture
		}
	}
	if posture == "unrecorded" {
		return "", nil, badRequest("unrecorded is reserved for historical productions; choose strict, adaptive or open")
	}
	if _, ok := s.cfg.Postures[posture]; !ok {
		names := make([]string, 0, len(s.cfg.Postures))
		for name := range s.cfg.Postures {
			names = append(names, name)
		}
		sort.Strings(names)
		return "", nil, badRequest("posture must be one of: %s", strings.Join(names, ", "))
	}
	merged["posture"] = posture
	if skills, ok := merged["skills"]; !ok || len(stringsFromAny(skills)) == 0 {
		merged["skills"] = s.DefaultSkills(ctx, formatKey)
	}
	if _, ok := merged["deviations"]; !ok || merged["deviations"] == nil {
		merged["deviations"] = []any{}
	}
	merged["recorded"] = true
	if strings.TrimSpace(stringFrom(merged["note"])) == "" {
		merged["note"] = "Recorded with the data-driven guidance posture and skill launchpads; departures and stronger alternatives belong in deviations."
	}
	if strings.TrimSpace(stringFrom(merged["ambition"])) == "" {
		if existingAmbition := strings.TrimSpace(stringFrom(existing["ambition"])); existingAmbition != "" {
			merged["ambition"] = existingAmbition
		}
	}
	return posture, merged, nil
}

func normalizeEvidence(value any) []any {
	if value == nil {
		return []any{}
	}
	if str, ok := value.(string); ok {
		if strings.TrimSpace(str) == "" {
			return []any{}
		}
		return []any{strings.TrimSpace(str)}
	}
	if list, ok := value.([]any); ok {
		out := []any{}
		for _, item := range list {
			if item != nil && item != "" {
				out = append(out, item)
			}
		}
		return out
	}
	return []any{value}
}

func (s *Service) validateScope(scope any, snapshot map[string]any) (map[string]any, error) {
	if scope == nil {
		return map[string]any{"type": "version"}, nil
	}
	raw, ok := scope.(map[string]any)
	if !ok {
		return nil, badRequest("scope must be an object")
	}
	if len(raw) == 0 {
		return map[string]any{"type": "version"}, nil
	}
	allowed := map[string]bool{
		"type": true, "start_seconds": true, "end_seconds": true, "shot": true,
		"frame": true, "artifact": true, "note": true,
	}
	for key := range raw {
		if !allowed[key] {
			return nil, badRequest("scope has unknown field(s): %s", key)
		}
	}
	out := copyMap(raw)
	scopeType := stringFrom(out["type"])
	if scopeType == "" {
		scopeType = "version"
		out["type"] = scopeType
	}
	if !containsValue([]string{"version", "timeline", "shot", "frame", "artifact", "channel"}, scopeType) {
		return nil, badRequest("scope.type must be version, timeline, shot, frame, artifact or channel")
	}
	var start, end float64
	hasStart, hasEnd := false, false
	if value, ok := out["start_seconds"]; ok {
		number, valid := floatFrom(value)
		if !valid || number < 0 {
			return nil, badRequest("scope.start_seconds must be a non-negative number")
		}
		start, hasStart = number, true
	}
	if value, ok := out["end_seconds"]; ok {
		number, valid := floatFrom(value)
		if !valid || number < 0 {
			return nil, badRequest("scope.end_seconds must be a non-negative number")
		}
		end, hasEnd = number, true
	}
	if hasStart && hasEnd && end < start {
		return nil, badRequest("scope.end_seconds must be greater than or equal to start_seconds")
	}
	if hasEnd {
		if version := mapFrom(snapshot["version"]); version != nil {
			if duration, ok := floatFrom(version["duration_seconds"]); ok && duration > 0 && end > duration+0.001 {
				return nil, badRequest("scope.end_seconds %.2f exceeds the exact version duration %.2f", end, duration)
			}
		}
	}
	for _, key := range []string{"shot", "artifact", "note"} {
		if value, ok := out[key]; ok {
			if str, isStr := value.(string); isStr {
				out[key] = strings.TrimSpace(str)
			} else {
				return nil, badRequest("scope.%s must be a string", key)
			}
		}
	}
	if value, ok := out["frame"]; ok {
		number, valid := floatFrom(value)
		if !valid || number < 0 || number != float64(int(number)) {
			return nil, badRequest("scope.frame must be a non-negative integer")
		}
		out["frame"] = int(number)
	}
	return out, nil
}

func (s *Service) validateRootCause(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, badRequest("root_cause must be an object")
	}
	if len(raw) == 0 {
		return nil, nil
	}
	for key := range raw {
		if key != "class" && key != "owner" && key != "shared_entity" && key != "note" {
			return nil, badRequest("root_cause has unknown field(s): %s", key)
		}
	}
	class := stringFrom(raw["class"])
	if class == "" {
		class = "unknown"
	}
	if !s.cfg.RootCauseIDs[class] {
		names := make([]string, 0, len(s.cfg.RootCauseClasses))
		for _, item := range s.cfg.RootCauseClasses {
			names = append(names, item.ID)
		}
		sort.Strings(names)
		return nil, badRequest("root_cause.class must be one of: %s", strings.Join(names, ", "))
	}
	out := map[string]any{"class": class}
	for _, key := range []string{"owner", "shared_entity", "note"} {
		if value, ok := raw[key]; ok && value != nil {
			str, isStr := value.(string)
			if !isStr {
				return nil, badRequest("root_cause.%s must be a string", key)
			}
			str = strings.TrimSpace(str)
			if key == "shared_entity" && str == "" {
				return nil, badRequest("root_cause.shared_entity must be a non-empty string when supplied")
			}
			if str != "" {
				out[key] = str
			}
		}
	}
	return out, nil
}

func (s *Service) validateFindingPayload(payload map[string]any, snapshot map[string]any, creating bool) (map[string]any, error) {
	if payload == nil {
		return nil, badRequest("finding payload must be an object")
	}
	allowed := map[string]bool{
		"version_id": true, "facet": true, "kind": true, "severity": true, "status": true,
		"scope": true, "title": true, "statement": true, "desired_outcome": true,
		"evidence": true, "decision": true, "rating": true, "root_cause": true, "tags": true,
		"actor": true, "source": true, "fix_version_id": true, "resolution_note": true,
		"linked_versions": true,
	}
	for key := range payload {
		if !allowed[key] {
			return nil, badRequest("finding has unknown field(s): %s", key)
		}
	}
	if creating {
		for _, required := range []string{"version_id", "facet", "statement"} {
			if value, ok := payload[required]; !ok || value == nil || strings.TrimSpace(stringFrom(value)) == "" {
				return nil, badRequest("finding requires %s", required)
			}
		}
	}
	out := map[string]any{}
	if value, ok := payload["facet"]; ok {
		facet := stringFrom(value)
		if !s.cfg.FacetIDs[facet] {
			return nil, badRequest("facet must be one of: %s", sortedFacetIDs(s.cfg))
		}
		out["facet"] = facet
	}
	if value, ok := payload["kind"]; ok {
		kind := stringFrom(value)
		if !s.cfg.FindingKindIDs[kind] {
			return nil, badRequest("kind must be one of: %s", sortedOptionIDs(s.cfg.FindingKinds))
		}
		out["kind"] = kind
	} else if creating {
		out["kind"] = "defect"
	}
	if value, ok := payload["severity"]; ok {
		severity := stringFrom(value)
		if !s.cfg.SeverityIDs[severity] {
			return nil, badRequest("severity must be one of: %s", sortedOptionIDs(s.cfg.Severities))
		}
		out["severity"] = severity
	} else if creating {
		out["severity"] = "medium"
	}
	if value, ok := payload["status"]; ok {
		status := stringFrom(value)
		if !s.cfg.StatusIDs[status] {
			return nil, badRequest("status must be one of: %s", sortedOptionIDs(s.cfg.Statuses))
		}
		out["status"] = status
	} else if creating {
		out["status"] = "open"
	}
	if value, ok := payload["scope"]; ok {
		scope, err := s.validateScope(value, snapshot)
		if err != nil {
			return nil, err
		}
		out["scope"] = scope
	} else if creating {
		out["scope"] = map[string]any{"type": "version"}
	}
	if value, ok := payload["title"]; ok {
		title := strings.TrimSpace(stringFrom(value))
		if title == "" || len([]rune(title)) > 200 {
			return nil, badRequest("title must be 1-200 characters")
		}
		out["title"] = title
	}
	if value, ok := payload["statement"]; ok {
		statement := strings.TrimSpace(stringFrom(value))
		if len([]rune(statement)) < 3 {
			return nil, badRequest("statement must be at least 3 characters")
		}
		if len([]rune(statement)) > 6000 {
			return nil, badRequest("statement must be at most 6000 characters")
		}
		out["statement"] = statement
	}
	if value, ok := payload["desired_outcome"]; ok {
		str := stringFrom(value)
		if len([]rune(str)) > 3000 {
			return nil, badRequest("desired_outcome must be at most 3000 characters")
		}
		out["desired_outcome"] = strings.TrimSpace(str)
	} else if creating {
		out["desired_outcome"] = ""
	}
	if value, ok := payload["evidence"]; ok {
		out["evidence"] = normalizeEvidence(value)
	} else if creating {
		out["evidence"] = []any{}
	}
	if value, ok := payload["decision"]; ok {
		if value == nil || strings.TrimSpace(stringFrom(value)) == "" {
			out["decision"] = nil
		} else {
			decision := stringFrom(value)
			if !s.cfg.DecisionIDs[decision] {
				return nil, badRequest("decision must be one of: %s", sortedOptionIDs(s.cfg.Decisions))
			}
			out["decision"] = decision
		}
	} else if creating {
		out["decision"] = nil
	}
	if value, ok := payload["rating"]; ok {
		if value == nil || value == "" {
			out["rating"] = nil
		} else {
			number, valid := floatFrom(value)
			if !valid || number < 0 || number > 10 {
				return nil, badRequest("rating must be a number from 0 to 10")
			}
			out["rating"] = number
		}
	} else if creating {
		out["rating"] = nil
	}
	if value, ok := payload["root_cause"]; ok {
		rootCause, err := s.validateRootCause(value)
		if err != nil {
			return nil, err
		}
		out["root_cause"] = rootCause
	} else if creating {
		out["root_cause"] = nil
	}
	if value, ok := payload["tags"]; ok {
		rawList, ok := value.([]any)
		if !ok {
			if direct, okStr := value.([]string); okStr {
				rawList = make([]any, 0, len(direct))
				for _, item := range direct {
					rawList = append(rawList, item)
				}
			} else if value == nil {
				rawList = []any{}
			} else {
				return nil, badRequest("tags must be a list of non-empty strings")
			}
		}
		tags := []string{}
		for _, item := range rawList {
			str, ok := item.(string)
			if !ok || strings.TrimSpace(str) == "" {
				return nil, badRequest("tags must be a list of non-empty strings")
			}
			tags = append(tags, strings.TrimSpace(str))
		}
		out["tags"] = uniqueStrings(tags)
	} else if creating {
		out["tags"] = []string{}
	}
	if value, ok := payload["fix_version_id"]; ok {
		if value == nil || strings.TrimSpace(stringFrom(value)) == "" {
			out["fix_version_id"] = nil
		} else {
			id := stringFrom(value)
			if _, err := s.store.GetVersion(context.Background(), id); err != nil {
				return nil, badRequest("fix_version_id must reference a version in the library")
			}
			out["fix_version_id"] = id
		}
	} else if creating {
		out["fix_version_id"] = nil
	}
	if value, ok := payload["resolution_note"]; ok {
		if value != nil {
			if _, isStr := value.(string); !isStr {
				return nil, badRequest("resolution_note must be a string")
			}
		}
		out["resolution_note"] = strings.TrimSpace(stringFrom(value))
	} else if creating {
		out["resolution_note"] = ""
	}
	if value, ok := payload["linked_versions"]; ok {
		list := listFrom(value)
		if direct, okStr := value.([]string); okStr {
			list = make([]any, 0, len(direct))
			for _, item := range direct {
				list = append(list, item)
			}
		}
		links := []string{}
		for _, item := range list {
			str, ok := item.(string)
			if !ok || strings.TrimSpace(str) == "" {
				return nil, badRequest("linked_versions must be a list of version ids")
			}
			links = append(links, strings.TrimSpace(str))
		}
		out["linked_versions"] = uniqueStrings(links)
	} else if creating {
		out["linked_versions"] = []string{}
	}
	if value, ok := payload["source"]; ok {
		out["source"] = value
	}
	return out, nil
}

func sortedFacetIDs(cfg *Config) string {
	ids := make([]string, 0, len(cfg.Facets))
	for _, item := range cfg.Facets {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}

func sortedOptionIDs(items []Option) string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}

func findingVersionContext(ctx context.Context, s *Service, versionID string) (store.Version, map[string]any, error) {
	version, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Version{}, nil, notFound("version not found")
		}
		return store.Version{}, nil, err
	}
	snapshot, err := s.GetSnapshot(ctx, versionID)
	if err != nil {
		return store.Version{}, nil, err
	}
	return version, snapshot, nil
}

// CreateFinding validates and stores a structured review finding. Blocker/high
// findings automatically create investigation flags on related productions in review
// and related review/draft versions when auto_flag is enabled.
func (s *Service) CreateFinding(ctx context.Context, payload map[string]any, actor string) (map[string]any, []map[string]any, error) {
	versionID := stringFrom(payload["version_id"])
	if versionID == "" {
		return nil, nil, badRequest("finding requires version_id")
	}
	version, snapshot, err := findingVersionContext(ctx, s, versionID)
	if err != nil {
		return nil, nil, err
	}
	clean, err := s.validateFindingPayload(payload, snapshot, true)
	if err != nil {
		return nil, nil, err
	}
	var count int
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM production_snapshots`).Scan(&count)
	if count == 0 {
		if _, syncErr := s.SyncSnapshots(ctx, "project", ""); syncErr != nil {
			return nil, nil, syncErr
		}
	}
	now := isoNow()
	actorName := strings.TrimSpace(actor)
	if actorName == "" {
		actorName = strings.TrimSpace(stringFrom(payload["actor"]))
	}
	if actorName == "" {
		actorName = "operator"
	}
	title := strings.TrimSpace(stringFrom(clean["title"]))
	if title == "" {
		words := strings.Fields(stringFrom(clean["statement"]))
		title = strings.Join(words, " ")
		if len([]rune(title)) > 90 {
			title = string([]rune(title)[:87]) + "..."
		}
	}
	productionID := ""
	if production := mapFrom(snapshot["production"]); production != nil {
		productionID = stringFrom(production["id"])
	}
	workMeta := mapFrom(snapshot["work"])
	history := []any{map[string]any{"at": now, "actor": actorName, "action": "created"}}
	finding := map[string]any{
		"schema_version":  "vrooli.video.quality-finding/v1",
		"id":              newHex(32),
		"created_at":      now,
		"updated_at":      now,
		"actor":           actorName,
		"version_id":      version.ID,
		"work_id":         version.WorkID,
		"production_id":   productionID,
		"version_title":   stringFrom(workMeta["title"]),
		"version_label":   version.VersionLabel,
		"snapshot_id":     stringFrom(snapshot["snapshot_id"]),
		"facet":           clean["facet"],
		"kind":            clean["kind"],
		"severity":        clean["severity"],
		"status":          clean["status"],
		"scope":           clean["scope"],
		"title":           title,
		"statement":       clean["statement"],
		"desired_outcome": clean["desired_outcome"],
		"evidence":        clean["evidence"],
		"decision":        clean["decision"],
		"rating":          clean["rating"],
		"root_cause":      clean["root_cause"],
		"tags":            clean["tags"],
		"fix_version_id":  clean["fix_version_id"],
		"resolution_note": clean["resolution_note"],
		"linked_versions": clean["linked_versions"],
		"source":          clean["source"],
		"history":         history,
	}
	if err := s.insertFinding(ctx, finding); err != nil {
		return nil, nil, err
	}
	flags := []map[string]any{}
	if s.cfg.AutoFlag.Enabled && containsValue(s.cfg.AutoFlag.MinSeverities, stringFrom(finding["severity"])) {
		candidates, err := s.propagationCandidates(ctx, finding, snapshot)
		if err != nil {
			return nil, nil, err
		}
		for _, candidate := range candidates {
			if !boolFromMap(candidate, "eligible") {
				continue
			}
			if score, _ := floatFrom(candidate["score"]); score < s.cfg.AutoFlag.MinScore {
				continue
			}
			flag, created, err := s.createFlagFromCandidate(ctx, finding, candidate, "Auto-flagged from related "+stringFrom(finding["facet"])+" finding "+stringFrom(finding["id"])+" (score "+fmt.Sprintf("%.1f", candidate["score"])+").", actorName)
			if err != nil {
				return nil, nil, err
			}
			if created {
				flags = append(flags, flag)
			}
		}
		if len(flags) > 0 {
			updated, err := s.recordPropagation(ctx, finding, flags, actorName, "auto-propagated from shared production features")
			if err != nil {
				return nil, nil, err
			}
			finding = updated
		}
	}
	return finding, flags, nil
}

func boolFromMap(m map[string]any, key string) bool {
	b, _ := boolFrom(m[key])
	return b
}

func (s *Service) insertFinding(ctx context.Context, finding map[string]any) error {
	raw, err := json.Marshal(finding)
	if err != nil {
		return err
	}
	decision := ""
	if finding["decision"] != nil {
		decision = stringFrom(finding["decision"])
	}
	rootCause := mapFrom(finding["root_cause"])
	_, err = s.store.DB().ExecContext(ctx, `INSERT INTO quality_findings(
		id,version_id,work_id,production_id,facet,kind,severity,status,decision,title,statement,
		root_cause_class,shared_entity,snapshot_id,record_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		stringFrom(finding["id"]), stringFrom(finding["version_id"]), stringFrom(finding["work_id"]),
		stringFrom(finding["production_id"]), stringFrom(finding["facet"]), stringFrom(finding["kind"]),
		stringFrom(finding["severity"]), stringFrom(finding["status"]), decision,
		stringFrom(finding["title"]), stringFrom(finding["statement"]),
		stringFrom(rootCause["class"]), stringFrom(rootCause["shared_entity"]),
		stringFrom(finding["snapshot_id"]), string(raw),
		stringFrom(finding["created_at"]), stringFrom(finding["updated_at"]),
	)
	if err != nil {
		return fmt.Errorf("insert finding: %w", err)
	}
	return nil
}

func (s *Service) updateFindingRecord(ctx context.Context, finding map[string]any) error {
	raw, err := json.Marshal(finding)
	if err != nil {
		return err
	}
	decision := ""
	if finding["decision"] != nil {
		decision = stringFrom(finding["decision"])
	}
	rootCause := mapFrom(finding["root_cause"])
	_, err = s.store.DB().ExecContext(ctx, `UPDATE quality_findings SET
		facet=?,kind=?,severity=?,status=?,decision=?,title=?,statement=?,root_cause_class=?,shared_entity=?,
		snapshot_id=?,record_json=?,updated_at=? WHERE id=?`,
		stringFrom(finding["facet"]), stringFrom(finding["kind"]), stringFrom(finding["severity"]),
		stringFrom(finding["status"]), decision, stringFrom(finding["title"]), stringFrom(finding["statement"]),
		stringFrom(rootCause["class"]), stringFrom(rootCause["shared_entity"]),
		stringFrom(finding["snapshot_id"]), string(raw), stringFrom(finding["updated_at"]), stringFrom(finding["id"]),
	)
	if err != nil {
		return fmt.Errorf("update finding: %w", err)
	}
	return nil
}

func (s *Service) scanFinding(row interface{ Scan(...any) error }) (map[string]any, error) {
	var raw string
	if err := row.Scan(&raw); err != nil {
		return nil, err
	}
	record := mapFrom(decodeJSONText(raw))
	if len(record) == 0 {
		return nil, fmt.Errorf("finding record is unreadable")
	}
	return record, nil
}

func (s *Service) getFindingRaw(ctx context.Context, findingID string) (map[string]any, error) {
	if findingID == "" {
		return nil, notFound("finding not found")
	}
	record, err := s.scanFinding(s.store.DB().QueryRowContext(ctx, `SELECT record_json FROM quality_findings WHERE id=?`, findingID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("finding not found")
	}
	if err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Service) GetFinding(ctx context.Context, findingID string) (map[string]any, error) {
	finding, err := s.getFindingRaw(ctx, findingID)
	if err != nil {
		return nil, err
	}
	flags, err := s.ListFlags(ctx, "", "", "", findingID)
	if err == nil {
		finding["flags"] = flags
	}
	return finding, nil
}

func (s *Service) ListFindings(ctx context.Context, versionID, facet, status, severity, kind string) ([]map[string]any, error) {
	where := []string{}
	args := []any{}
	for _, item := range []struct{ column, value string }{
		{"version_id", versionID}, {"facet", facet}, {"status", status},
		{"severity", severity}, {"kind", kind},
	} {
		if strings.TrimSpace(item.value) != "" {
			where = append(where, item.column+" = ?")
			args = append(args, item.value)
		}
	}
	query := `SELECT record_json FROM quality_findings`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		finding, err := s.scanFinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, finding)
	}
	return out, rows.Err()
}

func (s *Service) UpdateFinding(ctx context.Context, findingID string, patch map[string]any, actor string) (map[string]any, error) {
	current, err := s.getFindingRaw(ctx, findingID)
	if err != nil {
		return nil, err
	}
	disallowed := []string{"id", "created_at", "updated_at", "version_id", "work_id", "production_id", "snapshot_id", "history", "schema_version", "actor"}
	for _, key := range disallowed {
		if _, ok := patch[key]; ok {
			return nil, badRequest("patch cannot change immutable finding field: %s", key)
		}
	}
	snapshot, err := s.StoredOrBuild(ctx, stringFrom(current["version_id"]))
	if err != nil {
		return nil, err
	}
	clean, err := s.validateFindingPayload(patch, snapshot, false)
	if err != nil {
		return nil, err
	}
	now := isoNow()
	actorName := strings.TrimSpace(actor)
	if actorName == "" {
		actorName = "operator"
	}
	updated := copyMap(current)
	changed := []string{}
	for key, value := range clean {
		if key == "source" {
			continue
		}
		if canonicalJSON(updated[key]) != canonicalJSON(value) {
			updated[key] = value
			changed = append(changed, key)
		}
	}
	updated["updated_at"] = now
	history := listFrom(current["history"])
	history = append(history, map[string]any{
		"at": now, "actor": actorName, "action": "updated", "changed": uniqueStrings(changed),
	})
	updated["history"] = history
	// Keep title in sync only when explicitly patched; derived titles stay stable.
	if err := s.updateFindingRecord(ctx, updated); err != nil {
		return nil, err
	}
	return s.GetFinding(ctx, findingID)
}

func (s *Service) StoredOrBuild(ctx context.Context, versionID string) (map[string]any, error) {
	return s.GetSnapshot(ctx, versionID)
}

func (s *Service) flagMap(ctx context.Context, flagID string) (map[string]any, error) {
	var raw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT record_json FROM quality_flags WHERE id=?`, flagID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("quality flag not found")
	}
	if err != nil {
		return nil, err
	}
	flag := mapFrom(decodeJSONText(raw))
	if len(flag) == 0 {
		return nil, fmt.Errorf("quality flag record is unreadable")
	}
	return flag, nil
}

func (s *Service) ListFlags(ctx context.Context, status, targetKind, targetID, findingID string) ([]map[string]any, error) {
	where := []string{}
	args := []any{}
	for _, item := range []struct{ column, value string }{
		{"status", status}, {"target_kind", targetKind}, {"target_id", targetID}, {"finding_id", findingID},
	} {
		if strings.TrimSpace(item.value) != "" {
			where = append(where, item.column+" = ?")
			args = append(args, item.value)
		}
	}
	query := `SELECT record_json FROM quality_flags`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY updated_at DESC, id"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		record := mapFrom(decodeJSONText(raw))
		if len(record) > 0 {
			out = append(out, record)
		}
	}
	return out, rows.Err()
}

func (s *Service) UpdateFlag(ctx context.Context, flagID string, patch map[string]any, actor string) (map[string]any, error) {
	current, err := s.flagMap(ctx, flagID)
	if err != nil {
		return nil, err
	}
	for key := range patch {
		if key != "status" && key != "note" && key != "actor" {
			return nil, badRequest("flag patch has unknown field(s): %s", key)
		}
	}
	now := isoNow()
	actorName := strings.TrimSpace(actor)
	if actorName == "" {
		actorName = "operator"
	}
	updated := copyMap(current)
	changed := []string{}
	if raw, ok := patch["status"]; ok {
		status := stringFrom(raw)
		if !s.cfg.FlagStatusIDs[status] {
			return nil, badRequest("flag status must be one of: %s", sortedOptionIDs(s.cfg.FlagStatuses))
		}
		if updated["status"] != status {
			updated["status"] = status
			changed = append(changed, "status")
		}
	}
	if raw, ok := patch["note"]; ok {
		note := strings.TrimSpace(stringFrom(raw))
		if updated["note"] != note {
			updated["note"] = note
			changed = append(changed, "note")
		}
	}
	updated["updated_at"] = now
	history := listFrom(current["history"])
	entry := map[string]any{"at": now, "actor": actorName, "action": "updated", "changed": uniqueStrings(changed)}
	if note := strings.TrimSpace(stringFrom(patch["note"])); note != "" {
		entry["note"] = note
	}
	history = append(history, entry)
	updated["history"] = history
	raw, err := json.Marshal(updated)
	if err != nil {
		return nil, err
	}
	_, err = s.store.DB().ExecContext(ctx, `UPDATE quality_flags SET status=?, record_json=?, updated_at=? WHERE id=?`,
		stringFrom(updated["status"]), string(raw), now, flagID)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

type propagationCandidate struct {
	VersionID       string
	ProductionID    string
	WorkID          string
	Title           string
	VersionLabel    string
	VersionStatus   string
	ProductionStage string
	ProductionState string
	Score           float64
	Matched         []map[string]any
	Why             string
	Eligible        bool
	TargetKind      string
	TargetID        string
}

func matchFeatureValues(left, right any) []string {
	toStrings := func(value any) []string {
		switch v := value.(type) {
		case nil:
			return nil
		case string:
			if strings.TrimSpace(v) == "" {
				return nil
			}
			return []string{v}
		case []string:
			return v
		case []any:
			out := []string{}
			for _, item := range v {
				if str := stringFrom(item); str != "" {
					out = append(out, str)
				}
			}
			return out
		case bool:
			if v {
				return []string{"true"}
			}
			return []string{"false"}
		case float64:
			return []string{fmt.Sprintf("%g", v)}
		default:
			return []string{fmt.Sprint(v)}
		}
	}
	a, b := toStrings(left), toStrings(right)
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, item := range a {
		for _, other := range b {
			if item == other && !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *Service) propagationCandidates(ctx context.Context, finding map[string]any, sourceSnapshot map[string]any) ([]map[string]any, error) {
	sourceVersionID := stringFrom(finding["version_id"])
	sourceFeatures := mapFrom(sourceSnapshot["features"])
	sourceProduction := mapFrom(sourceSnapshot["production"])
	sourceProductionID := stringFrom(sourceProduction["id"])
	sourceScope := stringFrom(mapFrom(sourceSnapshot["version"])["scope"])
	facet := stringFrom(finding["facet"])
	rules := s.cfg.RulesForFacet(facet)
	rows, err := s.store.DB().QueryContext(ctx, `SELECT snapshot_json FROM production_snapshots ORDER BY version_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byTarget := map[string]propagationCandidate{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		snapshot := mapFrom(decodeJSONText(raw))
		version := mapFrom(snapshot["version"])
		versionID := stringFrom(version["id"])
		if versionID == "" || versionID == sourceVersionID {
			continue
		}
		if sourceScope != "" && stringFrom(version["scope"]) != sourceScope {
			continue
		}
		features := mapFrom(snapshot["features"])
		matched := []map[string]any{}
		score := 0.0
		anchorMatched := false
		// Explicit shared-entity matches let an operator route one facet finding to
		// related works even when historical items have no production style card.
		sharedEntity := strings.TrimSpace(stringFrom(mapFrom(finding["root_cause"])["shared_entity"]))
		if sharedEntity != "" {
			targetEntities := stringsFromAny(features["shared_entities"])
			if containsValue(targetEntities, sharedEntity) {
				score += 6.0
				anchorMatched = true
				matched = append(matched, map[string]any{
					"feature": "shared_entity", "label": "same shared entity", "value": []string{sharedEntity},
					"weight": 6.0, "anchor": true,
				})
			}
		}
		for _, rule := range rules {
			shared := matchFeatureValues(sourceFeatures[rule.Feature], features[rule.Feature])
			if len(shared) == 0 {
				continue
			}
			extra := len(shared) - 1
			if extra > 2 {
				extra = 2
			}
			score += rule.Weight * (1 + float64(extra)*0.25)
			if rule.Anchor {
				anchorMatched = true
			}
			matched = append(matched, map[string]any{
				"feature": rule.Feature, "label": rule.Label, "value": shared,
				"weight": rule.Weight, "anchor": rule.Anchor,
			})
		}
		if len(matched) == 0 || !anchorMatched || score < s.cfg.Propagation.MinScore {
			continue
		}
		sort.SliceStable(matched, func(i, j int) bool {
			wi, _ := floatFrom(matched[i]["weight"])
			wj, _ := floatFrom(matched[j]["weight"])
			return wi > wj
		})
		production := mapFrom(snapshot["production"])
		productionID := stringFrom(production["id"])
		targetKind, targetID := "version", versionID
		targetTitle := firstNonEmpty(stringFrom(version["title"]), stringFrom(version["work_title"]))
		versionLabel := stringFrom(version["version_label"])
		if versionLabel != "" {
			targetTitle = targetTitle + " · " + versionLabel
		}
		productionStage := stringFrom(production["stage"])
		productionState := stringFrom(production["status"])
		eligible := false
		if productionID != "" {
			if productionID == sourceProductionID {
				continue
			}
			targetKind, targetID = "production", productionID
			targetTitle = firstNonEmpty(stringFrom(production["title"]), targetTitle)
			eligible = containsValue(s.cfg.AutoFlag.TargetStages, productionStage)
		} else {
			eligible = containsValue(s.cfg.AutoFlag.TargetVersionStatuses, stringFrom(version["status"]))
		}
		whyParts := []string{}
		for _, item := range matched {
			values := stringsFromAny(item["value"])
			whyParts = append(whyParts, fmt.Sprintf("%s: %s", stringFrom(item["label"]), strings.Join(values, ", ")))
		}
		candidate := propagationCandidate{
			VersionID: versionID, ProductionID: productionID, WorkID: stringFrom(version["work_id"]),
			Title: targetTitle, VersionLabel: versionLabel, VersionStatus: stringFrom(version["status"]),
			ProductionStage: productionStage, ProductionState: productionState, Score: score,
			Matched: matched, Why: strings.Join(whyParts, "; "), Eligible: eligible,
			TargetKind: targetKind, TargetID: targetID,
		}
		key := targetKind + "|" + targetID
		if existing, ok := byTarget[key]; !ok || candidate.Score > existing.Score {
			byTarget[key] = candidate
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	existingFlags := map[string]int{}
	flagRows, err := s.store.DB().QueryContext(ctx, `SELECT target_kind,target_id,COUNT(*) FROM quality_flags WHERE finding_id=? GROUP BY target_kind,target_id`, stringFrom(finding["id"]))
	if err == nil {
		for flagRows.Next() {
			var kind, id string
			var count int
			if err := flagRows.Scan(&kind, &id, &count); err == nil {
				existingFlags[kind+"|"+id] = count
			}
		}
		flagRows.Close()
	}
	candidates := make([]map[string]any, 0, len(byTarget))
	for _, candidate := range byTarget {
		candidates = append(candidates, map[string]any{
			"target_kind": candidate.TargetKind, "target_id": candidate.TargetID,
			"target_version_id": candidate.VersionID, "version_id": candidate.VersionID,
			"production_id": candidate.ProductionID, "work_id": candidate.WorkID,
			"title": candidate.Title, "version_label": candidate.VersionLabel,
			"version_status": candidate.VersionStatus, "production_stage": candidate.ProductionStage,
			"production_status": candidate.ProductionState, "score": candidate.Score,
			"matched": candidate.Matched, "why": candidate.Why, "eligible": candidate.Eligible,
			"existing_flags": existingFlags[candidate.TargetKind+"|"+candidate.TargetID],
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		si, _ := floatFrom(candidates[i]["score"])
		sj, _ := floatFrom(candidates[j]["score"])
		if si != sj {
			return si > sj
		}
		return stringFrom(candidates[i]["title"]) < stringFrom(candidates[j]["title"])
	})
	return candidates, nil
}

func (s *Service) Propagation(ctx context.Context, findingID string) (map[string]any, error) {
	finding, err := s.getFindingRaw(ctx, findingID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.GetSnapshot(ctx, stringFrom(finding["version_id"]))
	if err != nil {
		return nil, err
	}
	candidates, err := s.propagationCandidates(ctx, finding, snapshot)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"schema_version": 1,
		"finding_id":     findingID,
		"version_id":     finding["version_id"],
		"facet":          finding["facet"],
		"snapshot_id":    snapshot["snapshot_id"],
		"count":          len(candidates),
		"eligible_count": countEligible(candidates),
		"candidates":     candidates,
		"note":           "Candidates are derived from shared production-snapshot features and require at least one anchor feature match. Auto-flagging applies to related productions in review or related review/draft versions when severity is blocker/high; manual propagation can target any candidate.",
	}, nil
}

func countEligible(candidates []map[string]any) int {
	n := 0
	for _, candidate := range candidates {
		if boolFromMap(candidate, "eligible") {
			n++
		}
	}
	return n
}

func (s *Service) createFlagFromCandidate(ctx context.Context, finding map[string]any, candidate map[string]any, notice, actor string) (map[string]any, bool, error) {
	targetKind := stringFrom(candidate["target_kind"])
	targetID := stringFrom(candidate["target_id"])
	findingID := stringFrom(finding["id"])
	var existingRaw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT record_json FROM quality_flags WHERE finding_id=? AND target_kind=? AND target_id=?`, findingID, targetKind, targetID).Scan(&existingRaw)
	if err == nil {
		return mapFrom(decodeJSONText(existingRaw)), false, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	now := isoNow()
	if strings.TrimSpace(actor) == "" {
		actor = "operator"
	}
	score, _ := floatFrom(candidate["score"])
	flag := map[string]any{
		"schema_version":    "vrooli.video.quality-flag/v1",
		"id":                newHex(32),
		"finding_id":        findingID,
		"finding_title":     finding["title"],
		"finding_statement": finding["statement"],
		"finding_status":    finding["status"],
		"source_version_id": finding["version_id"],
		"facet":             finding["facet"],
		"severity":          finding["severity"],
		"target_kind":       targetKind,
		"target_id":         targetID,
		"target_version_id": candidate["target_version_id"],
		"target_title":      candidate["title"],
		"score":             score,
		"why":               candidate["why"],
		"matched":           candidate["matched"],
		"status":            "open",
		"notice":            notice,
		"note":              "",
		"created_at":        now,
		"updated_at":        now,
		"history": []any{
			map[string]any{"at": now, "actor": actor, "action": "created", "note": notice},
		},
	}
	raw, err := json.Marshal(flag)
	if err != nil {
		return nil, false, err
	}
	matchedRaw, _ := json.Marshal(candidate["matched"])
	_, err = s.store.DB().ExecContext(ctx, `INSERT INTO quality_flags(
		id,finding_id,source_version_id,target_kind,target_id,target_version_id,target_title,facet,severity,
		status,score,why,matched_json,record_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		stringFrom(flag["id"]), findingID, stringFrom(finding["version_id"]), targetKind, targetID,
		stringFrom(flag["target_version_id"]), stringFrom(flag["target_title"]), stringFrom(flag["facet"]),
		stringFrom(flag["severity"]), "open", score, stringFrom(flag["why"]), string(matchedRaw),
		string(raw), now, now,
	)
	if err != nil {
		return nil, false, fmt.Errorf("insert flag: %w", err)
	}
	return flag, true, nil
}

func (s *Service) recordPropagation(ctx context.Context, finding map[string]any, flags []map[string]any, actor, note string) (map[string]any, error) {
	updated := copyMap(finding)
	links := stringsFromAny(finding["linked_versions"])
	targets := make([]map[string]any, 0, len(flags))
	for _, flag := range flags {
		links = append(links, stringFrom(flag["target_version_id"]))
		targets = append(targets, map[string]any{
			"kind": flag["target_kind"], "id": flag["target_id"], "flag_id": flag["id"],
		})
	}
	updated["linked_versions"] = uniqueStrings(links)
	now := isoNow()
	updated["updated_at"] = now
	history := listFrom(finding["history"])
	history = append(history, map[string]any{
		"at": now, "actor": actor, "action": "propagated", "note": note, "targets": targets,
	})
	updated["history"] = history
	if err := s.updateFindingRecord(ctx, updated); err != nil {
		return nil, err
	}
	return updated, nil
}

// Propagate creates (or returns existing) investigation flags for a finding's related targets.
func (s *Service) Propagate(ctx context.Context, findingID string, requestedTargets []map[string]any, includeIneligible bool, note, actor string) (map[string]any, error) {
	finding, err := s.getFindingRaw(ctx, findingID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.GetSnapshot(ctx, stringFrom(finding["version_id"]))
	if err != nil {
		return nil, err
	}
	candidates, err := s.propagationCandidates(ctx, finding, snapshot)
	if err != nil {
		return nil, err
	}
	byKey := map[string]map[string]any{}
	for _, candidate := range candidates {
		byKey[stringFrom(candidate["target_kind"])+"|"+stringFrom(candidate["target_id"])] = candidate
	}
	selected := []map[string]any{}
	if len(requestedTargets) > 0 {
		seen := map[string]bool{}
		for _, target := range requestedTargets {
			key := stringFrom(target["kind"]) + "|" + stringFrom(target["id"])
			candidate, ok := byKey[key]
			if !ok {
				return nil, badRequest("target %s is not a current propagation candidate; refresh propagation and choose a listed candidate", key)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			selected = append(selected, candidate)
		}
	} else {
		for _, candidate := range candidates {
			if boolFromMap(candidate, "eligible") || includeIneligible {
				selected = append(selected, candidate)
			}
		}
	}
	now := isoNow()
	if strings.TrimSpace(actor) == "" {
		actor = "operator"
	}
	notice := strings.TrimSpace(note)
	if notice == "" {
		notice = "Flagged for investigation/regeneration from related finding " + findingID + "."
	}
	createdFlags := []map[string]any{}
	allFlags := []map[string]any{}
	for _, candidate := range selected {
		flag, created, err := s.createFlagFromCandidate(ctx, finding, candidate, notice, actor)
		if err != nil {
			return nil, err
		}
		allFlags = append(allFlags, flag)
		if created {
			createdFlags = append(createdFlags, flag)
		}
	}
	updated := finding
	if len(createdFlags) > 0 {
		updated, err = s.recordPropagation(ctx, finding, createdFlags, actor, "propagated by "+actor+" at "+now)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"schema_version": 1,
		"finding":        updated,
		"finding_id":     findingID,
		"created":        len(createdFlags),
		"flags":          allFlags,
		"selected":       len(selected),
		"candidates":     len(candidates),
	}, nil
}

func (s *Service) UnresolvedFlags(ctx context.Context, targetKind, targetID string) ([]map[string]any, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT record_json FROM quality_flags
		WHERE target_kind=? AND target_id=? AND status NOT IN ('resolved','dismissed') ORDER BY created_at DESC`, targetKind, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		record := mapFrom(decodeJSONText(raw))
		if len(record) > 0 {
			out = append(out, record)
		}
	}
	return out, rows.Err()
}

func (s *Service) BlockingFindingsForVersion(ctx context.Context, versionID string) ([]map[string]any, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT record_json FROM quality_findings
		WHERE version_id=? AND status IN ('open','investigating') AND severity IN ('blocker','high') ORDER BY created_at DESC`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		record := mapFrom(decodeJSONText(raw))
		if len(record) > 0 {
			out = append(out, record)
		}
	}
	return out, rows.Err()
}

func (s *Service) Trust(ctx context.Context) (map[string]any, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT snapshot_json FROM production_snapshots ORDER BY version_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	snapshots := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		record := mapFrom(decodeJSONText(raw))
		if len(record) > 0 {
			snapshots = append(snapshots, record)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	findings, err := s.ListFindings(ctx, "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	openFindings := []map[string]any{}
	for _, finding := range findings {
		status := stringFrom(finding["status"])
		if status != "fixed" && status != "verified" && status != "accepted" && status != "wontfix" && status != "duplicate" {
			openFindings = append(openFindings, finding)
		}
	}
	entityFindings := map[string][]map[string]any{}
	for _, finding := range openFindings {
		rootCause := mapFrom(finding["root_cause"])
		shared := stringFrom(rootCause["shared_entity"])
		if strings.Contains(shared, ":") {
			entityFindings[shared] = append(entityFindings[shared], finding)
		}
	}
	type bucket struct {
		versions map[string]bool
		passed   map[string]bool
		rated    map[string]bool
		approved map[string]bool
		examples []map[string]any
	}
	dimensions := []struct {
		Name       string
		Prefix     string
		Feature    string
		indicators bool
	}{
		{"formats", "format", "format_key", false},
		{"approaches", "approach", "approach", false},
		{"aesthetics", "aesthetic", "aesthetic", false},
		{"hooks", "hook", "hook_archetype", false},
		{"story_devices", "story_device", "story_device", false},
		{"palette_systems", "palette_system", "palette_system", false},
		{"type_treatments", "type_treatment", "type_treatment", false},
		{"motion_languages", "motion_language", "motion_language", false},
		{"sound_palettes", "sound_palette", "sound_palette", false},
		{"caption_kits", "text_kit", "text_kit", false},
		{"ad_formats", "ad_format", "ad_format", false},
		{"channels", "channel", "channel", false},
		{"skills", "skill", "skills", true},
		{"postures", "posture", "posture", false},
		{"technologies", "technology", "technologies", true},
	}
	buckets := map[string]map[string]*bucket{}
	for _, dim := range dimensions {
		buckets[dim.Name] = map[string]*bucket{}
	}
	ensure := func(dim, id string) *bucket {
		b := buckets[dim][id]
		if b == nil {
			b = &bucket{versions: map[string]bool{}, passed: map[string]bool{}, rated: map[string]bool{}, approved: map[string]bool{}}
			buckets[dim][id] = b
		}
		return b
	}
	totals := map[string]any{"versions": len(snapshots), "findings": len(findings), "open_findings": len(openFindings), "blockers": 0, "rated_versions": 0, "approved_versions": 0}
	openFlags, _ := s.ListFlags(ctx, "", "", "", "")
	flagsOpen := 0
	for _, flag := range openFlags {
		status := stringFrom(flag["status"])
		if status != "resolved" && status != "dismissed" {
			flagsOpen++
		}
	}
	totals["open_flags"] = flagsOpen
	for _, finding := range openFindings {
		if stringFrom(finding["severity"]) == "blocker" {
			totals["blockers"] = int(totals["blockers"].(int)) + 1
		}
	}
	for _, snapshot := range snapshots {
		version := mapFrom(snapshot["version"])
		versionID := stringFrom(version["id"])
		features := mapFrom(snapshot["features"])
		evidence := mapFrom(snapshot["evidence"])
		audit := mapFrom(evidence["audit"])
		passed := boolFromMap(audit, "passed")
		ratings := listFrom(evidence["ratings"])
		anyRating := false
		approved := false
		for _, raw := range ratings {
			row := mapFrom(raw)
			rating, ok := floatFrom(row["rating"])
			if !ok {
				continue
			}
			scale, _ := floatFrom(row["scale"])
			if scale <= 0 {
				scale = 10
			}
			normalized := rating
			if scale != 10 {
				normalized = rating / scale * 10
			}
			anyRating = true
			decision := stringFrom(row["decision"])
			if normalized >= 9.5 && containsValue([]string{"publish_as_is", "publishable", "approve", "approved"}, decision) {
				approved = true
			}
		}
		example := map[string]any{
			"version_id": versionID, "title": version["title"], "work_id": version["work_id"],
			"version_label": version["version_label"], "status": version["status"],
		}
		for _, dim := range dimensions {
			values := []string{}
			if dim.indicators {
				values = stringsFromAny(features[dim.Feature])
			} else if value := stringFrom(features[dim.Feature]); value != "" {
				values = []string{value}
			}
			if len(values) == 0 {
				continue
			}
			for _, value := range values {
				b := ensure(dim.Name, value)
				b.versions[versionID] = true
				if passed {
					b.passed[versionID] = true
				}
				if anyRating {
					b.rated[versionID] = true
				}
				if approved {
					b.approved[versionID] = true
				}
				if len(b.examples) < 3 && !alreadyExample(b.examples, versionID) {
					b.examples = append(b.examples, example)
				}
			}
		}
		if anyRating {
			totals["rated_versions"] = int(totals["rated_versions"].(int)) + 1
		}
		if approved {
			totals["approved_versions"] = int(totals["approved_versions"].(int)) + 1
		}
	}
	outDimensions := map[string]any{}
	for _, dim := range dimensions {
		rowsOut := []map[string]any{}
		ids := make([]string, 0, len(buckets[dim.Name]))
		for id := range buckets[dim.Name] {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			b := buckets[dim.Name][id]
			openItems := entityFindings[dim.Prefix+":"+id]
			openBlockers := 0
			for _, item := range openItems {
				if severity := stringFrom(item["severity"]); severity == "blocker" || severity == "high" {
					openBlockers++
				}
			}
			state := "unrecorded"
			switch {
			case len(b.versions) == 0:
				state = "unrecorded"
			case openBlockers > 0:
				state = "experimental"
			case len(b.approved) > 0:
				state = "verified"
			case len(b.passed) == len(b.versions) && len(b.passed) > 0:
				state = "audit-passed"
			default:
				state = "experimental"
			}
			rowsOut = append(rowsOut, map[string]any{
				"id": id, "editions": len(b.versions), "versions": len(b.versions),
				"audit_passed": len(b.passed), "audit_failed": len(b.versions) - len(b.passed),
				"rated": len(b.rated), "approved": len(b.approved),
				"open_findings": len(openItems), "open_blockers": openBlockers,
				"trust_state": state, "examples": b.examples,
			})
		}
		outDimensions[dim.Name] = map[string]any{"count": len(rowsOut), "items": rowsOut}
	}
	return map[string]any{
		"schema_version": "vrooli.video.quality-trust/v1",
		"note":           "Trust states summarize retained evidence, not a calibrated taste score. verified requires an exact-version operator rating at 9.5+ with a publishable decision on a version using the entity and no open high finding tied to that entity; audit-passed means automated floor reports pass; experimental means evidence is failed, thin or carries open high findings.",
		"totals":         totals,
		"states":         s.cfg.TrustStates,
		"dimensions":     outDimensions,
	}, nil
}

func alreadyExample(examples []map[string]any, versionID string) bool {
	for _, item := range examples {
		if stringFrom(item["version_id"]) == versionID {
			return true
		}
	}
	return false
}
