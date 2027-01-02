package datasetbuild

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	revisionPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64}|[A-Za-z0-9][A-Za-z0-9._:/-]{0,127})$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Build reads the spec's sources, scrubs or rejects contamination, writes
// deterministic split files, and returns a validated dataset manifest.
func Build(spec Spec, now time.Time) (modelvariant.DatasetManifest, Report, error) {
	if err := validateSpec(spec); err != nil {
		return modelvariant.DatasetManifest{}, Report{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	files, err := discoverFiles(spec.Sources)
	if err != nil {
		return modelvariant.DatasetManifest{}, Report{}, err
	}
	if len(files) == 0 {
		return modelvariant.DatasetManifest{}, Report{}, errors.New("dataset spec produced no input files")
	}
	report := Report{
		Schema: "model-variant-dataset-build-report/v1", DatasetID: spec.ID, Revision: spec.Revision,
		InputFiles: files, Redactions: map[string]int{}, RejectedKinds: map[string]int{},
		Splits: map[string]SplitReport{}, CreatedAt: now.UTC(),
	}
	rows, err := readRows(files, spec.Sources)
	if err != nil {
		return modelvariant.DatasetManifest{}, Report{}, err
	}
	report.RowsRead = len(rows)

	seen := map[string]bool{}
	clean := make([]inputRow, 0, len(rows))
	for _, row := range rows {
		digest := sha256Hex(dedupeContent(row.Payload, spec.PinFields))
		if seen[digest] {
			report.Duplicates++
			continue
		}
		seen[digest] = true
		scrubbed, counts := ScrubValue(row.Payload, spec.Scrub)
		total := 0
		for kind, count := range counts {
			report.Redactions[kind] += count
			total += count
		}
		if total > 0 && scrubMode(spec) == "reject" {
			for kind, count := range counts {
				report.RejectedKinds[kind] += count
			}
			continue
		}
		payload, ok := scrubbed.(map[string]any)
		if !ok {
			return modelvariant.DatasetManifest{}, Report{}, fmt.Errorf("row %s scrubbed to a non-object", row.ID)
		}
		row.Payload = payload
		clean = append(clean, row)
	}
	if scrubMode(spec) == "reject" && sumCounts(report.RejectedKinds) > 0 {
		return modelvariant.DatasetManifest{}, report, fmt.Errorf(
			"dataset %q rejected: %d sensitive spans detected (%s); switch scrub.mode to redact or remove the rows",
			spec.ID, sumCounts(report.RejectedKinds), DescribeFindingsFromCounts(report.RejectedKinds),
		)
	}
	if len(clean) == 0 {
		return modelvariant.DatasetManifest{}, report, errors.New("dataset has no rows after deduplication and scrubbing")
	}
	coalesceGroups(clean)

	assignments, rebalanced, err := assignSplits(clean, spec.Split)
	if err != nil {
		return modelvariant.DatasetManifest{}, report, err
	}
	report.Rebalanced = rebalanced
	report.GroupCount = len(assignments)
	splits := map[string][]inputRow{}
	for _, row := range clean {
		split := assignments[assignmentKey(row, spec.Split)]
		splits[split] = append(splits[split], row)
	}
	if err := os.MkdirAll(spec.OutputDir, 0o700); err != nil {
		return modelvariant.DatasetManifest{}, report, fmt.Errorf("create dataset output directory: %w", err)
	}
	manifest := modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: spec.ID, Revision: spec.Revision, CreatedAt: now.UTC(),
		Source: spec.Source, License: spec.License, Rights: spec.Rights,
		Splits: map[string]modelvariant.Split{},
		Scrub: modelvariant.ScrubPolicy{
			PIIRemoved: true, SecretsRemoved: true, Deduplicated: true,
			LicenseReviewed: spec.Scrub.LicenseReviewed, Reviewer: spec.Scrub.Reviewer,
		},
		Provenance: spec.Provenance,
		Notes:      append([]string(nil), spec.Notes...),
	}
	for _, splitName := range splitNames(spec.Split.Ratios) {
		splitRows := splits[splitName]
		if len(splitRows) == 0 {
			continue
		}
		path := filepath.Join(spec.OutputDir, splitName+".jsonl")
		pin, bytes, err := writeSplit(path, splitRows)
		if err != nil {
			return modelvariant.DatasetManifest{}, report, err
		}
		files := []modelvariant.FilePin{pin}
		pinned, err := pinRowFiles(splitRows, spec.PinFields)
		if err != nil {
			return modelvariant.DatasetManifest{}, report, fmt.Errorf("split %q: %w", splitName, err)
		}
		files = append(files, pinned...)
		report.PinnedFiles += len(pinned)
		manifest.Splits[splitName] = modelvariant.Split{
			Files:   files,
			Purpose: purposeFor(splitName),
		}
		report.Splits[splitName] = SplitReport{Rows: len(splitRows), Groups: countGroups(splitRows), File: path, Bytes: bytes, SHA256: pin.SHA256}
		report.RowsWritten += len(splitRows)
	}
	if len(rebalanced) > 0 {
		manifest.Notes = append(manifest.Notes, "splits rebalanced for small datasets: "+strings.Join(rebalanced, ", "))
	}
	if err := modelvariant.ValidateDataset(manifest); err != nil {
		return modelvariant.DatasetManifest{}, report, err
	}
	manifestPath := filepath.Join(spec.OutputDir, "dataset.json")
	if err := writeJSONAtomic(manifestPath, manifest); err != nil {
		return modelvariant.DatasetManifest{}, report, err
	}
	digest, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		return modelvariant.DatasetManifest{}, report, err
	}
	report.ManifestPath = manifestPath
	report.ManifestSHA256 = digest
	reportPath := filepath.Join(spec.OutputDir, "build-report.json")
	if err := writeJSONAtomic(reportPath, report); err != nil {
		return modelvariant.DatasetManifest{}, report, err
	}
	return manifest, report, nil
}

