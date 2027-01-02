package store

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SkillRetirement records the evidence and custody needed to remove a skill
// from discovery without destroying its authored content or version history.
// The caller is responsible for establishing that the skill has no live,
// external, or retained callers before invoking Retire.
type SkillRetirement struct {
	Action    string   `json:"action"`
	SkillID   string   `json:"skillId"`
	Pack      string   `json:"pack"`
	RetiredAt string   `json:"retiredAt"`
	RetiredBy string   `json:"retiredBy"`
	Reason    string   `json:"reason"`
	Evidence  []string `json:"evidence"`
	Revision  int      `json:"revision"`
}

var errInvalidSkillRetirement = errors.New("skill retirement requires actor, reason, and evidence references")

// Retire removes an eligible authored skill from active packs while preserving
// its complete directory under skills/retired. Only the separate retirement
// record is added; existing source, versions, and history are left intact.
// Caller analysis is an owner workflow responsibility and must be reflected in
// the supplied evidence references.
func (s *FileSkillStore) Retire(ctx context.Context, id, actor, reason string, evidence []string) (*SkillRetirement, error) {
	original := s
	var err error
	s, err = s.forContext(ctx)
	if err != nil {
		return nil, err
	}
	actor, reason = strings.TrimSpace(actor), strings.TrimSpace(reason)
	cleanEvidence := make([]string, 0, len(evidence))
	for _, ref := range evidence {
		if ref = strings.TrimSpace(ref); ref != "" {
			cleanEvidence = append(cleanEvidence, ref)
		}
	}
	if actor == "" || reason == "" || len(cleanEvidence) == 0 {
		return nil, errInvalidSkillRetirement
	}
	skill, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if skill.SourceDir != "" {
		return nil, fmt.Errorf("cannot retire scenario-owned skill %s; retire it at %s", id, skill.SourceDir)
	}
	if skill.Origin != nil && skill.Origin.Kind == OriginImported {
		return nil, fmt.Errorf("cannot retire imported skill %s through authored-skill lifecycle", id)
	}
	if skill.Pack != "core" && skill.Pack != "local" {
		return nil, fmt.Errorf("cannot retire skill %s from pack %s", id, skill.Pack)
	}
	source := filepath.Join(s.packsDir(), skill.Pack, id)
	destination := filepath.Join(s.skillsDir(), "retired", skill.Pack, id)
	if _, err := os.Stat(destination); err == nil {
		return nil, fmt.Errorf("retired skill destination already exists: %s", id)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("checking retired destination: %w", err)
	}
	record := &SkillRetirement{
		SkillID: id, Pack: skill.Pack, RetiredAt: time.Now().UTC().Format(time.RFC3339),
		RetiredBy: actor, Reason: reason, Evidence: cleanEvidence, Revision: skill.Revision,
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return nil, fmt.Errorf("creating retirement custody: %w", err)
	}
	// Record intent before the move, then completion after it. If the move fails,
	// the active directory remains retryable; if completion recording fails, the
	// retired directory carries enough intent for Restore to reconcile it.
	intent := *record
	intent.Action = "retire_requested"
	if err := s.recordLifecycle(filepath.Join(source, "lifecycle.jsonl"), &intent); err != nil {
		return nil, fmt.Errorf("writing retirement request: %w", err)
	}
	if err := s.moveDirectory(source, destination); err != nil {
		return nil, fmt.Errorf("moving skill into retirement custody: %w", err)
	}
	record.Action = "retired"
	if err := s.recordLifecycle(filepath.Join(destination, "lifecycle.jsonl"), record); err != nil {
		return nil, fmt.Errorf("recording completed retirement: %w", err)
	}
	original.roots.RecordWrite(ctx)
	return record, nil
}

