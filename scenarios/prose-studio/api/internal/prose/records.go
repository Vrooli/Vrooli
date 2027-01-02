package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func (s *Service) ensureWritable(ctx context.Context, kind, key string) error {
	var path string
	err := s.db.QueryRowContext(ctx, `SELECT source_path FROM prose_records WHERE kind=? AND record_key=? AND authority='file' ORDER BY version DESC LIMIT 1`, kind, key).Scan(&path)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrProfileDeclared, path)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Service) nextVersion(ctx context.Context, kind, key string) int {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM prose_records WHERE kind=? AND record_key=?`, kind, key).Scan(&n)
	return n + 1
}

func (s *Service) checkStyleCycle(ctx context.Context, key, parent string) error {
	seen := map[string]bool{key: true}
	for parent != "" {
		if seen[parent] {
			return fmt.Errorf("style extends cycle: %s -> %s", key, parent)
		}
		seen[parent] = true
		p, err := s.latestStyle(ctx, parent)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("parent style %q not found", parent)
			}
			return err
		}
		parent = p.Parent
	}
	return nil
}

func (s *Service) latestStyle(ctx context.Context, key string) (Style, error) {
	var out Style
	err := s.latest(ctx, "style", key, &out)
	return out, err
}

func (s *Service) latestProfile(ctx context.Context, key string) (Profile, error) {
	var out Profile
	err := s.latest(ctx, "profile", key, &out)
	return out, err
}

func (s *Service) latest(ctx context.Context, kind, key string, out any) error {
	var payload string
	err := s.db.QueryRowContext(ctx, `SELECT payload FROM prose_records WHERE kind=? AND record_key=? ORDER BY version DESC LIMIT 1`, kind, key).Scan(&payload)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(payload), out)
}

func (s *Service) resolveStyle(ctx context.Context, key string, seen map[string]bool) (Style, error) {
	if seen[key] {
		return Style{}, fmt.Errorf("%w: %s", ErrStyleResolutionConflict, key)
	}
	seen[key] = true
	current, err := s.latestStyle(ctx, key)
	if err != nil {
		return Style{}, err
	}
	if current.Parent == "" {
		return current, nil
	}
	parent, err := s.resolveStyle(ctx, current.Parent, seen)
	if err != nil {
		return Style{}, err
	}
	return inheritStyle(parent, current)
}

func inheritStyle(parent, current Style) (Style, error) {
	merged := parent
	merged.Key = current.Key
	merged.Version = current.Version
	merged.Parent = current.Parent
	merged.Exemplars = append(append([]string{}, parent.Exemplars...), current.Exemplars...)
	merged.Directives = append(append([]string{}, parent.Directives...), current.Directives...)
	merged.AntiPatterns = append(append([]string{}, parent.AntiPatterns...), current.AntiPatterns...)
	merged.Lexicon = append(append([]string{}, parent.Lexicon...), current.Lexicon...)
	if err := merged.mergeTargets(parent, current); err != nil {
		return Style{}, err
	}
	for k, v := range current.AxisDefaults {
		if merged.AxisDefaults == nil {
			merged.AxisDefaults = map[string]string{}
		}
		merged.AxisDefaults[k] = v
	}
	return merged, nil
}

func (merged *Style) mergeTargets(parent, current Style) error {
	merged.Targets = map[string]float64{}
	for k, v := range parent.Targets {
		merged.Targets[k] = v
	}
	for k, v := range current.Targets {
		if old, ok := merged.Targets[k]; ok && old != v {
			return fmt.Errorf("%w: versions %s@%d and %s@%d target %s has empty intersection", ErrStyleResolutionConflict, parent.Key, parent.Version, current.Key, current.Version, k)
		}
		merged.Targets[k] = v
	}
	merged.TargetDirections = map[string]string{}
	for k, v := range parent.TargetDirections {
		merged.TargetDirections[k] = v
	}
	for k, v := range current.TargetDirections {
		if old, ok := merged.TargetDirections[k]; ok && old != v {
			return fmt.Errorf("%w: versions %s@%d and %s@%d target %s has conflicting comparators %q and %q", ErrStyleResolutionConflict, parent.Key, parent.Version, current.Key, current.Version, k, old, v)
		}
		merged.TargetDirections[k] = v
	}
	return nil
}

// validateStaticFeasibility refuses a profile whose worst-case section cannot
// fit the resolved model's declared context window.
//
// The window is undeclared today, and an undeclared window can refuse nothing:
// there is no ceiling to exceed. This previously compared against a literal
// 32768, which made the check report a verdict it had not earned — the worst
// outcome available, because a profile that "passed" was never measured. The
// refusal path stays live and takes effect the moment a real window arrives.
func (s *Service) validateStaticFeasibility(p Profile) error {
	if p.ContextPolicy.DeclaredContextCeiling <= 0 {
		return nil
	}
	worst := p.ContextPolicy.FullTextTokenBudget + p.ContextPolicy.SummarizeBeyond + p.Budget.MaxOutputTokens
	if worst > p.ContextPolicy.DeclaredContextCeiling {
		return fmt.Errorf("%w: profile worst-case requires %d tokens, profile ceiling is %d", ErrContextInfeasible, worst, p.ContextPolicy.DeclaredContextCeiling)
	}
	return nil
}

func (s *Service) putRecord(ctx context.Context, kind, key string, version int, value any, authority, path, hash, status string, frozen bool) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prose_records(kind,record_key,version,payload,authority,source_path,content_hash,status,frozen,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, kind, key, version, string(raw), authority, path, hash, status, boolInt(frozen), s.now().UTC().Format(time.RFC3339Nano))
	return err
}

func (s *Service) saveJSON(ctx context.Context, table, id string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO "+table+"(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", id, string(raw))
	return err
}

func (s *Service) saveSection(ctx context.Context, section Section) error {
	raw, err := json.Marshal(section)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prose_sections(id,document_id,payload) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET document_id=excluded.document_id,payload=excluded.payload`, section.ID, section.DocumentID, string(raw))
	return err
}

func (s *Service) loadJSON(ctx context.Context, table, id string, out any) error {
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT payload FROM "+table+" WHERE id=?", id).Scan(&raw); err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}

func (s *Service) saveDeclaration(ctx context.Context, d Declaration) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prose_declarations(path,record_key,payload) VALUES(?,?,?) ON CONFLICT(path) DO UPDATE SET record_key=excluded.record_key,payload=excluded.payload`, d.Path, d.Key, string(raw))
	return err
}
