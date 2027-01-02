package releasedesk

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SnapshotFormat versions the stored snapshot shape and fact rules. A change
// in fact extraction bumps it so cached snapshots are rebuilt, never misread.
const SnapshotFormat = 2

const (
	maxDiffBytes = 256 << 20
	maxLogBytes  = 256 << 20
	maxTreeBytes = 128 << 20
	maxBlobBytes = 256 << 10
)

type Pin struct {
	Ref     string `json:"ref"`
	Commit  string `json:"commit"`
	Version string `json:"version,omitempty"`
}

type FileChange struct {
	Path    string `json:"p"`
	OldPath string `json:"o,omitempty"`
	Status  string `json:"s"`
	OldBlob string `json:"ob,omitempty"`
	NewBlob string `json:"nb,omitempty"`
	Added   int64  `json:"a,omitempty"`
	Removed int64  `json:"r,omitempty"`
	Binary  bool   `json:"b,omitempty"`
}

type Commit struct {
	SHA        string   `json:"h"`
	Title      string   `json:"t"`
	Author     string   `json:"a"`
	AuthoredAt string   `json:"d"`
	HasBody    bool     `json:"b,omitempty"`
	Merge      bool     `json:"m,omitempty"`
	Areas      []string `json:"ar,omitempty"`
}