type inputRow struct {
	Source      string
	Index       int
	ID          string
	Group       string
	GroupValues []string
	GroupStrict bool
	Payload     map[string]any
}

func validateSpec(spec Spec) error {
	if spec.Schema != SpecSchema {
		return fmt.Errorf("dataset spec schema must be %q", SpecSchema)
	}
	if !idPattern.MatchString(spec.ID) {
		return errors.New("dataset id must be a lowercase identifier")
	}
	if !revisionPattern.MatchString(spec.Revision) {
		return errors.New("dataset revision must be immutable-looking")
	}
	if strings.TrimSpace(spec.Source) == "" || strings.TrimSpace(spec.License) == "" {
		return errors.New("dataset source and license are required")
	}
	if !filepath.IsAbs(spec.OutputDir) || filepath.Clean(spec.OutputDir) != spec.OutputDir {
		return errors.New("dataset output_dir must be a canonical absolute path")
	}
	if len(spec.Sources) == 0 {
		return errors.New("dataset spec needs at least one source")
	}
	for _, source := range spec.Sources {
		mode := strings.TrimSpace(source.GroupMode)
		if mode != "" && mode != "composite" && mode != "overlap" {
			return fmt.Errorf("source %q has invalid group_mode %q; use composite or overlap", source.Path, mode)
		}
		if mode == "overlap" && len(source.GroupFields) == 0 {
			return fmt.Errorf("source %q uses group_mode overlap without group_fields", source.Path)
		}
	}
	if spec.Rights.Ref == "" || !digestPattern.MatchString(spec.Rights.SHA256) || spec.Rights.License == "" {
		return errors.New("dataset rights need a canonical ref, digest, and license")
	}
	if !spec.Scrub.LicenseReviewed {
		return errors.New("scrub.license_reviewed must be true; the operator must attest the license review")
	}
	if scrubMode(spec) != "reject" && scrubMode(spec) != "redact" {
		return errors.New("scrub.mode must be reject or redact")
	}
	if len(spec.Split.Ratios) == 0 {
		return errors.New("split.ratios is required")
	}
	total := 0.0
	for name, ratio := range spec.Split.Ratios {
		if name != "train" && name != "dev" && name != "heldout" {
			return fmt.Errorf("unknown split %q; use train, dev, or heldout", name)
		}
		if ratio < 0 {
			return fmt.Errorf("split %q ratio cannot be negative", name)
		}
		total += ratio
	}
	if spec.Split.Ratios["train"] <= 0 {
		return errors.New("split.ratios must give train a positive share")
	}
	// A curated, prepartitioned source can intentionally contain only the
	// training partition. Its qualification split may live in a separate,
	// independently governed dataset. Hash-assigned builds still require a
	// positive heldout share so they cannot silently omit qualification data.
	if spec.Split.Field == "" && spec.Split.Ratios["heldout"] <= 0 {
		return errors.New("hash-assigned split.ratios must give heldout a positive share")
	}
	if math.Abs(total-1) > 0.001 {
		return fmt.Errorf("split ratios must sum to 1 (got %.6f)", total)
	}
	if spec.Provenance.SourceKind == "" || spec.Provenance.Source == "" || spec.Provenance.Confidence == "" || spec.Provenance.ObservedAt == "" {
		return errors.New("dataset provenance is incomplete")
	}
	return nil
}

