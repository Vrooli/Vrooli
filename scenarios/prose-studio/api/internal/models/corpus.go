package models

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type corpusRequest struct {
	ID       string   `json:"id"`
	Samples  []string `json:"samples"`
	Reviewed bool     `json:"reviewed"`
}

// Build an immutable local text collection from documents explicitly selected
// by the writer. Forge owns normalization, scrubbing, splits and verification.
func buildCorpus(run commandRunner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in corpusRequest
		if !decodeBody(w, r, &in) {
			return
		}
		if err := in.validate(); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		dir, ok := corpusWorkspace(w, in.ID)
		if !ok {
			return
		}
		complete := false
		defer func() {
			if !complete {
				_ = os.RemoveAll(dir)
			}
		}()
		if err := scanOriginals(r.Context(), run, dir, in.Samples); err != nil {
			writeError(w, 422, err.Error())
			return
		}
		spec, err := stageSamples(dir, in)
		if err != nil {
			writeError(w, 500, "could not stage writing samples")
			return
		}
		data, err := run(r.Context(), "datasets", "ingest", "--spec", spec, "--build", "--license-reviewed", "--scrub", "reject", "--json")
		if err != nil {
			writeError(w, 422, err.Error())
			return
		}
		manifest := filepath.Join(dir, "dataset", "dataset.json")
		verified, err := run(r.Context(), "datasets", "verify", "--file", manifest, "--json")
		if err != nil {
			writeError(w, 422, err.Error())
			return
		}
		complete = true
		writeJSON(w, 201, map[string]any{"file": manifest, "build": json.RawMessage(data), "verification": json.RawMessage(verified)})
	}
}

func (in corpusRequest) validate() error {
	if !in.Reviewed || !resourceID.MatchString(in.ID) || len(in.Samples) < 2 || len(in.Samples) > 1000 {
		return errors.New("provide a lowercase corpus ID, 2–1000 text samples and training rights confirmation")
	}
	seen := make(map[string]bool, len(in.Samples))
	for _, sample := range in.Samples {
		key := strings.ReplaceAll(strings.TrimSpace(sample), "\r\n", "\n")
		if seen[key] {
			return errors.New("use independent writing samples. Remove duplicate documents before building")
		}
		seen[key] = true
		if strings.TrimSpace(sample) == "" || strings.ContainsRune(sample, 0) {
			return errors.New("provide non-empty text samples without binary data")
		}
	}
	return nil
}

// Scan complete documents before splitting. A sensitive span must not
// escape detection just because a passage boundary falls inside it.
func scanOriginals(ctx context.Context, run commandRunner, dir string, samples []string) error {
	path := filepath.Join(dir, "originals.jsonl")
	var rows bytes.Buffer
	enc := json.NewEncoder(&rows)
	for _, sample := range samples {
		if err := enc.Encode(map[string]string{"text": sample}); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, rows.Bytes(), 0600); err != nil {
		return err
	}
	out, err := run(ctx, "datasets", "scan", "--json", path)
	if removeErr := os.Remove(path); removeErr != nil {
		return removeErr
	}
	var result struct {
		Findings []json.RawMessage `json:"findings"`
	}
	if err != nil || json.Unmarshal(out, &result) != nil || result.Findings == nil {
		return errors.New("Forge could not check the original samples for sensitive text")
	}
	if len(result.Findings) > 0 {
		return errors.New("Forge found sensitive text. Remove personal details or secrets before training.")
	}
	return nil
}

// The local byte-level tokenizer can emit one token per byte. Leave space
// for special tokens and prefer paragraph, sentence and word boundaries.
const passageBytes = 960

func passages(text string) []string {
	var parts []string
	text = strings.TrimSpace(text)
	for len(text) > passageBytes {
		end := passageBytes
		// Balance the final pair so a one-token tail cannot become a training row.
		if len(text) < passageBytes+passageBytes/2 {
			end = len(text) / 2
		}
		for !utf8.RuneStart(text[end]) {
			end--
		}
		prefix := text[:end]
		for _, sep := range []string{"\n\n", "\n", ". ", "! ", "? ", "。", "！", "？", " "} {
			if i := strings.LastIndex(prefix, sep); i >= end/2 {
				end = i + len(sep)
				break
			}
		}
		parts = append(parts, strings.TrimSpace(text[:end]))
		text = strings.TrimLeftFunc(text[end:], unicode.IsSpace)
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}

func stageSamples(dir string, in corpusRequest) (string, error) {
	docs := filepath.Join(dir, "samples")
	if err := os.Mkdir(docs, 0700); err != nil {
		return "", err
	}
	for i, text := range in.Samples {
		// Forge splits text by relative directory. Keep identical documents together.
		group := filepath.Join(docs, fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(text)))))
		if err := os.MkdirAll(group, 0700); err != nil {
			return "", err
		}
		for j, part := range passages(text) {
			if err := os.WriteFile(filepath.Join(group, fmt.Sprintf("%04d-%04d.txt", i, j)), []byte(part), 0600); err != nil {
				return "", err
			}
		}
	}
	raw, _ := json.Marshal(in.Samples)
	revision := fmt.Sprintf("%x", sha256.Sum256(append([]byte("passages-v1\x00"), raw...)))
	when := time.Now().UTC()
	receipt := filepath.Join(dir, "permission.json")
	license := "Operator-authorized local model training only"
	permission, _ := json.Marshal(map[string]any{"id": in.ID, "revision": revision, "license": license, "confirmed": in.Reviewed, "recorded": when})
	if err := os.WriteFile(receipt, permission, 0600); err != nil {
		return "", err
	}
	spec := map[string]any{
		"schema": "model-variant-ingest-spec/v1", "id": in.ID, "revision": revision, "source": "Prose Studio writing samples", "license": license,
		"rights":     map[string]any{"ref": receipt, "sha256": fmt.Sprintf("%x", sha256.Sum256(permission)), "license": license, "classification": "conditional", "uses": []string{"model_training"}},
		"output_dir": filepath.Join(dir, "ingest"), "sources": []any{map[string]any{"kind": "text", "path": docs, "extensions": []string{".txt"}}},
		"build":      map[string]any{"output_dir": filepath.Join(dir, "dataset"), "split": map[string]float64{"train": 0.8, "heldout": 0.2}},
		"provenance": map[string]string{"source_kind": "operator", "source": "Prose Studio", "confidence": "high", "observed_at": when.Format(time.DateOnly)},
	}
	content, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "ingest.json")
	return path, os.WriteFile(path, content, 0600)
}

func corpusWorkspace(w http.ResponseWriter, id string) (string, bool) {
	root := forgeDataRoot()
	if !filepath.IsAbs(root) {
		writeError(w, 503, "Model Forge data root is unavailable")
		return "", false
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		writeError(w, 500, "cannot open the corpus workspace")
		return "", false
	}
	dir, err := os.MkdirTemp(root, "prose-"+id+"-")
	if err != nil {
		writeError(w, 500, "cannot create a corpus")
		return "", false
	}
	return dir, true
}