type CountDelta struct {
	Before  int      `json:"before"`
	After   int      `json:"after"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

type DocDelta struct {
	Path            string   `json:"path"`
	Change          string   `json:"change"`
	Tagline         string   `json:"tagline,omitempty"`
	HeadingsAdded   []string `json:"headings_added,omitempty"`
	HeadingsRemoved []string `json:"headings_removed,omitempty"`
	Excerpt         string   `json:"excerpt,omitempty"`
	LinesAdded      int      `json:"lines_added,omitempty"`
	LinesRemoved    int      `json:"lines_removed,omitempty"`
}

type Series struct {
	Title              string `json:"title"`
	Count              int    `json:"count"`
	FirstCommit        string `json:"first_commit"`
	LastCommit         string `json:"last_commit"`
	FirstAt            string `json:"first_at"`
	LastAt             string `json:"last_at"`
	WithoutDescription int    `json:"without_description"`
}

type ActivityBucket struct {
	WeekStart string `json:"week_start"`
	Commits   int    `json:"commits"`
}

type Facts struct {
	FilesAdded         int              `json:"files_added"`
	FilesModified      int              `json:"files_modified"`
	FilesDeleted       int              `json:"files_deleted"`
	FilesRenamed       int              `json:"files_renamed"`
	LinesAdded         int64            `json:"lines_added"`
	LinesRemoved       int64            `json:"lines_removed"`
	Commits            int              `json:"commits"`
	WithoutDescription int              `json:"without_description"`
	CLICommands        CountDelta       `json:"cli_commands"`
	APIMethods         CountDelta       `json:"api_methods"`
	UIPages            CountDelta       `json:"ui_pages"`
	Tests              CountDelta       `json:"tests"`
	Readme             DocDelta         `json:"readme"`
	PRD                DocDelta         `json:"prd"`
	Series             []Series         `json:"series,omitempty"`
	Activity           []ActivityBucket `json:"activity,omitempty"`
	FirstCommitAt      string           `json:"first_commit_at,omitempty"`
	LastCommitAt       string           `json:"last_commit_at,omitempty"`
	Omissions          []string         `json:"omissions,omitempty"`
}

type Area struct {
	Key         string       `json:"key"`
	Path        string       `json:"path"`
	Label       string       `json:"label"`
	Kind        string       `json:"kind"`
	Change      string       `json:"change"`
	Files       []FileChange `json:"files"`
	Commits     []int        `json:"commits,omitempty"`
	Facts       Facts        `json:"facts"`
	Fingerprint string       `json:"fingerprint"`
	Impact      int64        `json:"impact"`
}

type Totals struct {
	Commits            int   `json:"commits"`
	Areas              int   `json:"areas"`
	NewAreas           int   `json:"new_areas"`
	ChangedAreas       int   `json:"changed_areas"`
	RemovedAreas       int   `json:"removed_areas"`
	FilesChanged       int   `json:"files_changed"`
	LinesAdded         int64 `json:"lines_added"`
	LinesRemoved       int64 `json:"lines_removed"`
	WithoutDescription int   `json:"without_description"`
	Behind             int   `json:"behind"`
}

type Snapshot struct {
	Format       int            `json:"format"`
	RepositoryID string         `json:"repository_id"`
	Base         Pin            `json:"base"`
	Head         Pin            `json:"head"`
	MergeBase    string         `json:"merge_base"`
	MergeState   string         `json:"merge_state"`
	MergeDetail  string         `json:"merge_detail"`
	Totals       Totals         `json:"totals"`
	Areas        []Area         `json:"areas"`
	Commits      []Commit       `json:"commits"`
	BuiltAt      time.Time      `json:"built_at"`
	Millis       int64          `json:"millis"`
	Omissions    []string       `json:"omissions,omitempty"`
	Rules        AreaRules      `json:"rules"`
	Style        []StyleExample `json:"style,omitempty"`
}

// AreaByKey returns the area with key, if present.
func (s *Snapshot) AreaByKey(key string) (*Area, bool) {
	for i := range s.Areas {
		if s.Areas[i].Key == key {
			return &s.Areas[i], true
		}
	}
	return nil, false
}

// Builder reads both pinned commits and assembles a snapshot without AI.
type Builder struct {
	Git GitReader
	Now func() time.Time
}

// ResolveRef pins a ref to a full commit ID. It reads local refs only.
func ResolveRef(ctx context.Context, git GitReader, dir, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n\x00") {
		return "", fmt.Errorf("invalid ref %q", ref)
	}
	out, err := git.Read(ctx, dir, nil, 4096, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("ref %q does not name a local commit", ref)
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) < 40 {
		return "", fmt.Errorf("ref %q resolved to an unexpected identity", ref)
	}
	return sha, nil
}

// Build pins base and head (already resolved to commit IDs) and computes the
// net change head adds over their merge base.
func (b Builder) Build(ctx context.Context, repoID, dir string, base, head Pin) (*Snapshot, error) {
	now := time.Now
	if b.Now != nil {
		now = b.Now
	}
	started := now()
	snap := &Snapshot{Format: SnapshotFormat, RepositoryID: repoID, Base: base, Head: head, BuiltAt: started.UTC()}
	if err := b.resolveRange(ctx, dir, snap); err != nil {
		return nil, err
	}
	changes, err := b.netChanges(ctx, dir, snap)
	if err != nil {
		return nil, err
	}
	baseTree, err := readTree(ctx, b.Git, dir, snap.MergeBase)
	if err != nil {
		return nil, err
	}
	headTree, err := readTree(ctx, b.Git, dir, head.Commit)
	if err != nil {
		return nil, err
	}
	rules := b.readContracts(ctx, dir, baseTree, headTree)
	snap.Rules = rules
	snap.Style = learnStyle(ctx, b.Git, dir, headTree)
	resolver := NewResolver(rules, func(p string) bool { return baseTree.has(p) || headTree.has(p) })

	commits, err := b.commits(ctx, dir, snap.MergeBase, head.Commit, resolver)
	if err != nil {
		return nil, err
	}
	snap.Commits = commits

	areas, order := indexChangedAreas(changes, resolver, snap.Commits)
	b.addAreaFacts(ctx, dir, snap, areas, order, baseTree, headTree)
	snap.finishTotals()
	snap.Millis = now().Sub(started).Milliseconds()
	return snap, nil
}

func (b Builder) count(ctx context.Context, dir, rangeSpec string) (int, error) {
	out, err := b.Git.Read(ctx, dir, nil, 64, "rev-list", "--count", rangeSpec)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// version names the release at a commit from the nearest reachable tag. A
// missing tag is not an error; the desk then suggests from release files.
func (b Builder) version(ctx context.Context, dir, commit string) string {
	out, err := b.Git.Read(ctx, dir, nil, 512, "describe", "--tags", "--abbrev=0", "--match", "v[0-9]*", commit)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (b Builder) resolveRange(ctx context.Context, dir string, snap *Snapshot) error {
	base, head := snap.Base, snap.Head
	mb, err := b.Git.Read(ctx, dir, nil, 4096, "merge-base", base.Commit, head.Commit)
	if err != nil {
		return fmt.Errorf("the two refs share no history: %w", err)
	}
	snap.MergeBase = strings.TrimSpace(string(mb))
	if snap.Totals.Commits, err = b.count(ctx, dir, snap.MergeBase+".."+head.Commit); err != nil {
		return err
	}
	if snap.Totals.Behind, err = b.count(ctx, dir, head.Commit+".."+base.Commit); err != nil {
		return err
	}
	if snap.MergeBase == base.Commit {
		snap.MergeState = "fast_forward"
		snap.MergeDetail = "Merges cleanly: " + base.Ref + " is an ancestor of " + head.Ref + "."
	} else {
		snap.MergeState = "diverged"
		snap.MergeDetail = fmt.Sprintf("%s has %d commits that %s lacks; the merge needs a merge commit and conflicts were not checked.", base.Ref, snap.Totals.Behind, head.Ref)
	}
	snap.Base.Version = b.version(ctx, dir, base.Commit)
	snap.Head.Version = b.version(ctx, dir, head.Commit)

	return nil
}

func (b Builder) netChanges(ctx context.Context, dir string, snap *Snapshot) ([]FileChange, error) {
	raw, err := b.Git.Read(ctx, dir, nil, maxDiffBytes, "diff", "--raw", "-z", "-M", "--no-abbrev", "--no-ext-diff", "--no-textconv", snap.MergeBase, snap.Head.Commit)
	if err != nil {
		return nil, err
	}
	changes := parseRawDiff(raw)
	numstat, err := b.Git.Read(ctx, dir, nil, maxDiffBytes, "diff", "--numstat", "-z", "-M", "--no-ext-diff", "--no-textconv", snap.MergeBase, snap.Head.Commit)
	if err != nil {
		return nil, err
	}
	applyNumstat(changes, numstat)

	return changes, nil
}

// Classify areas by the head revision, but read each revision's manifests
// where its own contract puts them. The worktree can be on another branch.
func (b Builder) readContracts(ctx context.Context, dir string, base, head *treeIndex) AreaRules {
	const file = ".vrooli/repo-contract.json"
	var ids []string
	for _, tree := range []*treeIndex{base, head} {
		if id, ok := tree.blobs[file]; ok && tree.sizes[file] <= maxBlobBytes {
			ids = append(ids, id)
		}
	}
	data, _ := readBlobs(ctx, b.Git, dir, ids)
	for _, tree := range []*treeIndex{base, head} {
		var contract pinnedContract
		if json.Unmarshal(data[tree.blobs[file]], &contract) != nil {
			contract = pinnedContract{}
		}
		tree.cliManifest = contract.cliManifest()
		if tree == head {
			if rules, ok := contract.areaRules(); ok {
				return rules
			}
		}
	}
	return DefaultAreaRules()
}

func indexChangedAreas(changes []FileChange, resolver *Resolver, commits []Commit) (map[string]*Area, []string) {
	areas := map[string]*Area{}
	order := []string{}
	for _, change := range changes {
		ref := resolver.Resolve(change.Path)
		area := areas[ref.Key]
		if area == nil {
			area = &Area{Key: ref.Key, Path: ref.Path, Label: ref.Label, Kind: ref.Kind}
			areas[ref.Key] = area
			order = append(order, ref.Key)
		}
		area.Files = append(area.Files, change)
		if change.OldPath != "" {
			// A rename across areas also touches the source area.
			if old := resolver.Resolve(change.OldPath); old.Key != ref.Key && areas[old.Key] == nil {
				areas[old.Key] = &Area{Key: old.Key, Path: old.Path, Label: old.Label, Kind: old.Kind}
				order = append(order, old.Key)
			}
		}
	}
	for i, c := range commits {
		for _, key := range c.Areas {
			if area := areas[key]; area != nil {
				area.Commits = append(area.Commits, i)
			}
		}
	}

	return areas, order
}

func (b Builder) addAreaFacts(ctx context.Context, dir string, snap *Snapshot, areas map[string]*Area, order []string, baseTree, headTree *treeIndex) {
	existsAt := func(tree *treeIndex, areaPath string) bool {
		if areaPath == "." {
			return true
		}
		return tree.hasPrefix(areaPath + "/")
	}
	extractor := factExtractor{git: b.Git, dir: dir, base: baseTree, head: headTree, snap: snap}
	if err := extractor.prefetch(ctx, areas); err != nil {
		snap.Omissions = append(snap.Omissions, "document and manifest reads were incomplete: "+err.Error())
	}
	for _, key := range order {
		area := areas[key]
		inBase, inHead := existsAt(baseTree, area.Path), existsAt(headTree, area.Path)
		switch {
		case !inBase && inHead:
			area.Change = "new"
		case inBase && !inHead:
			area.Change = "removed"
		default:
			area.Change = "changed"
		}
		sort.Slice(area.Files, func(i, j int) bool { return area.Files[i].Path < area.Files[j].Path })
		area.Fingerprint = fingerprint(area.Files)
		extractor.facts(area)
		area.Impact = area.Facts.LinesAdded + area.Facts.LinesRemoved + int64(10*len(area.Files)) + int64(25*len(area.Commits))
		snap.Areas = append(snap.Areas, *area)
		snap.Totals.addArea(area)
	}
}

func (snap *Snapshot) finishTotals() {
	sort.SliceStable(snap.Areas, func(i, j int) bool {
		if snap.Areas[i].Impact != snap.Areas[j].Impact {
			return snap.Areas[i].Impact > snap.Areas[j].Impact
		}
		return snap.Areas[i].Key < snap.Areas[j].Key
	})
	snap.Totals.Areas = len(snap.Areas)
	for _, c := range snap.Commits {
		if !c.HasBody && !c.Merge {
			snap.Totals.WithoutDescription++
		}
	}
}

func (totals *Totals) addArea(area *Area) {
	totals.FilesChanged += len(area.Files)
	totals.LinesAdded += area.Facts.LinesAdded
	totals.LinesRemoved += area.Facts.LinesRemoved
	switch area.Change {
	case "new":
		totals.NewAreas++
	case "removed":
		totals.RemovedAreas++
	default:
		totals.ChangedAreas++
	}
}
