package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// VoiceVersion pins the exact immutable style rows used by one queued draft.
// History and the classifier never need the personal sample text.
type VoiceVersion struct {
	Key     string `json:"key"`
	Version int    `json:"version"`
}

func (s *Studio) Voices(ctx context.Context) ([]VoiceVersion, error) {
	rows, err := s.service.db.QueryContext(ctx, `SELECT record_key,MAX(version) FROM prose_records WHERE kind='style' AND status='active' GROUP BY record_key ORDER BY record_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	voices := []VoiceVersion{}
	for rows.Next() {
		var v VoiceVersion
		if err := rows.Scan(&v.Key, &v.Version); err != nil {
			return nil, err
		}
		voices = append(voices, v)
	}
	return voices, rows.Err()
}

func (s *Studio) Voice(ctx context.Context, key string) (Style, error) {
	return s.service.latestStyle(ctx, key)
}

type voiceNotes struct {
	Directives []string `json:"directives,omitempty"`
	Avoid      []string `json:"avoid,omitempty"`
	Preferred  []string `json:"preferred,omitempty"`
	Samples    []string `json:"samples,omitempty"`
}

func (s *Studio) pinVoice(ctx context.Context, key string) ([]VoiceVersion, error) {
	var refs []VoiceVersion
	seen := map[string]bool{}
	for key != "" {
		if seen[key] || len(refs) >= 16 {
			return nil, errors.New("invalid or overly deep style inheritance")
		}
		seen[key] = true
		style, err := s.Voice(ctx, key)
		if err != nil || style.Status != "active" {
			return nil, fmt.Errorf("writing style %q is unavailable", key)
		}
		refs = append(refs, VoiceVersion{Key: key, Version: style.Version})
		key = style.Parent
	}
	return refs, nil
}

func (s *Studio) voiceInput(ctx context.Context, refs []VoiceVersion) (string, error) {
	var notes voiceNotes
	for i := len(refs) - 1; i >= 0; i-- {
		var raw string
		ref := refs[i]
		if err := s.service.db.QueryRowContext(ctx, `SELECT payload FROM prose_records WHERE kind='style' AND record_key=? AND version=?`, ref.Key, ref.Version).Scan(&raw); err != nil {
			return "", fmt.Errorf("load style %s version %d: %w", ref.Key, ref.Version, err)
		}
		var style Style
		if err := json.Unmarshal([]byte(raw), &style); err != nil {
			return "", err
		}
		notes.Directives = append(notes.Directives, style.Directives...)
		notes.Avoid = append(notes.Avoid, style.AntiPatterns...)
		notes.Preferred = append(notes.Preferred, style.Lexicon...)
		notes.Samples = append(notes.Samples, style.Exemplars...)
	}
	b, err := json.Marshal(notes)
	if err != nil {
		return "", err
	}
	if len(b) > 12000 {
		return "", errors.New("shorten the selected style to 12000 bytes including inherited examples")
	}
	if len(b) == 2 {
		return "", errors.New("choose a style with directives, examples, preferred terms or phrases to avoid")
	}
	return string(b), nil
}
