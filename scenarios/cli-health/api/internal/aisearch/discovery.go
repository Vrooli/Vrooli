package aisearch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/measures-go/manifestscan"

	"cli-health/internal/cliruntime"

	"github.com/vrooli/cli-core/cliapp"
	repocontract "github.com/vrooli/repo-contract-go"
)

// CommandSource enumerates record provenance. Match the values in
// CommandRecord.Source so payload-hash inputs stay consistent. The help-tree
// values are owned by cliruntime (the shared resolve/exec/parse primitives);
// the manifest value is aisearch's own (the manifest path lives here).
const (
	SourceManifest   = "manifest"
	SourceBuiltin    = "builtin"
	SourceHelp       = cliruntime.SourceHelp
	SourceHelpFailed = cliruntime.SourceHelpFailed
)

// DiscoverySource produces the canonical command set for indexing. Tests
// substitute fakes via NewDiscoveryServiceWithSource.
type DiscoverySource interface {
	Discover(ctx context.Context, scenario string) ([]CommandRecord, error)
	ListScenarios(ctx context.Context) ([]string, error)
	ListExternalCLIs() []ExternalCLI
	DiscoverExternal(ctx context.Context, cli ExternalCLI) ([]CommandRecord, error)
}

// ExternalCLI is a non-scenario CLI (e.g. the top-level `vrooli` binary)
// that should be indexed alongside scenario CLIs. Origin records under
// these entries carry the configured Name (not a scenario id).
type ExternalCLI struct {
	Name   string // origin display name (e.g. "vrooli")
	Binary string // exec.LookPath name or absolute path
	// Manifest is an optional repository-relative CLI manifest. When configured
	// and present, it is authoritative over an installed binary's --help output.
	Manifest string
}

// FilesystemDiscoverySource walks the repo's scenarios/ tree, reads
// cli/manifest.json when present, and falls back to invoking the scenario
// CLI binary with `--help` when not. Help-parse failures emit a single
// help-failed record so the scenario remains discoverable by name (per
// plan §11 — "never crash indexing").
type FilesystemDiscoverySource struct {
	RepoRoot      string
	HelpTimeout   time.Duration
	HelpBinaryEnv string        // optional override; when set, this env var holds the binary path
	ExternalCLIs  []ExternalCLI // non-scenario CLIs (e.g. vrooli) indexed alongside scenarios

	// MeasureSchema resolves proto param schemas for measure blocks. Optional:
	// when nil it defaults (lazily) to a descriptor reader rooted at RepoRoot.
	// Tests inject a stub to avoid touching the committed descriptor image.
	MeasureSchema manifestscan.SchemaSource

	mu        sync.Mutex
	helpCache map[string]helpCacheEntry // keyed by absolute binary path

	measureOnce sync.Once
	measureSrc  manifestscan.SchemaSource
}

// measureSchemaSource returns the configured SchemaSource, lazily defaulting to
// a descriptor reader on RepoRoot (which itself loads the image lazily, so a
// missing descriptor degrades gracefully rather than crashing indexing).
func (d *FilesystemDiscoverySource) measureSchemaSource() manifestscan.SchemaSource {
	if d.MeasureSchema != nil {
		return d.MeasureSchema
	}
	d.measureOnce.Do(func() {
		d.measureSrc = manifestscan.NewDescriptorSchemaReader(d.RepoRoot)
	})
	return d.measureSrc
}

// helpCacheEntry holds the parsed help tree for a binary at a given mtime.
// On reindex the entry is reused when the binary file has not changed since
// it was cached — avoids the recursive subprocess fan-out on every reindex.
type helpCacheEntry struct {
	mtime   time.Time
	origin  string
	records []CommandRecord
}

// NewFilesystemDiscoverySource returns a discovery source rooted at repoRoot.
func NewFilesystemDiscoverySource(repoRoot string) *FilesystemDiscoverySource {
	return &FilesystemDiscoverySource{
		RepoRoot:    repoRoot,
		HelpTimeout: 5 * time.Second,
	}
}

// ListExternalCLIs returns a copy of the configured ExternalCLIs slice.
// Returned slice is safe to mutate.
func (d *FilesystemDiscoverySource) ListExternalCLIs() []ExternalCLI {
	out := make([]ExternalCLI, len(d.ExternalCLIs))
	copy(out, d.ExternalCLIs)
	for _, resource := range d.resourceCLIs() {
		duplicate := false
		for _, configured := range out {
			if configured.Name == resource.Name {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, resource)
		}
	}
	return out
}

