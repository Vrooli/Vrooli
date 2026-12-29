package models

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

func splitKeys(a Sample) []string {
	keys := []string{}
	if a.Thread != "" {
		keys = append(keys, "thread"+a.Thread)
	}
	words := strings.Fields(strings.ToLower(a.Text))
	for i := 0; i+16 <= len(words); i++ {
		keys = append(keys, checksum(strings.Join(words[i:i+16], " ")))
	}
	return keys
}

func audit(rows []Sample) []string {
	issues := []string{}
	seen := map[string]string{}
	counts := map[string]int{}
	for _, a := range rows {
		if a.Archived || a.Use == "exclude" {
			continue
		}
		counts[a.Use]++
		if e := a.validate(); e != nil {
			issues = append(issues, a.ID+" "+e.Error())
			continue
		}
		if seen["doc"+a.Hash] != "" {
			issues = append(issues, "Remove duplicate document "+a.ID)
		}
		seen["doc"+a.Hash] = a.Use
		if crossesSplit(a, seen) {
			issues = append(issues, "Keep shared passages and threads in one split. Check "+a.ID)
		}
	}
	if counts["train"] == 0 || counts["holdout"] == 0 {
		issues = append(issues, "Select independent samples for both training and holdout.")
	}
	return issues
}
func freeze(ctx context.Context, run commandRunner, c Corpus, rows []Sample) (string, error) {
	dir, e := snapshotWorkspace()
	if e != nil {
		return "", e
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	raw := filepath.Join(dir, "raw")
	if e = os.Mkdir(raw, 0700); e != nil {
		return "", e
	}
	originals, members, expected, lines := reviewedRows(rows)
	if e = scanOriginals(ctx, run, dir, originals); e != nil {
		return "", e
	}
	file, e := writeSnapshotSpec(dir, raw, c.ID, members, lines)
	if e != nil {
		return "", e
	}
	out := filepath.Join(dir, "dataset")
	if _, e = run(ctx, "datasets", "build", "--spec", file, "--json"); e != nil {
		return "", errors.New("Forge rejected the reviewed split. Check duplicates, sensitive text and dataset requirements.")
	}
	manifest := filepath.Join(out, "dataset.json")
	if _, e = run(ctx, "datasets", "verify", "--file", manifest, "--json"); e != nil {
		return "", errors.New("Forge could not verify the dataset")
	}
	if e = verifyMembership(out, expected); e != nil {
		return "", e
	}
	keep = true
	return manifest, nil
}

func reviewedRows(rows []Sample) ([]string, []object, map[string]int, string) {
	var originals []string
	var members []object
	expected := map[string]int{}
	var lines strings.Builder
	for _, a := range rows {
		if a.Archived || a.Use == "exclude" {
			continue
		}
		originals = append(originals, a.Text)
		members = append(members, object{"id": a.ID, "revision": a.Revision, "hash": a.Hash, "rights": a.Rights, "evidence": checksum(a.Evidence), "author": checksum(a.Author), "split": a.Use})
		split := a.Use
		if split == "holdout" {
			split = "heldout"
		}
		group := a.ID
		if a.Thread != "" {
			group = checksum(a.Thread)
		}
		for i, p := range passages(a.Text) {
			key := fmt.Sprintf("%s-%d", a.ID, i)
			expected[split+":"+key+":"+checksum(p)]++
			lines.WriteString(encode(object{"text": p, "group": group, "partition": split, "member": key}) + "\n")
		}
	}
	return originals, members, expected, lines.String()
}

func writeSnapshotSpec(dir, raw, id string, members []object, lines string) (string, error) {
	if e := os.WriteFile(filepath.Join(raw, "rows.jsonl"), []byte(lines), 0600); e != nil {
		return "", e
	}
	revision := checksum(encode(members))
	license := "Private model training and local inference only"
	receipt := filepath.Join(dir, "permission.json")
	permission := encode(object{"id": id, "revision": revision, "confirmed": true, "recorded": now(), "license": license, "normalization": "passages-v1", "reviewer": "installation-owner", "members": members})
	if e := os.WriteFile(receipt, []byte(permission), 0600); e != nil {
		return "", e
	}
	out := filepath.Join(dir, "dataset")
	spec := object{"schema": "model-variant-dataset-spec/v1", "id": "writing-" + id, "revision": revision, "license": license, "source": "Prose Studio reviewed writing",
		"rights":     object{"ref": receipt, "sha256": checksum(permission), "license": license, "classification": "conditional", "uses": []string{"model_training", "local_inference"}},
		"output_dir": out, "sources": []object{{"path": raw, "include": []string{"*.jsonl"}, "format": "jsonl", "group_fields": []string{"group"}}},
		"split":      object{"field": "partition", "strategy": "group_hash", "ratios": object{"train": 0.8, "heldout": 0.2}},
		"scrub":      object{"mode": "reject", "license_reviewed": true, "reviewer": "operator"},
		"provenance": object{"source_kind": "operator", "source": "Prose Studio", "confidence": "high", "observed_at": time.Now().UTC().Format(time.DateOnly)}}
	file := filepath.Join(dir, "dataset-spec.json")
	if e := os.WriteFile(file, []byte(encode(spec)), 0600); e != nil {
		return "", e
	}
	return file, nil
}

func verifyMembership(out string, expected map[string]int) error {
	for _, split := range []string{"train", "heldout"} {
		file, e := os.Open(filepath.Join(out, split+".jsonl"))
		if e != nil {
			return e
		}
		defer file.Close()
		scan := bufio.NewScanner(file)
		for scan.Scan() {
			var row struct{ Text, Member, Partition string }
			if json.Unmarshal(scan.Bytes(), &row) != nil || row.Partition != split {
				return errors.New("partition mismatch")
			}
			key := split + ":" + row.Member + ":" + checksum(row.Text)
			if expected[key] != 1 {
				return errors.New("unexpected or duplicate row in built dataset")
			}
			delete(expected, key)
		}
		if e = scan.Err(); e != nil {
			return e
		}
	}
	if len(expected) != 0 {
		return errors.New("missing reviewed rows")
	}
	return nil
}

func crossesSplit(a Sample, seen map[string]string) bool {
	for _, k := range splitKeys(a) {
		if prior := seen[k]; prior != "" && prior != a.Use {
			return true
		}
		seen[k] = a.Use
	}
	return false
}

func snapshotWorkspace() (string, error) {
	root := forgeDataRoot()
	if !filepath.IsAbs(root) || os.MkdirAll(root, 0700) != nil {
		return "", errors.New("Forge data root unavailable")
	}
	return os.MkdirTemp(root, "prose-curated-")
}
