package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// underRoot reports whether path sits inside base, comparing cleaned absolute
// paths so a sibling directory sharing a name prefix cannot match.
func underRoot(base, path string) bool {
	absBase, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(absBase, absPath)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// SetDeclarationsRoot names the root a rootless Reindex should rescan.
func (s *Service) SetDeclarationsRoot(root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.declarationsRoot = strings.TrimSpace(root)
}

func (s *Service) defaultDeclarationsRoot() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.declarationsRoot
}

// Reindex rescans one consumer's declaration directory. A scan is authoritative
// only over the subtree it walked: it may unregister a declaration it can prove
// is gone from that subtree, and it must leave every other consumer's records
// alone. Both halves of that were wrong before — an absent root scanned nothing
// and then unregistered every declaration in the database.
func (s *Service) Reindex(ctx context.Context, root string) ([]Declaration, error) {
	base, err := s.declarationDirectory(root)
	if err != nil {
		return nil, err
	}
	scan := declarationScan{keys: map[string]string{}, seenPaths: map[string]bool{}}
	err = filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".json" || strings.HasSuffix(entry.Name(), ".schema.json") {
			return nil
		}
		scan.seenPaths[path] = true
		return s.indexDeclaration(ctx, &scan, readDeclaration(path))
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return scan.found, err
	}
	return s.unregisterMissing(ctx, base, scan.seenPaths, scan.found)
}

type declarationScan struct {
	found     []Declaration
	keys      map[string]string
	seenPaths map[string]bool
}