// resourceCLIs discovers resource-owned CLI roots from their declarations.
// Resources are not scenarios, but their installed CLIs are first-class
// Vrooli command surfaces and must participate in command-reference checks.
func (d *FilesystemDiscoverySource) resourceCLIs() []ExternalCLI {
	if strings.TrimSpace(d.RepoRoot) == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(d.RepoRoot, "resources"))
	if err != nil {
		return nil
	}
	var out []ExternalCLI
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(d.RepoRoot, "resources", entry.Name(), "resource.json")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var descriptor struct {
			CLI struct {
				Enabled bool   `json:"enabled"`
				Command string `json:"command"`
				Invoke  struct {
					Command string `json:"command"`
				} `json:"invoke"`
			} `json:"cli"`
		}
		if json.Unmarshal(data, &descriptor) != nil || !descriptor.CLI.Enabled {
			continue
		}
		command := strings.TrimSpace(descriptor.CLI.Command)
		if command == "" {
			command = strings.TrimSpace(descriptor.CLI.Invoke.Command)
		}
		if command == "" {
			continue
		}
		out = append(out, ExternalCLI{Name: command, Binary: command})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// DiscoverExternal reads a configured manifest when present; otherwise it
// walks the given CLI's --help tree and emits one CommandRecord per leaf.
func (d *FilesystemDiscoverySource) DiscoverExternal(ctx context.Context, cli ExternalCLI) ([]CommandRecord, error) {
	name := strings.TrimSpace(cli.Name)
	if name == "" {
		return nil, fmt.Errorf("external CLI name is required")
	}
	if records, found, err := d.discoverExternalManifest(cli); found || err != nil {
		return records, err
	}
	bin := strings.TrimSpace(cli.Binary)
	if bin == "" {
		bin = name
	}
	if resolved, err := exec.LookPath(bin); err == nil {
		bin = resolved
	} else {
		return []CommandRecord{{
			Origin:      name,
			Name:        name,
			FullPath:    name,
			Source:      SourceHelpFailed,
			Description: fmt.Sprintf("External CLI %s: binary %q not found on PATH; index entry is a stub.", name, cli.Binary),
		}}, nil
	}
	return d.parseHelpTreeCached(ctx, bin, name), nil
}

// RefreshOwner performs one bounded owner-specific command discovery pass for
// command-reference validation. It reuses the same manifest/help sources as
// ordinary discovery, but bypasses the process-lifetime help cache so a miss can
// be retried without executing the referenced command text itself.
func (d *FilesystemDiscoverySource) RefreshOwner(ctx context.Context, owner string) ([]CommandRecord, bool, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, false, nil
	}
	scenarios, err := d.ListScenarios(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, scenario := range scenarios {
		if scenario == owner {
			records, err := d.discoverFresh(ctx, owner)
			return records, true, err
		}
	}
	for _, cli := range d.ListExternalCLIs() {
		if cli.Name == owner {
			records, err := d.discoverExternalFresh(ctx, cli)
			return records, true, err
		}
	}
	return nil, false, nil
}

