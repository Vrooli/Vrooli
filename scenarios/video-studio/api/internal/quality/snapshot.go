package quality

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"video-studio/internal/store"
)

type Service struct {
	store *store.Store
	cfg   *Config
}

func New(s *store.Store, configPath string) (*Service, error) {
	cfg, err := Load(configPath)
	if err != nil {
		return nil, err
	}
	return &Service{store: s, cfg: cfg}, nil
}

func (s *Service) Store() *store.Store { return s.store }
func (s *Service) Config() *Config     { return s.cfg }
func (s *Service) Now() string         { return isoNow() }
func isoNow() string                   { return time.Now().UTC().Format(time.RFC3339) }
func hashString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func canonicalJSON(value any) string   { raw, _ := json.Marshal(value); return string(raw) }
func canonicalDigest(value any) string { return hashString(canonicalJSON(value)) }
func mapFrom(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
func listFrom(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	}
	return []any{}
}
func stringFrom(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}
func boolFrom(value any) (bool, bool) {
	if b, ok := value.(bool); ok {
		return b, true
	}
	return false, false
}
func floatFrom(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func decodeJSONText(raw string) any {
	var out any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func stringsFromAny(value any) []string {
	out := []string{}
	switch v := value.(type) {
	case []string:
		out = append(out, v...)
	case []any:
		for _, item := range v {
			if str := stringFrom(item); str != "" {
				out = append(out, str)
			} else if obj := mapFrom(item); obj != nil {
				if id := stringFrom(obj["id"]); id != "" {
					out = append(out, id)
				}
			}
		}
	case string:
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return uniqueStrings(out)
}

func dimensionID(value any) string {
	if str := stringFrom(value); str != "" {
		return str
	}
	obj := mapFrom(value)
	if obj != nil {
		return stringFrom(obj["id"])
	}
	return ""
}

func dimensionSummary(value any) map[string]any {
	if str := stringFrom(value); str != "" {
		return map[string]any{"id": str}
	}
	obj := mapFrom(value)
	if obj == nil || len(obj) == 0 {
		return nil
	}
	out := map[string]any{"id": dimensionID(obj)}
	for _, key := range []string{"name", "guidance", "mechanism"} {
		if str := stringFrom(obj[key]); str != "" {
			out[key] = str
		}
	}
	return out
}

const snapshotSchema = "vrooli.video.production-snapshot/v1"

func (s *Service) findProductionForVersion(ctx context.Context, version store.Version) (*store.Production, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id FROM productions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var byArtifact *store.Production
	for _, id := range ids {
		production, err := s.store.GetProduction(ctx, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if production.ID == version.WorkID || production.ID == version.ID {
			copy := production
			return &copy, nil
		}
		if byArtifact == nil {
			for _, stage := range production.Stages {
				if artifactReferences(stage.Artifact, version.ID, version.Sha256) {
					copy := production
					byArtifact = &copy
					break
				}
			}
		}
	}
	return byArtifact, nil
}

func artifactReferences(value any, versionID, sha string) bool {
	if versionID == "" && sha == "" {
		return false
	}
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if artifactReferences(item, versionID, sha) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if artifactReferences(item, versionID, sha) {
				return true
			}
		}
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return false
		}
		if versionID != "" && (text == versionID || strings.HasSuffix(text, "/"+versionID) || strings.HasSuffix(text, "_"+versionID)) {
			return true
		}
		if sha != "" && (text == sha || strings.HasSuffix(text, "/"+sha)) {
			return true
		}
	}
	return false
}

func normalizeGuidance(raw any, styleCard map[string]any, cfg *Config) map[string]any {
	guidance := mapFrom(raw)
	result := map[string]any{
		"posture":    "unrecorded",
		"skills":     []any{},
		"deviations": []any{},
		"recorded":   false,
	}
	if len(guidance) == 0 {
		inferred := []any{}
		for _, skill := range stringsFromAny(styleCard["skills"]) {
			inferred = append(inferred, map[string]any{
				"id": skill, "usage": "launchpad", "source": "style-card-inferred",
				"digest": skillDigest(skill),
			})
		}
		if len(inferred) > 0 {
			result["inferred_skills"] = inferred
		}
		result["note"] = "No explicit guidance block was recorded; posture is unrecorded and style-card skills are listed as inferred launchpads."
		return result
	}
	posture := stringFrom(guidance["posture"])
	if posture == "" {
		posture = "unrecorded"
	}
	result["posture"] = posture
	result["recorded"] = true
	skills := []any{}
	for _, item := range listFrom(guidance["skills"]) {
		switch v := item.(type) {
		case string:
			skills = append(skills, map[string]any{"id": v, "usage": "applied", "source": "recorded", "digest": skillDigest(v)})
		case map[string]any:
			id := stringFrom(v["id"])
			if id == "" {
				continue
			}
			row := map[string]any{"id": id, "usage": stringFrom(v["usage"]), "source": "recorded", "digest": skillDigest(id)}
			if row["usage"] == "" {
				row["usage"] = "applied"
			}
			if rev, ok := v["revision"]; ok && rev != nil {
				row["revision"] = rev
			}
			if note := stringFrom(v["note"]); note != "" {
				row["note"] = note
			}
			skills = append(skills, row)
		}
	}
	result["skills"] = skills
	deviations := []any{}
	for _, item := range listFrom(guidance["deviations"]) {
		switch v := item.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				deviations = append(deviations, map[string]any{"note": strings.TrimSpace(v)})
			}
		case map[string]any:
			note := strings.TrimSpace(stringFrom(v["note"]))
			if note == "" {
				continue
			}
			row := map[string]any{"note": note}
			if owner := stringFrom(v["owner"]); owner != "" {
				row["owner"] = owner
			}
			if why := stringFrom(v["why"]); why != "" {
				row["why"] = why
			}
			deviations = append(deviations, row)
		}
	}
	result["deviations"] = deviations
	for _, key := range []string{"ambition", "note", "references", "prompt_template", "research"} {
		if value, ok := guidance[key]; ok && value != nil {
			result[key] = value
		}
	}
	if posture != "unrecorded" {
		if p, ok := cfg.Postures[posture]; ok {
			result["posture_label"] = p.Label
			result["directive"] = p.Directive
		}
	}
	return result
}

