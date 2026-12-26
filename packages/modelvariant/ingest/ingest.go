package ingest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Run reads every source, writes canonical rows, and returns the receipt.
func Run(ctx context.Context, spec Spec, now time.Time) (Report, error) {
	if err := validateSpec(spec); err != nil {
		return Report{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	report := Report{
		Schema:    "model-variant-ingest-report/v1",
		ID:        spec.ID,
		Revision:  spec.Revision,
		Source:    spec.Source,
		License:   spec.License,
		OutputDir: spec.OutputDir,
		CreatedAt: now.UTC(),
	}
	collected := make([]Row, 0)
	for _, source := range spec.Sources {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		stats, err := runSource(ctx, source, spec.OutputDir)
		report.Sources = append(report.Sources, SourceReport{
			Kind: source.Kind, Path: source.Path, Rows: len(stats.Rows), Skipped: stats.Skipped,
			Pages: stats.Pages, Events: stats.Events, LastSequence: stats.LastSequence, Warnings: stats.Warnings,
		})
		report.Warnings = append(report.Warnings, stats.Warnings...)
		report.Skipped += stats.Skipped
		if err != nil {
			return report, fmt.Errorf("ingest %s source %s: %w", source.Kind, source.Path, err)
		}
		collected = append(collected, stats.Rows...)
	}

	seen := map[string]bool{}
	rows := make([]Row, 0, len(collected))
	for _, row := range collected {
		if !rowHasContent(row) {
			report.Skipped++
			continue
		}
		setDefault(row, "source", "operator")
		setDefault(row, "repo", spec.ID)
		setDefault(row, "task_family", "row")
		normalized, err := normalizeRow(row)
		if err != nil {
			return report, fmt.Errorf("normalize row %v: %w", row["id"], err)
		}
		row = normalized
		if rowID(row) == "" {
			row["id"] = shortHash(string(canonicalContent(row)))[:32]
		}
		body, err := jsonMarshal(row)
		if err != nil {
			return report, fmt.Errorf("encode row %v: %w", row["id"], err)
		}
		if len(body) > spec.maxRowBytes() {
			report.Skipped++
			report.Warnings = append(report.Warnings, fmt.Sprintf("row %v skipped: %d bytes exceeds max_row_bytes", row["id"], len(body)))
			continue
		}
		digest := sha256Hex(canonicalContent(row))
		if seen[digest] {
			report.Duplicates++
			continue
		}
		seen[digest] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		if !spec.allowEmpty() {
			return report, errors.New("ingest produced no usable rows (check source paths, transcript shapes, and filters; set allow_empty for an intentional incremental run)")
		}
	}

	if err := os.MkdirAll(spec.OutputDir, 0o700); err != nil {
		return report, fmt.Errorf("create ingest output directory: %w", err)
	}
	rowsPath := filepath.Join(spec.OutputDir, "rows.jsonl")
	report.RowsAdded = len(rows)
	if spec.allowEmpty() {
		existing, err := readExistingRows(rowsPath)
		if err != nil {
			return report, err
		}
		if len(existing) > 0 {
			merged, added, duplicates, err := mergeRows(existing, rows)
			if err != nil {
				return report, err
			}
			rows = merged
			report.RowsAdded = added
			report.RowsRetained = len(existing)
			report.Duplicates += duplicates
		}
	}
	sortRows(rows)
	if len(rows) > spec.maxRows() {
		return report, fmt.Errorf("canonical rows total %d, above max_rows=%d; narrow the sources or raise the cap", len(rows), spec.maxRows())
	}

	var buffer bytes.Buffer
	for _, row := range rows {
		body, err := jsonMarshal(row)
		if err != nil {
			return report, err
		}
		buffer.Write(body)
		buffer.WriteByte('\n')
	}
	if err := writeAtomic(rowsPath, buffer.Bytes()); err != nil {
		return report, err
	}
	sum := sha256.Sum256(buffer.Bytes())
	report.RowsPath = rowsPath
	report.Rows = len(rows)
	report.Bytes = int64(buffer.Len())
	report.RowsSHA256 = hex.EncodeToString(sum[:])
	reportPath := filepath.Join(spec.OutputDir, "ingest-report.json")
	if err := writeJSONAtomic(reportPath, report); err != nil {
		return report, err
	}
	return report, nil
}

func normalizeRow(row Row) (Row, error) {
	body, err := jsonMarshal(row)
	if err != nil {
		return nil, err
	}
	var normalized Row
	if err := json.Unmarshal(body, &normalized); err != nil {
		return nil, err
	}
	if normalized == nil {
		return nil, errors.New("row normalized to null")
	}
	return normalized, nil
}

func sortRows(rows []Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rowID(rows[i]), rowID(rows[j])
		if left == right {
			return string(canonicalContent(rows[i])) < string(canonicalContent(rows[j]))
		}
		return left < right
	})
}