// ListScenarios returns every directory under scenarios/ in the repo.
func (d *FilesystemDiscoverySource) ListScenarios(_ context.Context) ([]string, error) {
	if strings.TrimSpace(d.RepoRoot) == "" {
		return nil, fmt.Errorf("repo root is required")
	}
	entries, err := os.ReadDir(filepath.Join(d.RepoRoot, "scenarios"))
	if err != nil {
		return nil, fmt.Errorf("read scenarios/: %w", err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// Discover returns the canonical command records for a single scenario.
// Manifest-first; help fallback only when no manifest exists.
func (d *FilesystemDiscoverySource) Discover(ctx context.Context, scenario string) ([]CommandRecord, error) {
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return nil, fmt.Errorf("scenario is required")
	}

	path, err := repocontract.ScenarioCLIManifestPath(d.RepoRoot, scenario)
	if err != nil {
		return nil, fmt.Errorf("resolve manifest path: %w", err)
	}

	raw, err := os.ReadFile(path)
	if err == nil {
		records, perr := parseManifestRecords(scenario, raw)
		if perr != nil {
			return nil, perr
		}
		attachMeasures(records, raw, d.measureSchemaSource())
		return records, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read manifest: %w", err)
	}

	return d.helpFallback(ctx, scenario), nil
}

func (d *FilesystemDiscoverySource) discoverFresh(ctx context.Context, scenario string) ([]CommandRecord, error) {
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return nil, fmt.Errorf("scenario is required")
	}

	path, err := repocontract.ScenarioCLIManifestPath(d.RepoRoot, scenario)
	if err != nil {
		return nil, fmt.Errorf("resolve manifest path: %w", err)
	}

	raw, err := os.ReadFile(path)
	if err == nil {
		records, perr := parseManifestRecords(scenario, raw)
		if perr != nil {
			return nil, perr
		}
		attachMeasures(records, raw, d.measureSchemaSource())
		return records, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read manifest: %w", err)
	}

	return d.helpFallbackFresh(ctx, scenario), nil
}

// attachMeasures parses the manifest's measure blocks and joins each onto its
// matching CommandRecord (by group+command). Best-effort: a parse failure or an
// unresolvable proto schema leaves the records untouched / the tier ungraded so
// indexing never crashes (plan §11).
func attachMeasures(records []CommandRecord, raw []byte, src manifestscan.SchemaSource) {
	parsed, err := manifestscan.Parse(raw)
	if err != nil || len(parsed.Commands) == 0 {
		return
	}
	byKey := make(map[string]int, len(records))
	for i := range records {
		byKey[records[i].Group+"\x00"+records[i].Name] = i
	}
	for _, cm := range parsed.Commands {
		idx, ok := byKey[cm.Group+"\x00"+cm.Command]
		if !ok {
			continue
		}
		records[idx].Measure = buildMeasureRecord(cm, src)
	}
}

// buildMeasureRecord projects a CommandMeasure into the discovery MeasureRecord.
// When assembly against the proto schema succeeds it carries the authoritative
// param schema + graded tier; otherwise it degrades to the manifest-authored
// params (names/annotations only) with an empty (ungraded) tier.
func buildMeasureRecord(cm manifestscan.CommandMeasure, src manifestscan.SchemaSource) *MeasureRecord {
	mr := &MeasureRecord{
		Name:       cm.MeasureName(),
		Domain:     cm.Domain,
		Intent:     cm.Measure.Intent,
		Questions:  cm.Measure.Questions,
		ResultKind: string(cm.Measure.Result.Kind),
		ValueField: cm.Measure.Result.ValueField,
		Unit:       cm.Measure.Result.Unit,
		Effect:     string(cm.Governance.Effect),
	}
	if decl, err := cm.Assemble(src); err == nil {
		mr.Tier = string(manifestscan.GradeTier(decl))
		for _, name := range decl.ParamNames() {
			p := decl.Params[name]
			mr.Params = append(mr.Params, MeasureParamRecord{
				Name:         p.Name,
				Type:         p.Type,
				Required:     p.Required,
				EnumValues:   p.EnumValues,
				Default:      p.Default,
				ValuesSource: p.ValuesSource,
			})
		}
		return mr
	}
	// Degraded: surface manifest-authored params so the command stays
	// discoverable; tier left empty (ungraded).
	names := make([]string, 0, len(cm.Measure.Params))
	for n := range cm.Measure.Params {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		mp := cm.Measure.Params[n]
		mr.Params = append(mr.Params, MeasureParamRecord{
			Name:         n,
			Type:         mp.Type,
			Default:      mp.Default,
			ValuesSource: mp.ValuesSource,
		})
	}
	return mr
}

func parseManifestRecords(scenario string, raw []byte) ([]CommandRecord, error) {
	m, err := cliapp.ParseManifest(raw)
	if err != nil {
		return nil, fmt.Errorf("parse manifest for %s: %w", scenario, err)
	}
	if m == nil {
		return nil, nil
	}
	records := make([]CommandRecord, 0, 16)
	for _, group := range m.Groups {
		records = appendManifestGroupRecords(records, scenario, group, nil, true)
	}
	for _, exception := range m.Exceptions {
		// Exceptions declare a live command path, but do not carry reliable
		// argument metadata; leave Args nil so validation returns partial.
		command := strings.TrimSpace(exception.Command)
		if command == "" {
			continue
		}
		parts := strings.Fields(command)
		records = append(records, CommandRecord{
			Origin:      scenario,
			Name:        parts[len(parts)-1],
			Description: strings.TrimSpace(exception.Reason),
			FullPath:    scenario + " " + strings.Join(parts, " "),
			Tags:        []string{"exception:" + strings.TrimSpace(exception.Class)},
			Source:      SourceManifest,
		})
	}
	records = dedupeManifestRecords(records)
	records = append(records, builtinCommandRecords(scenario)...)
	sort.Slice(records, func(i, j int) bool { return records[i].FullPath < records[j].FullPath })
	return records, nil
}

// Flat manifest groups can project the same command path more than once.
// Keep the most useful record deterministically so argument validation never
// depends on sort order. A record with a parsed argument schema wins, followed
// by the one carrying the richest flag/positional metadata.
func dedupeManifestRecords(records []CommandRecord) []CommandRecord {
	byPath := make(map[string]int, len(records))
	unique := make([]CommandRecord, 0, len(records))
	for _, record := range records {
		index, exists := byPath[record.FullPath]
		if !exists {
			byPath[record.FullPath] = len(unique)
			unique = append(unique, record)
			continue
		}
		if manifestRecordRichness(record) > manifestRecordRichness(unique[index]) {
			unique[index] = record
		}
	}
	return unique
}

func manifestRecordRichness(record CommandRecord) int {
	score := len(record.Flags) + len(record.Positionals)
	if record.Args != nil {
		score += 1_000
	}
	if record.Binding != "" {
		score += 100
	}
	return score
}

// appendManifestGroupRecords projects every declared leaf into the same
// space-separated command path used by the runtime help walker. Nested groups
// are accepted by cli-manifest/v1, so catalog discovery must retain their path
// and argument metadata instead of indexing only top-level commands.
func appendManifestGroupRecords(records []CommandRecord, scenario string, group cliapp.ManifestGroup, ancestors []string, topLevel bool) []CommandRecord {
	name := strings.TrimSpace(group.Name)
	pathParts := append([]string(nil), ancestors...)
	if !group.Flat && name != "" {
		pathParts = append(pathParts, name)
	}
	groupPath := strings.Join(pathParts, " ")
	groupDesc := strings.TrimSpace(group.Description)

	for _, cmd := range group.Commands {
		commandName := strings.TrimSpace(cmd.Name)
		commandGroupPath := groupPath
		if topLevel && len(group.Commands) == 1 && name == commandName {
			// Preserve the pre-flat manifest compatibility rule: a sole command
			// whose name repeats the group is a root leaf, not a doubled path.
			commandGroupPath = ""
		}
		rec := CommandRecord{
			Origin:      scenario,
			Group:       commandGroupPath,
			Name:        commandName,
			Description: strings.TrimSpace(cmd.Description),
			Source:      SourceManifest,
		}
		// Fold the nearest group's prose into the leaf (same rule as the --help
		// path: dropped when empty or a pure repeat of the leaf desc).
		rec.GroupDescription = cliruntime.GroupContext(groupDesc, rec.Description)
		if topLevel {
			rec.FullPath = canonicalManifestFullPath(scenario, name, commandName, group.Flat, len(group.Commands))
		} else {
			commandPath := commandGroupPath
			if commandPath != "" {
				commandPath += " " + commandName
			} else {
				commandPath = commandName
			}
			rec.FullPath = canonicalFullPath(scenario, "", commandPath)
		}

		for _, f := range cmd.Flags {
			if flagName := strings.TrimSpace(f.Name); flagName != "" {
				rec.Flags = append(rec.Flags, flagName)
			}
		}
		for _, p := range cmd.Positionals {
			if positionalName := strings.TrimSpace(p.Name); positionalName != "" {
				rec.Positionals = append(rec.Positionals, positionalName)
			}
		}

		if svc := strings.TrimSpace(cmd.Binding.Service); svc != "" {
			rec.Binding = svc + "." + strings.TrimSpace(cmd.Binding.Method)
		}
		if args, err := cliapp.ManifestArgs(cmd); err == nil {
			rec.Args = &args
		}

		rec.Tags = composeTags(commandGroupPath, cmd)
		records = append(records, rec)
	}
	for _, child := range group.Groups {
		records = appendManifestGroupRecords(records, scenario, child, pathParts, false)
	}
	return records
}

func builtinCommandRecords(scenario string) []CommandRecord {
	return []CommandRecord{
		{
			Origin:      scenario,
			Name:        "status",
			FullPath:    canonicalFullPath(scenario, "", "status"),
			Description: "Check API health.",
			Source:      SourceBuiltin,
			Tags:        []string{"builtin", "effect:read", "run-eligible"},
		},
		{
			Origin:      scenario,
			Name:        "configure",
			FullPath:    canonicalFullPath(scenario, "", "configure"),
			Description: "View or update CLI settings.",
			Source:      SourceBuiltin,
			Tags:        []string{"builtin", "effect:read"},
		},
	}
}

func composeTags(group string, cmd cliapp.ManifestCommand) []string {
	tags := make([]string, 0, 4)
	if group != "" {
		tags = append(tags, group)
	}
	if eff := strings.TrimSpace(cmd.Governance.Effect); eff != "" {
		tags = append(tags, "effect:"+eff)
	}
	if cmd.Governance.RunEligible {
		tags = append(tags, "run-eligible")
	}
	return tags
}

func canonicalFullPath(scenario, group, name string) string {
	parts := []string{scenario}
	if group != "" {
		parts = append(parts, group)
	}
	if name != "" {
		parts = append(parts, name)
	}
	return strings.Join(parts, " ")
}

func canonicalManifestFullPath(scenario, group, name string, flat bool, commandCount int) string {
	// The fallback repairs manifests authored before flat was explicit: a
	// one-command group repeating its own name can only dispatch as a flat leaf.
	if flat || (commandCount == 1 && group == name) {
		group = ""
	}
	return canonicalFullPath(scenario, group, name)
}

// helpFallback walks the CLI's `--help` tree recursively and emits one
// CommandRecord per leaf command. On any failure (binary missing, exec
// error, unparseable output) a single Source=help-failed stub is emitted so
// the CLI remains discoverable by name.
func (d *FilesystemDiscoverySource) helpFallback(ctx context.Context, origin string) []CommandRecord {
	bin := d.resolveBinary(origin)
	if bin == "" {
		return []CommandRecord{{
			Origin:      origin,
			Name:        origin,
			FullPath:    origin,
			Source:      SourceHelpFailed,
			Description: fmt.Sprintf("Scenario %s has no CLI manifest and no binary on PATH; index entry is a stub.", origin),
		}}
	}
	return d.parseHelpTreeCached(ctx, bin, origin)
}

func (d *FilesystemDiscoverySource) helpFallbackFresh(ctx context.Context, origin string) []CommandRecord {
	bin := d.resolveBinary(origin)
	if bin == "" {
		return []CommandRecord{{
			Origin:      origin,
			Name:        origin,
			FullPath:    origin,
			Source:      SourceHelpFailed,
			Description: fmt.Sprintf("Scenario %s has no CLI manifest and no binary on PATH; index entry is a stub.", origin),
		}}
	}
	return d.parseHelpTreeFresh(ctx, bin, origin)
}

func (d *FilesystemDiscoverySource) discoverExternalFresh(ctx context.Context, cli ExternalCLI) ([]CommandRecord, error) {
	name := strings.TrimSpace(cli.Name)
	if name == "" {
		return nil, fmt.Errorf("external CLI name is required")
	}
	if records, found, err := d.discoverExternalManifest(cli); found || err != nil {
		return records, err
	}
	bin := strings.TrimSpace(cli.Binary)
	if bin == "" {
		bin = name
	}
	if resolved, err := exec.LookPath(bin); err == nil {
		bin = resolved
	} else {
		return []CommandRecord{{
			Origin:      name,
			Name:        name,
			FullPath:    name,
			Source:      SourceHelpFailed,
			Description: fmt.Sprintf("External CLI %s: binary %q not found on PATH; index entry is a stub.", name, cli.Binary),
		}}, nil
	}
	return d.parseHelpTreeFresh(ctx, bin, name), nil
}

// discoverExternalManifest returns manifest records when cli.Manifest names a
// readable file. A missing optional file falls back to runtime help; malformed
// or unreadable files are surfaced so catalog discovery cannot silently hide a
// broken authoritative command contract.
func (d *FilesystemDiscoverySource) discoverExternalManifest(cli ExternalCLI) ([]CommandRecord, bool, error) {
	rel := strings.TrimSpace(cli.Manifest)
	if rel == "" {
		return nil, false, nil
	}
	if filepath.IsAbs(rel) || filepath.Clean(rel) == ".." || strings.HasPrefix(filepath.Clean(rel), ".."+string(filepath.Separator)) {
		return nil, true, fmt.Errorf("external CLI manifest path must stay inside the repository")
	}
	path := filepath.Join(d.RepoRoot, rel)
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, fmt.Errorf("read external CLI manifest: %w", err)
	}
	records, err := parseManifestRecords(strings.TrimSpace(cli.Name), raw)
	if err != nil {
		return nil, true, err
	}
	attachMeasures(records, raw, d.measureSchemaSource())
	return records, true, nil
}