// Restore returns a retired skill to its original pack. The retirement record
// remains with the skill as provenance; version history is never rewritten.
func (s *FileSkillStore) Restore(ctx context.Context, id, actor, reason string) error {
	original := s
	var err error
	s, err = s.forContext(ctx)
	if err != nil {
		return err
	}
	actor, reason = strings.TrimSpace(actor), strings.TrimSpace(reason)
	if actor == "" || reason == "" {
		return errors.New("skill restore requires actor and reason")
	}
	for _, pack := range []string{"core", "local"} {
		source := filepath.Join(s.skillsDir(), "retired", pack, id)
		lifecyclePath := filepath.Join(source, "lifecycle.jsonl")
		file, err := os.Open(lifecyclePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// A prior restore may have moved the directory successfully but
				// failed while recording its completion. Complete that transition
				// idempotently from the active copy on retry.
				activeLifecycle := filepath.Join(s.packsDir(), pack, id, "lifecycle.jsonl")
				activeRecord, active, readErr := readLastSkillRetirement(activeLifecycle)
				if readErr != nil {
					return fmt.Errorf("reading active lifecycle history for %s: %w", id, readErr)
				}
				if active && activeRecord.Action == "restore_requested" && activeRecord.SkillID == id && activeRecord.Pack == pack {
					activeRecord.Action = "restored"
					activeRecord.RetiredAt = time.Now().UTC().Format(time.RFC3339)
					if err := s.recordLifecycle(activeLifecycle, &activeRecord); err != nil {
						return fmt.Errorf("recording completed restore for %s: %w", id, err)
					}
					original.roots.RecordWrite(ctx)
					return nil
				}
				continue
			}
			return fmt.Errorf("reading lifecycle history for %s: %w", id, err)
		}
		last, found, readErr := scanLastSkillRetirement(file)
		if readErr != nil {
			_ = file.Close()
			return fmt.Errorf("reading lifecycle history for %s: %w", id, readErr)
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("closing lifecycle history for %s: %w", id, err)
		}
		if !found || (last.Action != "retired" && last.Action != "retire_requested" && last.Action != "restore_requested") || last.SkillID != id || last.Pack != pack {
			return fmt.Errorf("skill %s is not currently retired", id)
		}
		destination := filepath.Join(s.packsDir(), pack, id)
		if _, err := os.Stat(destination); err == nil {
			return fmt.Errorf("cannot restore %s: active skill destination already exists", id)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("checking active skill destination: %w", err)
		}
		if last.Action == "retire_requested" {
			last.Action = "retired"
			last.RetiredAt = time.Now().UTC().Format(time.RFC3339)
			if err := s.recordLifecycle(lifecyclePath, &last); err != nil {
				return fmt.Errorf("reconciling retirement for %s: %w", id, err)
			}
		}
		last.Action = "restore_requested"
		last.RetiredAt = time.Now().UTC().Format(time.RFC3339)
		last.RetiredBy = actor
		last.Reason = reason
		if err := s.recordLifecycle(lifecyclePath, &last); err != nil {
			return fmt.Errorf("writing restore request for %s: %w", id, err)
		}
		if err := s.moveDirectory(source, destination); err != nil {
			return fmt.Errorf("restoring skill %s: %w", id, err)
		}
		last.Action = "restored"
		last.RetiredAt = time.Now().UTC().Format(time.RFC3339)
		if err := s.recordLifecycle(filepath.Join(destination, "lifecycle.jsonl"), &last); err != nil {
			return fmt.Errorf("recording completed restore for %s: %w", id, err)
		}
		original.roots.RecordWrite(ctx)
		return nil
	}
	return fmt.Errorf("retired skill not found: %s", id)
}

func (s *FileSkillStore) moveDirectory(source, destination string) error {
	if s.moveDir != nil {
		return s.moveDir(source, destination)
	}
	return os.Rename(source, destination)
}

func (s *FileSkillStore) recordLifecycle(path string, record *SkillRetirement) error {
	if s.appendLifecycle != nil {
		return s.appendLifecycle(path, record)
	}
	return AppendJSONL(path, record)
}

func readLastSkillRetirement(path string) (SkillRetirement, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SkillRetirement{}, false, nil
		}
		return SkillRetirement{}, false, err
	}
	defer file.Close()
	return scanLastSkillRetirement(file)
}

func scanLastSkillRetirement(file *os.File) (SkillRetirement, bool, error) {
	var last SkillRetirement
	found := false
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var entry SkillRetirement
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			return SkillRetirement{}, false, err
		}
		last, found = entry, true
	}
	if err := scanner.Err(); err != nil {
		return SkillRetirement{}, false, err
	}
	return last, found, nil
}