func readDeclaration(path string) Declaration {
	raw, readErr := os.ReadFile(path)
	d := Declaration{Path: path, Status: "invalid"}
	if readErr != nil {
		d.Error = readErr.Error()
		return d
	}
	d.ContentHash = hash(raw)
	var envelope struct {
		SchemaVersion string          `json:"schema_version"`
		Kind          string          `json:"kind"`
		Key           string          `json:"key"`
		CreatedBy     string          `json:"created_by"`
		Record        json.RawMessage `json:"record"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		d.Error = err.Error()
	} else if envelope.SchemaVersion == "" || envelope.Kind == "" || envelope.Key == "" || envelope.CreatedBy == "" {
		d.Error = "schema_version, kind, key, and created_by are required"
	} else if strings.HasPrefix(envelope.Key, "local/") || envelope.CreatedBy == "local" {
		d.Error = "local/ namespace is reserved for operator-authored records"
	} else {
		d.SchemaVersion, d.Kind, d.Key, d.CreatedBy, d.Record = envelope.SchemaVersion, envelope.Kind, envelope.Key, envelope.CreatedBy, json.RawMessage(envelope.Record)
		d.Status = "registered"
	}
	return d
}

func (s *Service) indexDeclaration(ctx context.Context, scan *declarationScan, d Declaration) error {
	if d.Status == "registered" {
		if prior, ok := scan.keys[d.Key]; ok {
			d.Status = "collision"
			d.Error = fmt.Sprintf("declaration_key_collision: %s also claims %s", prior, d.Key)
			s.markPriorCollision(ctx, prior, d)
			for i := range scan.found {
				if scan.found[i].Path == prior {
					scan.found[i].Status = d.Status
					scan.found[i].Error = fmt.Sprintf("declaration_key_collision: %s also claims %s", d.Path, d.Key)
				}
			}
		} else {
			scan.keys[d.Key] = d.Path
			if err := s.registerDeclaration(ctx, d); err != nil {
				return err
			}
		}
	}
	scan.found = append(scan.found, d)
	return s.saveDeclaration(ctx, d)
}

func (s *Service) unregisterMissing(ctx context.Context, base string, seenPaths map[string]bool, found []Declaration) ([]Declaration, error) {
	rows, queryErr := s.db.QueryContext(ctx, `SELECT path, record_key, payload FROM prose_declarations`)
	if queryErr == nil {
		defer rows.Close()
		var stale []struct{ path, key, raw string }
		for rows.Next() {
			var path, key, raw string
			if err := rows.Scan(&path, &key, &raw); err != nil {
				return found, err
			}
			if seenPaths[path] {
				continue
			}
			// Only this scan's own subtree is in scope. Another consumer's
			// declaration is not missing merely because this scan did not look
			// at it, and OT-P0-025 has many consumers each owning their own.
			if !underRoot(base, path) {
				continue
			}
			// Confirm the absence rather than infer it. A file the walk skipped
			// for any reason is still on disk, and unregistering it would retire
			// a live record on the strength of a walk that never read it.
			if _, statErr := os.Stat(path); statErr == nil {
				continue
			}
			stale = append(stale, struct{ path, key, raw string }{path: path, key: key, raw: raw})
		}
		for _, item := range stale {
			key, raw := item.key, item.raw
			var d Declaration
			if json.Unmarshal([]byte(raw), &d) != nil {
				continue
			}
			d.Status, d.Error = "unregistered", "declaration file no longer exists"
			if err := s.saveDeclaration(ctx, d); err != nil {
				return found, err
			}
			_, _ = s.db.ExecContext(ctx, `UPDATE prose_records SET status='unregistered' WHERE record_key=? AND authority='file'`, key)
			found = append(found, d)
		}
	}
	return found, nil
}

// declaredRecordVersion makes a declaration's projection idempotent and keyed
// by the file content hash: an unchanged file keeps its existing version, and
// changed content appends the next version.
func (s *Service) declaredRecordVersion(ctx context.Context, kind, key, contentHash string) (int, bool, error) {
	var version int
	var hash, status string
	err := s.db.QueryRowContext(ctx, `SELECT version, COALESCE(content_hash,''), status FROM prose_records WHERE kind=? AND record_key=? ORDER BY version DESC LIMIT 1`, kind, key).Scan(&version, &hash, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, true, nil
	}
	if err != nil {
		return 0, false, err
	}
	if hash == contentHash && status == "active" {
		return version, false, nil
	}
	return version + 1, true, nil
}

func (s *Service) registerDeclaration(ctx context.Context, d Declaration) error {
	if d.Status != "registered" || len(d.Record) == 0 {
		return nil
	}
	switch d.Kind {
	case "style":
		var style Style
		if err := json.Unmarshal(d.Record, &style); err != nil {
			return fmt.Errorf("style declaration %s: %w", d.Path, err)
		}
		version, write, err := s.declaredRecordVersion(ctx, "style", d.Key, d.ContentHash)
		if err != nil {
			return err
		}
		if !write {
			return nil
		}
		style.Key, style.Version, style.Authority, style.SourcePath, style.ContentHash = d.Key, version, "file", d.Path, d.ContentHash
		style.Status = "active"
		return s.putRecord(ctx, "style", d.Key, style.Version, style, "file", d.Path, d.ContentHash, style.Status, false)
	case "profile":
		var profile Profile
		if err := json.Unmarshal(d.Record, &profile); err != nil {
			return fmt.Errorf("profile declaration %s: %w", d.Path, err)
		}
		version, write, err := s.declaredRecordVersion(ctx, "profile", d.Key, d.ContentHash)
		if err != nil {
			return err
		}
		if !write {
			return nil
		}
		profile.Key, profile.Version, profile.Authority, profile.SourcePath, profile.ContentHash = d.Key, version, "file", d.Path, d.ContentHash
		profile.Status = "active"
		return s.putRecord(ctx, "profile", d.Key, profile.Version, profile, "file", d.Path, d.ContentHash, profile.Status, false)
	case "axis_space":
		// Axis spaces are a P1 record shape. Preserve the declaration and its
		// hash now so registration is forward-compatible without pretending
		// the P1 sampler has shipped.
		return nil
	default:
		return fmt.Errorf("unsupported declaration kind %q", d.Kind)
	}
}

func (s *Service) ValidateDeclarations(ctx context.Context, root string) ([]Declaration, error) {
	return s.Reindex(ctx, root)
}

func (s *Service) declarationDirectory(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		// An omitted root means "this scenario's own declarations", which is what
		// a caller asking for a plain rescan wants. It never means "everything",
		// because a scan with no subtree can prove nothing missing.
		root = s.defaultDeclarationsRoot()
	}
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: no root was given and no default is configured", ErrDeclarationRootMissing)
	}
	base := filepath.Join(root, ".vrooli", "prose-studio")
	if info, err := os.Stat(base); err != nil || !info.IsDir() {
		// A root that does not resolve is an operator or caller error. Reporting
		// it beats scanning zero files and calling every absent file deleted.
		return "", fmt.Errorf("%w: %s", ErrDeclarationRootMissing, base)
	}
	return base, nil
}

func (s *Service) markPriorCollision(ctx context.Context, prior string, d Declaration) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT payload FROM prose_declarations WHERE path=?`, prior).Scan(&raw); err != nil {
		return
	}
	var previous Declaration
	if json.Unmarshal([]byte(raw), &previous) != nil {
		return
	}
	previous.Status = "collision"
	previous.Error = fmt.Sprintf("declaration_key_collision: %s also claims %s", d.Path, d.Key)
	_ = s.saveDeclaration(ctx, previous)
}