// parseHelpTreeCached returns the help-derived CommandRecords for bin,
// reusing a cached parse when the binary's mtime is unchanged. The cache
// lives for the lifetime of the FilesystemDiscoverySource (typically the
// process lifetime).
func (d *FilesystemDiscoverySource) parseHelpTreeCached(ctx context.Context, bin, origin string) []CommandRecord {
	mtime, ok := binaryMtime(bin)
	if ok {
		d.mu.Lock()
		entry, hit := d.helpCache[bin]
		d.mu.Unlock()
		if hit && entry.mtime.Equal(mtime) && entry.origin == origin {
			return cloneRecords(entry.records)
		}
	}

	records := commandRecordsFromRuntime(cliruntime.ParseHelpTree(
		ctx,
		cliruntime.ExecRunner(d.HelpTimeout),
		bin,
		cliruntime.HelpTreeOptions{Origin: origin, MaxDepth: cliruntime.DefaultHelpMaxDepth},
	))

	if ok {
		d.mu.Lock()
		if d.helpCache == nil {
			d.helpCache = make(map[string]helpCacheEntry)
		}
		d.helpCache[bin] = helpCacheEntry{mtime: mtime, origin: origin, records: cloneRecords(records)}
		d.mu.Unlock()
	}
	return records
}

func (d *FilesystemDiscoverySource) parseHelpTreeFresh(ctx context.Context, bin, origin string) []CommandRecord {
	records := commandRecordsFromRuntime(cliruntime.ParseHelpTree(
		ctx,
		cliruntime.ExecRunner(d.HelpTimeout),
		bin,
		cliruntime.HelpTreeOptions{Origin: origin, MaxDepth: cliruntime.DefaultHelpMaxDepth},
	))
	if mtime, ok := binaryMtime(bin); ok {
		d.mu.Lock()
		if d.helpCache == nil {
			d.helpCache = make(map[string]helpCacheEntry)
		}
		d.helpCache[bin] = helpCacheEntry{mtime: mtime, origin: origin, records: cloneRecords(records)}
		d.mu.Unlock()
	}
	return records
}

func binaryMtime(bin string) (time.Time, bool) {
	info, err := os.Stat(bin)
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

func cloneRecords(in []CommandRecord) []CommandRecord {
	out := make([]CommandRecord, len(in))
	copy(out, in)
	return out
}

// commandRecordsFromRuntime projects the shared cliruntime.Command leaves
// (binary resolution + help-tree walk live in internal/cliruntime, shared with
// the manifest-validation runtime probe) onto aisearch's richer CommandRecord.
// The help path sets only these fields; flags/positionals/tags/measures are
// manifest-only and layered elsewhere.
func commandRecordsFromRuntime(cmds []cliruntime.Command) []CommandRecord {
	out := make([]CommandRecord, len(cmds))
	for i, c := range cmds {
		out[i] = CommandRecord{
			Origin:           c.Origin,
			Group:            c.Group,
			Name:             c.Name,
			FullPath:         c.FullPath,
			Description:      c.Description,
			GroupDescription: c.GroupDescription,
			Source:           c.Source,
		}
	}
	return out
}

func (d *FilesystemDiscoverySource) resolveBinary(scenario string) string {
	return cliruntime.ResolveBinary(scenario, d.HelpBinaryEnv)
}