func scrubMode(spec Spec) string {
	if strings.TrimSpace(spec.Scrub.Mode) == "" {
		return "reject"
	}
	return strings.TrimSpace(spec.Scrub.Mode)
}

func discoverFiles(sources []Source) ([]string, error) {
	unique := map[string]bool{}
	for _, source := range sources {
		path := filepath.Clean(source.Path)
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("source path %q must be absolute", source.Path)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect source %s: %w", path, err)
		}
		if info.Mode().IsRegular() {
			unique[path] = true
			continue
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("source %s must be a regular file or directory", path)
		}
		err = filepath.WalkDir(path, func(candidate string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				name := entry.Name()
				if candidate != path && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "__pycache__" || name == ".venv") {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			relative, err := filepath.Rel(path, candidate)
			if err != nil {
				return err
			}
			if !matchesAny(relative, source.Include, true) {
				return nil
			}
			if matchesAny(relative, source.Exclude, false) {
				return nil
			}
			unique[candidate] = true
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk source %s: %w", path, err)
		}
	}
	files := make([]string, 0, len(unique))
	for path := range unique {
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

func matchesAny(relative string, patterns []string, emptyMeansAll bool) bool {
	if len(patterns) == 0 {
		return emptyMeansAll
	}
	base := filepath.Base(relative)
	for _, pattern := range patterns {
		if matchGlob(pattern, filepath.ToSlash(relative)) || matchGlob(pattern, base) {
			return true
		}
	}
	return false
}

// matchGlob supports the usual single-segment wildcards plus ** for any
// number of path segments, without taking a dependency for one helper.
func matchGlob(pattern, path string) bool {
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

func readRows(files []string, sources []Source) ([]inputRow, error) {
	rows := make([]inputRow, 0)
	for _, path := range files {
		source := sourceFor(path, sources)
		format := strings.ToLower(strings.TrimSpace(source.Format))
		if format == "" {
			format = "jsonl"
		}
		items, err := readFile(path, format)
		if err != nil {
			return nil, err
		}
		for index, payload := range items {
			row := inputRow{Source: path, Index: index, Payload: payload}
			row.Group = groupFor(payload, source, path)
			row.GroupValues = groupValuesFor(payload, source, row.Group)
			row.GroupStrict = strings.TrimSpace(source.GroupMode) == "overlap"
			row.ID = idFor(payload, path, index)
			if strings.TrimSpace(source.GroupMode) == "overlap" && len(row.GroupValues) != len(source.GroupFields) {
				return nil, fmt.Errorf("row %s is missing one or more declared overlap group fields", row.ID)
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func sourceFor(path string, sources []Source) Source {
	best := Source{}
	bestLen := -1
	for _, source := range sources {
		root := filepath.Clean(source.Path)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			if len(root) > bestLen {
				best = source
				bestLen = len(root)
			}
		}
	}
	return best
}

func readFile(path, format string) ([]map[string]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 2<<30 {
		return nil, fmt.Errorf("%s is larger than the 2 GiB builder cap", path)
	}
	switch format {
	case "jsonl", "ndjson":
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 16<<20)
		out := make([]map[string]any, 0)
		line := 0
		for scanner.Scan() {
			line++
			text := strings.TrimSpace(scanner.Text())
			if text == "" {
				continue
			}
			var payload map[string]any
			if err := json.Unmarshal([]byte(text), &payload); err != nil {
				return nil, fmt.Errorf("%s:%d: invalid JSON object: %w", path, line, err)
			}
			if payload == nil {
				return nil, fmt.Errorf("%s:%d: row must be a JSON object", path, line)
			}
			out = append(out, payload)
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		return out, nil
	case "json":
		var payload []map[string]any
		if err := json.NewDecoder(bufio.NewReader(file)).Decode(&payload); err != nil {
			return nil, fmt.Errorf("%s: invalid JSON array of objects: %w", path, err)
		}
		return payload, nil
	default:
		return nil, fmt.Errorf("unsupported source format %q (use jsonl or json)", format)
	}
}

func groupFor(payload map[string]any, source Source, path string) string {
	fields := source.GroupFields
	if len(fields) == 0 {
		fields = []string{"repo", "task_family", "source"}
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		value, ok := payload[field]
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" {
			continue
		}
		parts = append(parts, field+"="+text)
	}
	if len(parts) == 0 {
		return "path=" + path
	}
	return strings.Join(parts, "|")
}

func groupValuesFor(payload map[string]any, source Source, fallback string) []string {
	if len(source.GroupFields) == 0 || strings.TrimSpace(source.GroupMode) != "overlap" {
		return []string{fallback}
	}
	values := make([]string, 0, len(source.GroupFields))
	for _, field := range source.GroupFields {
		value, ok := payload[field]
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text != "" {
			values = append(values, field+"="+text)
		}
	}
	return values
}

// OverlapGroups closes transitive overlap across independent grouping
// dimensions. Composite keys alone allow one speaker in two environments,
// or one environment with two speakers, to leak across splits. Connected
// components keep every row sharing any declared identity together.
// Pass one list of nonempty, field-qualified identities per input row.
// Each returned index is the first input row in its connected component.
func OverlapGroups(rows [][]string) []int {
	parent := make([]int, len(rows))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	first := map[string]int{}
	for i, row := range rows {
		for _, value := range row {
			if previous, ok := first[value]; ok {
				a, b := find(i), find(previous)
				if a != b {
					if a < b {
						parent[b] = a
					} else {
						parent[a] = b
					}
				}
			} else {
				first[value] = i
			}
		}
	}
	for i := range rows {
		parent[i] = find(i)
	}
	return parent
}

func coalesceGroups(rows []inputRow) {
	keys := make([][]string, len(rows))
	for i := range rows {
		keys[i] = rows[i].GroupValues
	}
	for i, root := range OverlapGroups(keys) {
		rows[i].Group = "component=" + rows[root].ID
	}
}

// canonicalContent is the deduplication identity. It deliberately ignores
// volatile identifiers so the same training content is not counted twice just
// because it was assigned a new row id.
// dedupeContent treats a pinned media field as identity. Two image rows with
// the same caption but different image files are distinct samples, not
// duplicates; two rows pointing at the same image file are duplicates.
func dedupeContent(payload map[string]any, pins []string) []byte {
	body := canonicalContent(payload)
	if len(pins) == 0 {
		return body
	}
	var builder strings.Builder
	builder.Write(body)
	for _, field := range pins {
		builder.WriteString("\x00")
		builder.WriteString(fmt.Sprint(payload[field]))
	}
	return []byte(builder.String())
}

func canonicalContent(payload map[string]any) []byte {
	if messages, ok := payload["messages"]; ok {
		if body, err := json.Marshal(messages); err == nil {
			return body
		}
	}
	if text, ok := payload["text"].(string); ok {
		return []byte(text)
	}
	if prompt, ok := payload["prompt"].(string); ok {
		response, _ := payload["response"].(string)
		return []byte(prompt + "\x00" + response)
	}
	copy := make(map[string]any, len(payload))
	for key, value := range payload {
		if key == "id" || key == "source" {
			continue
		}
		copy[key] = value
	}
	body, _ := json.Marshal(copy)
	return body
}

func idFor(payload map[string]any, path string, index int) string {
	if value, ok := payload["id"]; ok {
		if text := strings.TrimSpace(fmt.Sprint(value)); text != "" {
			return text
		}
	}
	return fmt.Sprintf("%s#%d", path, index)
}

func normalizedStrategy(spec SplitSpec) string {
	strategy := strings.TrimSpace(spec.Strategy)
	if strategy == "" {
		return "group_hash"
	}
	return strategy
}

func splitKey(row inputRow, strategy string) string {
	if strategy == "row_hash" {
		return row.ID
	}
	return row.Group
}

// pinRowFiles resolves each pin field to a regular file and returns its pin.
// The same file is pinned once even when several rows reference it.
func pinRowFiles(rows []inputRow, fields []string) ([]modelvariant.FilePin, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	pins := make([]modelvariant.FilePin, 0, len(rows))
	for _, row := range rows {
		base := filepath.Dir(row.Source)
		for _, field := range fields {
			raw, _ := row.Payload[field].(string)
			if strings.TrimSpace(raw) == "" {
				return nil, fmt.Errorf("row %s has no %s path to pin", row.ID, field)
			}
			path := raw
			if !filepath.IsAbs(path) {
				path = filepath.Join(base, path)
			}
			path = filepath.Clean(path)
			if seen[path] {
				continue
			}
			info, err := os.Lstat(path)
			if err != nil {
				return nil, fmt.Errorf("pin %s=%s: %w", field, raw, err)
			}
			if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("pin %s=%s must be a regular non-symlink file", field, raw)
			}
			digest, _, err := fileDigestAndSize(path)
			if err != nil {
				return nil, err
			}
			seen[path] = true
			pins = append(pins, modelvariant.FilePin{Path: path, SHA256: digest, Bytes: info.Size()})
		}
	}
	return pins, nil
}

func fileDigestAndSize(path string) (string, int64, error) {
	file, err := os.Open(path) // #nosec G304 -- resolved pin path.
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	written, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), written, nil
}

func assignSplits(rows []inputRow, spec SplitSpec) (map[string]string, []string, error) {
	strategy := normalizedStrategy(spec)
	if strategy != "group_hash" && strategy != "row_hash" {
		return nil, nil, fmt.Errorf("split.strategy must be group_hash or row_hash")
	}
	if field := strings.TrimSpace(spec.Field); field != "" {
		assignments := map[string]string{}
		groupSplits := map[string]string{}
		for _, row := range rows {
			raw, _ := row.Payload[field].(string)
			name := strings.TrimSpace(raw)
			if name != "train" && name != "dev" && name != "heldout" {
				return nil, nil, fmt.Errorf("row %s has %s=%q; expected train, dev, or heldout", row.ID, field, raw)
			}
			if spec.Ratios[name] <= 0 {
				return nil, nil, fmt.Errorf("row %s assigns split %q but that split has no ratio", row.ID, name)
			}
			if previous, ok := groupSplits[row.Group]; row.GroupStrict && ok && previous != name {
				return nil, nil, fmt.Errorf("group %q crosses explicit splits %q and %q", row.Group, previous, name)
			}
			if row.GroupStrict {
				groupSplits[row.Group] = name
			}
			assignments[row.ID] = name
		}
		return assignments, nil, nil
	}
	names := splitNames(spec.Ratios)
	ratios := make([]float64, len(names))
	for index, name := range names {
		ratios[index] = spec.Ratios[name]
	}
	assignments := map[string]string{}
	groups := map[string][]string{}
	for _, row := range rows {
		key := splitKey(row, strategy)
		if _, ok := assignments[key]; !ok {
			assignments[key] = splitForHash(spec.Salt+"\x00"+key, names, ratios)
		}
		groups[assignments[key]] = append(groups[assignments[key]], key)
	}
	if len(assignments) < countPositive(ratios) {
		return nil, nil, fmt.Errorf("dataset has %d groups but %d non-empty splits; reduce the split count or add data", len(assignments), countPositive(ratios))
	}
	rebalanced := make([]string, 0)
	for index, name := range names {
		if ratios[index] <= 0 || len(groups[name]) > 0 {
			continue
		}
		donor := ""
		donorCount := 0
		for _, candidate := range names {
			if candidate == name || len(groups[candidate]) <= donorCount || len(groups[candidate]) < 2 {
				continue
			}
			donor = candidate
			donorCount = len(groups[candidate])
		}
		if donor == "" {
			return nil, nil, fmt.Errorf("cannot populate split %q without emptying another split", name)
		}
		move := groups[donor][0]
		groups[donor] = groups[donor][1:]
		groups[name] = append(groups[name], move)
		assignments[move] = name
		rebalanced = append(rebalanced, fmt.Sprintf("%s from %s", move, donor))
	}
	return assignments, rebalanced, nil
}

// assignmentKey is the row identity used to look up its split. An explicit
// split field is row-scoped; hash strategies are group-scoped so a repository
// or task family cannot leak across splits.
func assignmentKey(row inputRow, spec SplitSpec) string {
	if strings.TrimSpace(spec.Field) != "" {
		return row.ID
	}
	return splitKey(row, normalizedStrategy(spec))
}

func splitForHash(key string, names []string, ratios []float64) string {
	sum := sha256.Sum256([]byte(key))
	value := binary.BigEndian.Uint64(sum[:8])
	fraction := float64(value) / float64(^uint64(0))
	cumulative := 0.0
	for index, name := range names {
		cumulative += ratios[index]
		if fraction < cumulative {
			return name
		}
	}
	return names[len(names)-1]
}

func splitNames(ratios map[string]float64) []string {
	names := make([]string, 0, len(ratios))
	for name := range ratios {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func countPositive(ratios []float64) int {
	count := 0
	for _, ratio := range ratios {
		if ratio > 0 {
			count++
		}
	}
	return count
}

func purposeFor(split string) string {
	switch split {
	case "train":
		return "adapter training"
	case "dev":
		return "development and early stopping"
	case "heldout":
		return "qualification"
	default:
		return split
	}
}

func writeSplit(path string, rows []inputRow) (modelvariant.FilePin, int64, error) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].ID == rows[j].ID {
			return rows[i].Source < rows[j].Source
		}
		return rows[i].ID < rows[j].ID
	})
	var builder strings.Builder
	for _, row := range rows {
		body, err := json.Marshal(row.Payload)
		if err != nil {
			return modelvariant.FilePin{}, 0, err
		}
		builder.Write(body)
		builder.WriteByte('\n')
	}
	body := []byte(builder.String())
	if err := writeAtomic(path, body); err != nil {
		return modelvariant.FilePin{}, 0, err
	}
	sum := sha256.Sum256(body)
	return modelvariant.FilePin{Path: path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}, int64(len(body)), nil
}

func countGroups(rows []inputRow) int {
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.Group] = true
	}
	return len(seen)
}

// ScanFiles reads structured rows from the supplied files and returns every
// sensitive span. It is read-only and does not write a dataset.
func ScanFiles(paths []string) ([]Finding, error) {
	findings := make([]Finding, 0)
	for _, path := range paths {
		format := "jsonl"
		if strings.EqualFold(filepath.Ext(path), ".json") {
			format = "json"
		}
		items, err := readFile(path, format)
		if err != nil {
			return nil, err
		}
		for _, payload := range items {
			findings = append(findings, ScanValue(payload)...)
		}
	}
	return findings, nil
}

func writeAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".datasetbuild-*.tmp")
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

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func sumCounts(counts map[string]int) int {
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

// DescribeFindingsFromCounts is a safe summary used in error messages.
func DescribeFindingsFromCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(counts))
	for _, kind := range sortedKeys(counts) {
		parts = append(parts, fmt.Sprintf("%s=%d", kind, counts[kind]))
	}
	return strings.Join(parts, ", ")
}