func readExistingRows(path string) ([]Row, error) {
	rows, err := ReadRows(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read existing canonical rows: %w", err)
	}
	return rows, nil
}

// mergeRows keeps the existing canonical set and appends only content that is
// new to it. A colliding id with different content is suffixed deterministically
// so the canonical file does not contain two different rows under one id.
func mergeRows(existing, incoming []Row) ([]Row, int, int, error) {
	seen := map[string]bool{}
	ids := map[string]string{}
	merged := append([]Row(nil), existing...)
	for _, row := range existing {
		digest := sha256Hex(canonicalContent(row))
		seen[digest] = true
		if id := rowID(row); id != "" {
			ids[id] = digest
		}
	}
	added := 0
	duplicates := 0
	for _, row := range incoming {
		digest := sha256Hex(canonicalContent(row))
		if seen[digest] {
			duplicates++
			continue
		}
		id := rowID(row)
		if id == "" {
			id = digest[:32]
			row["id"] = id
		}
		if existingDigest, ok := ids[id]; ok && existingDigest != digest {
			base := id
			for suffix := 1; ; suffix++ {
				candidate := fmt.Sprintf("%s-%s", base, digest[:8])
				if suffix > 1 {
					candidate = fmt.Sprintf("%s-%s-%d", base, digest[:8], suffix)
				}
				if _, taken := ids[candidate]; !taken {
					id = candidate
					break
				}
			}
			row["id"] = id
		}
		ids[id] = digest
		seen[digest] = true
		merged = append(merged, row)
		added++
	}
	return merged, added, duplicates, nil
}

type sourceResult struct {
	Rows         []Row
	Skipped      int
	Warnings     []string
	Pages        int
	Events       int
	LastSequence int64
}

func runSource(ctx context.Context, source Source, outputDir string) (sourceResult, error) {
	switch source.Kind {
	case "git":
		rows, skipped, warnings, err := ingestGit(ctx, source)
		return sourceResult{Rows: rows, Skipped: skipped, Warnings: warnings}, err
	case "agent_manager":
		rows, skipped, warnings, err := ingestAgentManager(ctx, source)
		return sourceResult{Rows: rows, Skipped: skipped, Warnings: warnings}, err
	case "agent_manager_events":
		return ingestAgentManagerEvents(ctx, source, outputDir)
	case "text":
		rows, skipped, warnings, err := ingestText(ctx, source)
		return sourceResult{Rows: rows, Skipped: skipped, Warnings: warnings}, err
	case "prompt_manager":
		rows, skipped, warnings, err := ingestPromptManager(ctx, source)
		return sourceResult{Rows: rows, Skipped: skipped, Warnings: warnings}, err
	case "command":
		rows, skipped, warnings, err := ingestCommand(ctx, source)
		return sourceResult{Rows: rows, Skipped: skipped, Warnings: warnings}, err
	default:
		return sourceResult{}, fmt.Errorf("unknown source kind %q", source.Kind)
	}
}

// ReadRows reads a canonical rows file. It is used by tests and by operators
// who want to inspect exactly what a build will consume.
func ReadRows(path string) ([]Row, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	rows := make([]Row, 0)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var row Row
		if err := json.Unmarshal([]byte(text), &row); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		rows = append(rows, row)
	}
	return rows, scanner.Err()
}

func jsonMarshal(value any) ([]byte, error) {
	return json.Marshal(value)
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func writeAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".ingest-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func writeJSONAtomic(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeAtomic(path, body)
}

// MatchGlob supports `*`, `?`, and `**` over a slash-separated relative path.
func MatchGlob(pattern, path string) bool {
	if !strings.Contains(pattern, "**") {
		matched, _ := filepath.Match(pattern, path)
		return matched
	}
	var builder strings.Builder
	builder.WriteString("^")
	for index := 0; index < len(pattern); index++ {
		switch pattern[index] {
		case '*':
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				builder.WriteString(".*")
				index++
			} else {
				builder.WriteString("[^/]*")
			}
		case '?':
			builder.WriteString("[^/]")
		default:
			builder.WriteString(regexp.QuoteMeta(string(pattern[index])))
		}
	}
	builder.WriteString("$")
	compiled, err := regexp.Compile(builder.String())
	if err != nil {
		return false
	}
	return compiled.MatchString(path)
}