func skillDigest(skillID string) string {
	if content := skillSource(skillID); content != "" {
		return hashString(content)[:12]
	}
	return ""
}

func skillSource(skillID string) string {
	if skillID == "" || strings.ContainsAny(skillID, `/\`) || skillID == "." || skillID == ".." {
		return ""
	}
	cwd, err := os.Getwd()
	if err == nil {
		dir := cwd
		for i := 0; i < 8; i++ {
			candidates := []string{
				filepath.Join(dir, "scenarios", "video-studio", "skills", skillID, "SKILL.md"),
				filepath.Join(dir, "scenarios", "book-studio", "skills", skillID, "SKILL.md"),
				filepath.Join(dir, "scenarios", "prompt-manager", "store", "skills", "packs", "core", skillID, "SKILL.md"),
			}
			for _, candidate := range candidates {
				if data, err := os.ReadFile(candidate); err == nil {
					return string(data)
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

func stageSummary(stage store.ProductionStage) map[string]any {
	artifact := compactArtifactValue(stage.Artifact)
	row := map[string]any{
		"stage":           stage.Stage,
		"status":          stage.Status,
		"updated_at":      stage.UpdatedAt,
		"artifact_sha256": canonicalDigest(stage.Artifact),
		"artifact_keys":   sortedKeys(stage.Artifact),
		"gate_ok":         stage.Gate["ok"],
		"artifact":        artifact,
	}
	return row
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// compactArtifactValue keeps the contract information an agent needs while
// replacing large result lists with a digest and summary. The full artifact
// remains available from the production API.
func compactArtifactValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			if key == "results" {
				if list, ok := item.([]any); ok {
					if _, hasSummary := v["summary"]; hasSummary {
						continue
					}
					out[key] = map[string]any{"count": len(list), "sha256": canonicalDigest(list)}
					continue
				}
			}
			if key == "checks" {
				if list, ok := item.([]any); ok && len(list) > 8 {
					out[key] = map[string]any{"count": len(list), "sha256": canonicalDigest(list)}
					continue
				}
			}
			out[key] = compactArtifactValue(item)
		}
		return out
	case []any:
		if len(v) > 40 {
			return map[string]any{"count": len(v), "sha256": canonicalDigest(v)}
		}
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, compactArtifactValue(item))
		}
		return out
	default:
		return value
	}
}

type floorReportSummary struct {
	Path         string         `json:"path"`
	Schema       string         `json:"schema,omitempty"`
	ReportSHA256 string         `json:"report_sha256"`
	Summary      map[string]any `json:"summary"`
	FailedRules  []string       `json:"failed_rules,omitempty"`
	WarnRules    []string       `json:"warn_rules,omitempty"`
	Total        int            `json:"total"`
	Passed       bool           `json:"passed"`
}

func collectFloorReports(value any, path string, out *[]floorReportSummary) {
	switch v := value.(type) {
	case map[string]any:
		if _, hasResults := v["results"]; hasResults {
			if _, hasSummary := v["summary"]; hasSummary {
				results := listFrom(v["results"])
				failed := []string{}
				warned := []string{}
				for _, raw := range results {
					row := mapFrom(raw)
					ruleID := stringFrom(row["rule_id"])
					verdict := stringFrom(row["verdict"])
					if verdict == "fail" || verdict == "error" {
						failed = append(failed, ruleID)
					} else if verdict == "warn" || verdict == "warning" {
						warned = append(warned, ruleID)
					}
				}
				summary := mapFrom(v["summary"])
				report := floorReportSummary{
					Path:         path,
					Schema:       stringFrom(v["schema"]),
					ReportSHA256: canonicalDigest(v),
					Summary:      summary,
					FailedRules:  failed,
					WarnRules:    warned,
					Total:        len(results),
					Passed:       len(failed) == 0,
				}
				if _, ok := summary["fail"]; !ok {
					report.Summary = map[string]any{"total": len(results), "fail": len(failed), "warn": len(warned)}
				}
				*out = append(*out, report)
				return
			}
		}
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			collectFloorReports(v[key], path+"/"+key, out)
		}
	case []any:
		for index, item := range v {
			collectFloorReports(item, fmt.Sprintf("%s[%d]", path, index), out)
		}
	}
}

func styleDimensionIDs(card map[string]any) map[string]string {
	out := map[string]string{}
	for _, key := range []string{
		"story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette",
	} {
		if id := dimensionID(card[key]); id != "" {
			out[key] = id
		}
	}
	if aesthetic := stringFrom(card["primary_aesthetic"]); aesthetic != "" {
		out["aesthetic"] = aesthetic
	}
	if codeStyle := mapFrom(card["code_style"]); len(codeStyle) > 0 {
		if id := stringFrom(codeStyle["id"]); id != "" {
			out["code_style"] = id
		}
	}
	return out
}

func durationBand(seconds float64) string {
	switch {
	case seconds <= 0:
		return ""
	case seconds < 15:
		return "under-15s"
	case seconds < 30:
		return "15-30s"
	case seconds < 60:
		return "30-60s"
	case seconds < 180:
		return "1-3m"
	default:
		return "over-3m"
	}
}

func styleCardBrief(card map[string]any) map[string]any {
	if len(card) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, key := range []string{
		"schema", "format", "category", "name", "direction_name", "direction_role", "direction_index",
		"style_key", "seed", "draw_seed", "aspect_ratio", "channel", "campaign", "primary_aesthetic",
		"secondary_aesthetic", "hook_archetype", "promise", "description", "runtime_seconds", "pins",
		"design_aesthetics", "technologies", "skills", "quality_rules", "structure", "hook", "sound",
		"motion", "typography", "visual_grammar", "disclosure", "sources", "source_record", "evidence_grade",
		"status", "diversity", "distinctness", "code_style",
	} {
		if value, ok := card[key]; ok {
			out[key] = value
		}
	}
	for _, key := range []string{"story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette"} {
		if value := dimensionSummary(card[key]); value != nil {
			out[key] = value
		}
	}
	return out
}

func codeStyleID(card map[string]any) string {
	codeStyle := mapFrom(card["code_style"])
	if codeStyle == nil {
		return ""
	}
	return stringFrom(codeStyle["id"])
}

func setVsSeeded(production *store.Production, card map[string]any, plan map[string]any) map[string]any {
	pins := mapFrom(card["pins"])
	selected := map[string]any{}
	directions := listFrom(plan["directions"])
	if len(directions) > 0 {
		bestIndex := -1.0
		if idx, ok := floatFrom(card["direction_index"]); ok {
			bestIndex = idx
		}
		for _, raw := range directions {
			direction := mapFrom(raw)
			if bestIndex >= 0 {
				if idx, ok := floatFrom(direction["direction_index"]); ok && idx == bestIndex {
					selected = direction
					break
				}
			}
			if stringFrom(direction["style_key"]) != "" && stringFrom(direction["style_key"]) == stringFrom(card["style_key"]) {
				selected = direction
				break
			}
		}
	}
	candidatePins := pins
	if len(candidatePins) == 0 {
		candidatePins = mapFrom(selected["pins"])
	}
	explicit := map[string]any{
		"seed": production.Seed, "posture": production.Posture, "format_key": production.FormatKey,
		"ad_format": production.AdFormat, "hook_archetype": production.HookArchetype,
		"category": production.Category, "lane": production.Lane, "campaign": production.Campaign,
	}
	setFields := map[string]string{}
	for key, value := range candidatePins {
		if value != nil && stringFrom(value) != "" {
			setFields["pin:"+key] = "set"
		}
	}
	for _, key := range []string{"format_key", "ad_format", "hook_archetype", "category", "lane", "campaign"} {
		if stringFrom(explicit[key]) != "" {
			setFields[key] = "set"
		}
	}
	setFields["seed"] = "set"
	if production.Posture != "" {
		setFields["posture"] = "set"
	}
	seeded := map[string]any{
		"style_key": card["style_key"], "direction_name": card["direction_name"],
		"direction_role": card["direction_role"], "direction_index": card["direction_index"], "code_style": codeStyleID(card),
		"dimensions": styleDimensionIDs(card), "channel": card["channel"], "aspect_ratio": card["aspect_ratio"],
	}
	for _, key := range []string{
		"style_key", "direction_name", "direction_role", "direction_index", "channel", "aspect_ratio",
		"primary_aesthetic", "code_style", "story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette",
	} {
		if _, ok := setFields[key]; !ok {
			setFields[key] = "seeded"
		}
	}
	return map[string]any{
		"pins":     candidatePins,
		"explicit": explicit,
		"seeded":   seeded,
		"sources":  setFields,
		"selected_direction": map[string]any{
			"direction_index": selected["direction_index"], "direction_role": selected["direction_role"],
			"direction_name": selected["direction_name"], "style_key": selected["style_key"],
			"draw_seed": selected["draw_seed"], "pins": selected["pins"],
		},
		"note": "Pins, seed and operator/brief fields were set. Remaining style axes were drawn deterministically from the seed with the campaign diversity guard; no hidden random values exist outside the recorded plan.",
	}
}

func (s *Service) workMeta(ctx context.Context, workID string) map[string]any {
	var title, scope, category, lane, formatKey, campaign, status, summary string
	err := s.store.DB().QueryRowContext(ctx, `SELECT title,scope,category,lane,format_key,campaign,status,summary FROM works WHERE id=?`, workID).
		Scan(&title, &scope, &category, &lane, &formatKey, &campaign, &status, &summary)
	if err != nil {
		return map[string]any{}
	}
	return map[string]any{
		"id": workID, "title": title, "scope": scope, "category": category, "lane": lane,
		"format_key": formatKey, "campaign": campaign, "status": status, "summary": summary,
	}
}

func expandHomePath(value string) string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

func provenanceKind(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov", ".webm", ".mkv":
		return "video"
	case ".wav", ".mp3", ".flac", ".aif", ".aiff", ".m4a", ".ogg":
		return "audio"
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg":
		return "image"
	case ".py", ".go", ".ts", ".tsx", ".js", ".jsx", ".sh", ".rb", ".cpp", ".c", ".rs":
		return "script"
	case ".json", ".jsonl", ".yaml", ".yml", ".toml", ".csv", ".xml":
		return "data"
	case ".md", ".txt", ".srt", ".vtt", ".ass":
		return "doc"
	case ".blend", ".glb", ".gltf", ".fbx", ".obj", ".stl", ".rbxmx", ".mcfunction":
		return "source-3d"
	case ".html", ".css":
		return "composition"
	default:
		return "other"
	}
}

func shouldSkipProvenanceDir(name string) bool {
	if name == ".deliverables" {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "__pycache__", ".pytest_cache", ".git", "coverage", "dist", "build", "vendor":
		return true
	}
	return false
}

// collectProvenance discovers read-only source/evidence artifacts around the
// recorded owner run and deliverable manifest. It stores metadata and small
// text hashes only; it never copies media or depends on research files at query time.
func (s *Service) collectProvenance(owner, manifestPath string) map[string]any {
	roots := []string{}
	addRoot := func(value string) {
		resolved := expandHomePath(value)
		if resolved == "" {
			return
		}
		if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
			return
		}
		for _, existing := range roots {
			if existing == resolved {
				return
			}
		}
		roots = append(roots, resolved)
	}
	if idx := strings.Index(manifestPath, "/.deliverables/"); idx > 0 {
		addRoot(manifestPath[:idx])
	} else if manifestPath != "" {
		addRoot(filepath.Dir(filepath.Dir(manifestPath)))
	}
	addRoot(owner)
	artifacts := []map[string]any{}
	truncated := false
	const maxArtifacts = 120
	for _, root := range roots {
		if len(artifacts) >= maxArtifacts {
			truncated = true
			break
		}
		rootDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
		entered := false
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			depth := strings.Count(filepath.Clean(path), string(os.PathSeparator)) - rootDepth
			if d.IsDir() {
				if path != root {
					if depth > 4 || shouldSkipProvenanceDir(d.Name()) {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !d.Type().IsRegular() || depth < 1 {
				return nil
			}
			if len(artifacts) >= maxArtifacts {
				truncated = true
				return fs.SkipAll
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil {
				relative = path
			}
			kind := provenanceKind(path)
			size := info.Size()
			if kind == "video" || kind == "audio" || kind == "image" {
				// Media bytes already have registered locations; keep metadata only here
				// unless the file is a small sidecar (e.g. a tiny caption/audio cue).
				if size > 2<<20 {
					return nil
				}
			}
			row := map[string]any{
				"path": path, "relative_path": relative, "root": root,
				"kind": kind, "size_bytes": size,
				"mtime": info.ModTime().UTC().Format(time.RFC3339),
			}
			if size <= 512<<10 {
				if raw, readErr := os.ReadFile(path); readErr == nil {
					row["sha256"] = hashString(string(raw))
				}
			}
			artifacts = append(artifacts, row)
			entered = true
			return nil
		})
		if entered && len(artifacts) >= maxArtifacts {
			truncated = true
		}
	}
	sort.SliceStable(artifacts, func(i, j int) bool {
		left := stringFrom(artifacts[i]["relative_path"])
		right := stringFrom(artifacts[j]["relative_path"])
		if left == right {
			return stringFrom(artifacts[i]["path"]) < stringFrom(artifacts[j]["path"])
		}
		return left < right
	})
	kinds := map[string]int{}
	for _, item := range artifacts {
		kinds[stringFrom(item["kind"])]++
	}
	note := "Metadata-only inventory of source/evidence files beside the recorded owner run and deliverable manifest; no media bytes copied."
	if len(artifacts) == 0 {
		note = "No readable source/evidence directory was found beside the recorded owner path or manifest; provenance is limited to the stored metadata and manifest."
	}
	return map[string]any{
		"roots": roots, "artifact_count": len(artifacts), "kinds": kinds,
		"artifacts": artifacts, "truncated": truncated, "note": note,
	}
}

func (s *Service) readManifest(path string) map[string]any {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			trimmed = filepath.Join(home, trimmed[2:])
		}
	}
	info, err := os.Stat(trimmed)
	if err != nil || info.IsDir() || info.Size() > 2<<20 {
		return nil
	}
	raw, err := os.ReadFile(trimmed)
	if err != nil {
		return nil
	}
	decoded := decodeJSONText(string(raw))
	manifest := mapFrom(decoded)
	if len(manifest) == 0 {
		return nil
	}
	return map[string]any{
		"path": trimmed, "sha256": hashString(string(raw)), "bytes": len(raw), "manifest": manifest,
	}
}

// BuildSnapshot builds a deterministic production snapshot for one exact version.
func (s *Service) BuildSnapshot(ctx context.Context, versionID string) (map[string]any, bool, error) {
	version, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		return nil, false, err
	}
	work := s.workMeta(ctx, version.WorkID)
	production, err := s.findProductionForVersion(ctx, version)
	if err != nil {
		return nil, false, err
	}
	unknowns := []string{}
	if version.Sha256 == "" {
		unknowns = append(unknowns, "version.sha256: checksum not recorded")
	}
	if len(version.Reviews) == 0 {
		unknowns = append(unknowns, "reviews: no operator review recorded for this exact version")
	}

	var formatRecord map[string]any
	var productionSummary map[string]any
	styleCard := map[string]any{}
	guidance := normalizeGuidance(nil, styleCard, s.cfg)
	plan := map[string]any{}
	brief := map[string]any{}
	stages := []any{}
	floorReports := []floorReportSummary{}
	variants := []any{}
	setCard := map[string]any{}
	selectedDirection := map[string]any{}

	formatKey := stringFrom(work["format_key"])
	if production != nil {
		formatKey = production.FormatKey
		styleCard = production.StyleCard
		plan = production.Plan
		brief = production.Brief
		rawGuidance := production.Guidance
		if len(rawGuidance) == 0 {
			if fromPlan := mapFrom(plan["guidance"]); len(fromPlan) > 0 {
				rawGuidance = fromPlan
			}
		}
		if len(rawGuidance) == 0 {
			if fromBrief := mapFrom(brief["guidance"]); len(fromBrief) > 0 {
				rawGuidance = fromBrief
			}
		}
		guidance = normalizeGuidance(rawGuidance, styleCard, s.cfg)
		if !boolValue(guidance["recorded"]) {
			unknowns = append(unknowns, "guidance: posture and skills were not recorded explicitly for this historical production")
		}
		if stringFrom(guidance["posture"]) != "unrecorded" {
			if _, ok := s.cfg.Postures[stringFrom(guidance["posture"])]; !ok {
				unknowns = append(unknowns, "guidance.posture: value is not defined in the current quality config")
			}
		}
		if len(styleCard) == 0 {
			unknowns = append(unknowns, "style_card: no style card recorded")
		}
		setCard = setVsSeeded(production, styleCard, plan)
		selectedDirection = mapFrom(setCard["selected_direction"])
		for _, stage := range production.Stages {
			stages = append(stages, stageSummary(stage))
			collectFloorReports(stage.Artifact, "artifact", &floorReports)
		}
		if len(production.Stages) == 0 {
			unknowns = append(unknowns, "production.stages: no stage artifacts recorded")
		}
		for _, variant := range production.Variants {
			variants = append(variants, map[string]any{
				"id": variant.ID, "axis": variant.Axis, "value": variant.Value, "status": variant.Status,
				"notes": variant.Notes, "outcome": variant.Outcome, "created_at": variant.CreatedAt, "updated_at": variant.UpdatedAt,
			})
		}
		productionSummary = map[string]any{
			"id": production.ID, "title": production.Title, "status": production.Status, "stage": production.Stage,
			"campaign": production.Campaign, "product": production.Product, "category": production.Category,
			"lane": production.Lane, "format_key": production.FormatKey, "ad_format": production.AdFormat,
			"hook_archetype": production.HookArchetype, "objective": production.Objective, "audience": production.Audience,
			"offer": production.Offer, "success_metric": production.SuccessMetric, "seed": production.Seed,
			"posture": production.Posture, "guidance": guidance, "brief": brief, "plan": plan,
			"style_card": styleCard, "set_vs_seeded": setCard, "selected_direction": selectedDirection,
			"stages": stages, "floor_reports": floorReports, "variants": variants,
			"references": map[string]any{
				"brief_sha256": canonicalDigest(brief), "plan_sha256": canonicalDigest(plan),
				"style_card_sha256": canonicalDigest(styleCard), "guidance_sha256": canonicalDigest(guidance),
			},
			"created_at": production.CreatedAt, "updated_at": production.UpdatedAt,
		}
	} else {
		unknowns = append(unknowns, "production: no linked production/plan recorded for this exact version")
		unknowns = append(unknowns, "guidance: no production guidance block recorded")
		if formatKey != "" {
			if format, err := s.store.GetFormat(ctx, formatKey); err == nil {
				formatRecord = map[string]any{
					"key": format.Key, "name": format.Name, "category": format.Category, "status": format.Status,
					"source_path": format.SourcePath, "record": format.Record,
				}
			}
		}
	}
	if production != nil && formatKey != "" {
		if format, err := s.store.GetFormat(ctx, formatKey); err == nil {
			formatRecord = map[string]any{
				"key": format.Key, "name": format.Name, "category": format.Category, "status": format.Status,
				"source_path": format.SourcePath, "record": format.Record,
			}
		} else {
			unknowns = append(unknowns, "format: format record not synced or not found")
		}
	}
	if len(floorReports) == 0 {
		unknowns = append(unknowns, "evidence.floor_reports: no automated floor reports found in stage artifacts")
	}

	mediaRows := []any{}
	locationRows := []any{}
	for _, media := range version.Media {
		locations := []any{}
		for _, loc := range media.Locations {
			row := map[string]any{
				"id": loc.ID, "uri": loc.URI, "scheme": loc.Scheme, "managed": loc.Managed,
				"available": loc.Available, "verified_checksum": loc.VerifiedChecksum,
				"verified_size_bytes": loc.VerifiedSizeBytes, "verified_at": loc.VerifiedAt,
				"rights": loc.Rights, "retention": loc.Retention, "promotion_status": loc.PromotionStatus,
				"label": loc.Label,
			}
			locations = append(locations, row)
			locationRows = append(locationRows, map[string]any{
				"media_id": media.ID, "media_role": media.Role, "scheme": loc.Scheme, "managed": loc.Managed,
				"available": loc.Available, "rights": loc.Rights, "retention": loc.Retention,
				"promotion_status": loc.PromotionStatus, "verified_checksum": loc.VerifiedChecksum,
			})
		}
		mediaRows = append(mediaRows, map[string]any{
			"id": media.ID, "role": media.Role, "mime_type": media.MimeType, "container": media.Container,
			"duration_seconds": media.DurationSeconds, "width": media.Width, "height": media.Height,
			"fps": media.FPS, "video_codec": media.VideoCodec, "audio_codec": media.AudioCodec,
			"has_audio": media.HasAudio, "size_bytes": media.SizeBytes, "sha256": media.Sha256,
			"metadata": decodeJSONText(media.MetadataJSON), "locations": locations,
		})
	}
	reviews := []any{}
	for _, review := range version.Reviews {
		reviews = append(reviews, map[string]any{
			"id": review.ID, "reviewer": review.Reviewer, "rating": review.Rating, "scale": review.Scale,
			"decision": review.Decision, "feedback": review.Feedback, "source": review.Source,
			"reviewed_at": review.ReviewedAt, "created_at": review.CreatedAt,
		})
	}
	ratings := []map[string]any{}
	auditPassed := true
	failedRules := []string{}
	warnRules := []string{}
	totalChecks := 0
	for _, report := range floorReports {
		totalChecks += report.Total
		if !report.Passed {
			auditPassed = false
			failedRules = append(failedRules, report.FailedRules...)
		}
		warnRules = append(warnRules, report.WarnRules...)
	}
	if len(floorReports) == 0 {
		auditPassed = false
	}
	for _, review := range version.Reviews {
		if review.Rating != nil {
			ratings = append(ratings, map[string]any{
				"rating": *review.Rating, "scale": review.Scale, "decision": review.Decision,
				"reviewer": review.Reviewer, "reviewed_at": review.ReviewedAt,
			})
		}
	}

	features := map[string]any{
		"format_key": formatKey,
		"category":   stringFrom(work["category"]),
		"lane":       stringFrom(work["lane"]),
		"campaign":   stringFrom(work["campaign"]),
		"scope":      stringFrom(work["scope"]),
	}
	for task, model := range version.Models {
		features["models"] = append(stringsFromAny(features["models"]), task+"="+model)
	}
	if len(version.Models) > 0 {
		models := stringsFromAny(features["models"])
		sort.Strings(models)
		features["models"] = models
	}
	if production != nil {
		features["category"] = firstNonEmpty(stringFrom(production.Category), stringFrom(work["category"]))
		features["lane"] = firstNonEmpty(stringFrom(production.Lane), stringFrom(work["lane"]))
		features["campaign"] = firstNonEmpty(stringFrom(production.Campaign), stringFrom(work["campaign"]))
		features["ad_format"] = production.AdFormat
		features["hook_archetype"] = production.HookArchetype
		features["posture"] = stringFrom(guidance["posture"])
		features["skills"] = featureSkills(guidance)
		features["style_key"] = stringFrom(styleCard["style_key"])
		features["approach"] = firstNonEmpty(stringFrom(styleCard["approach"]), stringFrom(plan["approach"]))
		features["channel"] = stringFrom(styleCard["channel"])
		features["aspect_ratio"] = stringFrom(styleCard["aspect_ratio"])
		features["aesthetic"] = stringFrom(styleCard["primary_aesthetic"])
		features["secondary_aesthetic"] = stringFrom(styleCard["secondary_aesthetic"])
		features["technologies"] = stringsFromAny(styleCard["technologies"])
		dims := styleDimensionIDs(styleCard)
		for _, key := range []string{"story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette", "code_style"} {
			if value := dims[key]; value != "" {
				features[key] = value
			}
		}
		// Voice provider and music provenance are captured from stage assets when present.
		for _, stage := range production.Stages {
			if stage.Stage != "assets" {
				continue
			}
			assets := mapFrom(stage.Artifact["assets"])
			for _, raw := range listFrom(assets["voice"]) {
				if provider := stringFrom(mapFrom(raw)["provider"]); provider != "" {
					features["voice_provider"] = provider
					break
				}
			}
		}
	}
	if features["format_key"] == "" {
		delete(features, "format_key")
	}
	if features["format_key"] != "" && features["category"] == "" {
		if formatRecord != nil {
			features["category"] = stringFrom(formatRecord["category"])
		}
	}
	if features["duration_band"] == "" {
		if band := durationBand(version.DurationSeconds); band != "" {
			features["duration_band"] = band
		}
	}
	features["work_id"] = version.WorkID
	features["version_role"] = version.Role
	entities := []string{
		"work:" + version.WorkID,
	}
	for _, pair := range []struct {
		prefix string
		value  string
	}{
		{"format", formatKey},
		{"category", stringFrom(features["category"])},
		{"lane", stringFrom(features["lane"])},
		{"campaign", stringFrom(features["campaign"])},
		{"aesthetic", stringFrom(features["aesthetic"])},
		{"code_style", stringFrom(features["code_style"])},
		{"hook", stringFrom(features["hook_archetype"])},
		{"approach", stringFrom(features["approach"])},
		{"story_device", stringFrom(features["story_device"])},
		{"motion_language", stringFrom(features["motion_language"])},
		{"type_treatment", stringFrom(features["type_treatment"])},
		{"palette_system", stringFrom(features["palette_system"])},
		{"sound_palette", stringFrom(features["sound_palette"])},
		{"ad_format", stringFrom(features["ad_format"])},
		{"channel", stringFrom(features["channel"])},
		{"style", stringFrom(features["style_key"])},
	} {
		if strings.TrimSpace(pair.value) != "" {
			entities = append(entities, pair.prefix+":"+pair.value)
		}
	}
	features["shared_entities"] = uniqueStrings(entities)

	provenance := s.collectProvenance(version.Owner, version.ManifestPath)
	if count, ok := provenance["artifact_count"].(int); ok && count == 0 {
		unknowns = append(unknowns, "provenance: no source/evidence artifacts discovered beside the registered owner path or manifest")
	}

	snapshot := map[string]any{
		"schema_version": snapshotSchema,
		"version": map[string]any{
			"id": version.ID, "work_id": version.WorkID, "title": work["title"], "work_title": work["title"],
			"version_label": version.VersionLabel, "role": version.Role, "kind": version.Kind,
			"models": version.Models, "status": version.Status, "origin": version.Origin, "owner": version.Owner,
			"deliverable_id": version.DeliverableID, "manifest_path": version.ManifestPath,
			"summary": version.Summary, "scope": work["scope"], "category": work["category"],
			"lane": work["lane"], "format_key": firstNonEmpty(formatKey, stringFrom(work["format_key"])),
			"campaign": work["campaign"], "duration_seconds": version.DurationSeconds,
			"width": version.Width, "height": version.Height, "fps": version.FPS,
			"video_codec": version.VideoCodec, "audio_codec": version.AudioCodec,
			"has_audio": version.HasAudio, "size_bytes": version.SizeBytes, "sha256": version.Sha256,
			"mtime": version.Mtime, "aliases": version.Aliases,
			"created_at": version.CreatedAt, "updated_at": version.UpdatedAt,
		},
		"work":       work,
		"production": productionSummary,
		"brief": map[string]any{
			"production_brief": brief,
			"title":            firstNonEmpty(stringFrom(work["title"]), stringFrom(version.VersionLabel)),
			"summary":          firstNonEmpty(stringFrom(work["summary"]), stringFrom(version.Summary)),
			"objective":        mapValue(productionSummary, "objective"),
			"audience":         mapValue(productionSummary, "audience"),
			"offer":            mapValue(productionSummary, "offer"),
			"success_metric":   mapValue(productionSummary, "success_metric"),
		},
		"recipe": map[string]any{
			"format":             formatRecord,
			"style_card":         styleCardBrief(styleCard),
			"style_dimensions":   styleDimensionIDs(styleCard),
			"set_vs_seeded":      setCard,
			"selected_direction": selectedDirection,
			"guidance":           guidance,
			"posture":            stringFrom(guidance["posture"]),
			"skills":             guidance["skills"],
			"deviations":         guidance["deviations"],
			"capabilities":       capabilitySummary(plan, brief),
			"brief_sha256":       canonicalDigest(brief),
			"plan_sha256":        canonicalDigest(plan),
			"style_card_sha256":  canonicalDigest(styleCard),
			"guidance_sha256":    canonicalDigest(guidance),
		},
		"execution": map[string]any{
			"version_created_at":    version.CreatedAt,
			"version_updated_at":    version.UpdatedAt,
			"file_mtime":            version.Mtime,
			"production_created_at": mapValue(productionSummary, "created_at"),
			"production_updated_at": mapValue(productionSummary, "updated_at"),
			"stage_updated_at":      stageUpdateMap(production),
			"review_dates":          reviewDates(version.Reviews),
			"generation_dates":      generationDates(version, production),
		},
		"evidence": map[string]any{
			"media":     mediaRows,
			"locations": locationRows,
			"reviews":   reviews,
			"ratings":   ratings,
			"deliverable": map[string]any{
				"id": version.DeliverableID, "manifest_path": version.ManifestPath,
				"manifest": s.readManifest(version.ManifestPath),
			},
			"floor_reports": floorReports,
			"provenance":    provenance,
			"audit": map[string]any{
				"passed":          auditPassed && len(floorReports) > 0,
				"report_count":    len(floorReports),
				"rule_count":      totalChecks,
				"failed_rules":    uniqueStrings(failedRules),
				"warned_rules":    uniqueStrings(warnRules),
				"last_updated_at": lastStageUpdate(production),
			},
			"rights": map[string]any{
				"rights":          rightsSummary(locationRows),
				"external_assets": false,
			},
		},
		"features": features,
		"unknowns": unknowns,
	}
	content := canonicalDigest(snapshot)
	snapshot["content_sha256"] = content
	snapshot["snapshot_id"] = content
	snapshot["generated_at"] = isoNow()
	changed, err := s.putSnapshot(ctx, version, work, production, snapshot)
	if err != nil {
		return nil, false, err
	}
	return snapshot, changed, nil
}

func boolValue(value any) bool {
	if b, ok := value.(bool); ok {
		return b
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func mapValue(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func capabilitySummary(plan, brief map[string]any) any {
	for _, source := range []map[string]any{plan, brief} {
		if source == nil {
			continue
		}
		for _, key := range []string{"capabilities", "capability_plan", "selected_capabilities"} {
			if value, ok := source[key]; ok && value != nil {
				return value
			}
		}
	}
	return nil
}

func featureSkills(guidance map[string]any) []string {
	out := []string{}
	for _, raw := range listFrom(guidance["skills"]) {
		row := mapFrom(raw)
		id := stringFrom(row["id"])
		if id == "" {
			continue
		}
		source := stringFrom(row["source"])
		if source == "" {
			source = "recorded"
		}
		if source == "recorded" {
			out = append(out, id)
		} else {
			out = append(out, id+"@"+source)
		}
	}
	for _, raw := range listFrom(guidance["inferred_skills"]) {
		row := mapFrom(raw)
		id := stringFrom(row["id"])
		if id == "" {
			continue
		}
		source := stringFrom(row["source"])
		if source == "" {
			source = "inferred"
		}
		out = append(out, id+"@"+source)
	}
	return uniqueStrings(out)
}

func stageUpdateMap(production *store.Production) map[string]any {
	if production == nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for _, stage := range production.Stages {
		out[stage.Stage] = stage.UpdatedAt
	}
	return out
}

func reviewDates(reviews []store.Review) []string {
	out := []string{}
	for _, review := range reviews {
		if review.ReviewedAt != "" {
			out = append(out, review.ReviewedAt)
		}
	}
	return uniqueStrings(out)
}

func generationDates(version store.Version, production *store.Production) []string {
	dates := []string{}
	if version.CreatedAt != "" {
		dates = append(dates, version.CreatedAt)
	}
	if version.Mtime != "" {
		dates = append(dates, version.Mtime)
	}
	if production != nil {
		if production.CreatedAt != "" {
			dates = append(dates, production.CreatedAt)
		}
		for _, stage := range production.Stages {
			if stage.UpdatedAt != "" {
				dates = append(dates, stage.UpdatedAt)
			}
		}
	}
	return uniqueStrings(dates)
}

func lastStageUpdate(production *store.Production) string {
	if production == nil {
		return ""
	}
	latest := ""
	for _, stage := range production.Stages {
		if stage.UpdatedAt > latest {
			latest = stage.UpdatedAt
		}
	}
	return latest
}

func rightsSummary(locations []any) []string {
	out := []string{}
	for _, raw := range locations {
		row := mapFrom(raw)
		if value := stringFrom(row["rights"]); value != "" {
			out = append(out, value)
		}
	}
	return uniqueStrings(out)
}

func (s *Service) putSnapshot(ctx context.Context, version store.Version, work map[string]any, production *store.Production, snapshot map[string]any) (bool, error) {
	snapshotID := stringFrom(snapshot["snapshot_id"])
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return false, err
	}
	productionID := ""
	if production != nil {
		productionID = production.ID
	}
	now := isoNow()
	var existingID string
	err = s.store.DB().QueryRowContext(ctx, `SELECT snapshot_id FROM production_snapshots WHERE version_id=?`, version.ID).Scan(&existingID)
	changed := true
	if err == nil {
		changed = existingID != snapshotID
		_, err = s.store.DB().ExecContext(ctx, `UPDATE production_snapshots SET work_id=?, production_id=?, snapshot_id=?, schema_version=?, snapshot_json=?, updated_at=? WHERE version_id=?`,
			version.WorkID, productionID, snapshotID, snapshotSchema, string(raw), now, version.ID)
	} else if errors.Is(err, sql.ErrNoRows) {
		_, err = s.store.DB().ExecContext(ctx, `INSERT INTO production_snapshots(version_id,work_id,production_id,snapshot_id,schema_version,snapshot_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
			version.ID, version.WorkID, productionID, snapshotID, snapshotSchema, string(raw), now, now)
	}
	if err != nil {
		return false, err
	}
	_ = work
	return changed, nil
}

func (s *Service) storedSnapshot(ctx context.Context, versionID string) (map[string]any, error) {
	var raw string
	err := s.store.DB().QueryRowContext(ctx, `SELECT snapshot_json FROM production_snapshots WHERE version_id=?`, versionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	decoded := mapFrom(decodeJSONText(raw))
	if len(decoded) == 0 {
		return nil, fmt.Errorf("stored snapshot for %s is unreadable", versionID)
	}
	return decoded, nil
}

// GetSnapshot returns the stored snapshot or lazily captures one when missing.
func (s *Service) GetSnapshot(ctx context.Context, versionID string) (map[string]any, error) {
	snapshot, err := s.storedSnapshot(ctx, versionID)
	if err != nil {
		return nil, err
	}
	if snapshot != nil {
		return snapshot, nil
	}
	built, _, err := s.BuildSnapshot(ctx, versionID)
	if err != nil {
		return nil, err
	}
	return built, nil
}

// RefreshSnapshot rebuilds the exact version's snapshot regardless of whether one exists.
func (s *Service) RefreshSnapshot(ctx context.Context, versionID string) (map[string]any, bool, error) {
	return s.BuildSnapshot(ctx, versionID)
}

func snapshotSummary(snapshot map[string]any) map[string]any {
	version := mapFrom(snapshot["version"])
	production := mapFrom(snapshot["production"])
	recipe := mapFrom(snapshot["recipe"])
	guidance := mapFrom(recipe["guidance"])
	evidence := mapFrom(snapshot["evidence"])
	audit := mapFrom(evidence["audit"])
	features := mapFrom(snapshot["features"])
	return map[string]any{
		"snapshot_id":       snapshot["snapshot_id"],
		"version_id":        version["id"],
		"work_id":           version["work_id"],
		"production_id":     mapValue(production, "id"),
		"title":             firstNonEmpty(stringFrom(version["title"]), stringFrom(version["work_title"])),
		"version_label":     version["version_label"],
		"role":              version["role"],
		"status":            version["status"],
		"scope":             version["scope"],
		"format_key":        version["format_key"],
		"style_key":         features["style_key"],
		"posture":           guidance["posture"],
		"production_stage":  mapValue(production, "stage"),
		"production_status": mapValue(production, "status"),
		"audit_passed":      audit["passed"],
		"report_count":      audit["report_count"],
		"failed_rules":      audit["failed_rules"],
		"unknown_count":     len(listFrom(snapshot["unknowns"])),
		"unknowns":          snapshot["unknowns"],
		"sha256":            version["sha256"],
		"duration_seconds":  version["duration_seconds"],
		"updated_at":        evidence["last_updated_at"],
	}
}

func (s *Service) ListSnapshots(ctx context.Context, scope string, refresh bool) ([]map[string]any, error) {
	if refresh {
		if _, err := s.SyncSnapshots(ctx, scope, ""); err != nil {
			return nil, err
		}
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT snapshot_json FROM production_snapshots ORDER BY updated_at DESC, version_id`)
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
		snapshot := mapFrom(decodeJSONText(raw))
		if len(snapshot) == 0 {
			continue
		}
		if scope != "" && stringFrom(mapFrom(snapshot["version"])["scope"]) != scope {
			continue
		}
		out = append(out, snapshotSummary(snapshot))
	}
	return out, rows.Err()
}

func (s *Service) recordSnapshot(ctx context.Context, snapshot map[string]any) bool {
	existing, err := s.storedSnapshot(ctx, stringFrom(mapFrom(snapshot["version"])["id"]))
	if err != nil || existing == nil {
		return true
	}
	return stringFrom(existing["snapshot_id"]) != stringFrom(snapshot["snapshot_id"])
}

// SyncSnapshots rebuilds snapshots for every matching version.
func (s *Service) SyncSnapshots(ctx context.Context, scope, versionID string) (map[string]any, error) {
	query := `SELECT v.id FROM versions v JOIN works w ON w.id=v.work_id`
	args := []any{}
	where := []string{}
	if versionID != "" {
		where = append(where, "v.id = ?")
		args = append(args, versionID)
	}
	if scope != "" {
		where = append(where, "w.scope = ?")
		args = append(args, scope)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY v.id"
	rows, err := s.store.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	changed := 0
	summaries := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		snapshot, didChange, err := s.BuildSnapshot(ctx, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if didChange {
			changed++
		}
		summaries = append(summaries, snapshotSummary(snapshot))
	}
	return map[string]any{
		"schema_version": 1,
		"scope":          scope,
		"count":          len(summaries),
		"changed":        changed,
		"snapshots":      summaries,
	}, nil
}
