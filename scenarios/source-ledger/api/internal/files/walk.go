package files

import (
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Entry is one indexable file found by a walk (stat only, no content read).
type Entry struct {
	Path      string // corpus-relative, slash-separated
	Size      int64
	MtimeNS   int64
	ChangedNS int64 // inode change time: moves with any content write, even when mtime is restored
	Kind      Kind
	Topic     string
	Feed      string
	MaxBytes  int64
}

// Truncated reports whether only part of the file is read and indexed.
func (e Entry) Truncated() bool { return e.Size > e.MaxBytes }

// WalkStats counts what a walk left out or cut short, so coverage is visible.
type WalkStats struct {
	Private      int // files matching a private glob (operator conversations, personal data)
	Excluded     int // files matching an exclude glob
	Summarised   int // files in run-depth, dataset or code folders that only index summaries
	OversizeJSON int // .json files over max_json_kb
	Truncated    int // indexed files longer than max_file_kb (head, or tail for logs, kept)
}

// WalkResult is one walk: the indexable files, what was left out, and the
// problems met (unreadable folders, malformed feeds.json).
type WalkResult struct {
	Entries  []Entry
	Stats    WalkStats
	Problems []string
}

// Walk lists indexable files under root or one topic. A broken policy
// withholds its entire subtree, including summaries, until it is readable.
func Walk(root, topic string) WalkResult {
	return walk(context.Background(), root, topic)
}

func walk(ctx context.Context, root, topic string) WalkResult {
	// Enter through both ancestors so scoped and full walks enforce
	// identical visibility rules, including symlinks and code markers.
	var selected walkSelection
	if topic != "" {
		selected = walkSelection{"": {"topics": os.ModeDir}, "topics": {topic: os.ModeDir}}
	}
	return walkSelected(ctx, root, selected)
}

func walkSelected(ctx context.Context, root string, selected walkSelection) WalkResult {
	w := walker{selected: selected, ctx: ctx, workers: make(chan struct{}, runtime.GOMAXPROCS(0)-1), root: root, topics: map[string]Policy{}, broken: map[string]bool{}}
	rootPolicy, err := loadPolicy(root, DefaultPolicy())
	if err != nil {
		return WalkResult{Problems: []string{err.Error() + " (corpus withheld until policy is readable)"}}
	}
	w.rootPolicy = rootPolicy
	w.dir("", false)
	w.collect()
	sort.Slice(w.entries, func(i, j int) bool { return w.entries[i].Path < w.entries[j].Path })
	sort.Strings(w.problems)
	w.problems = slices.Compact(w.problems) // forked walkers report a broken topic policy once each
	return WalkResult{Entries: w.entries, Stats: w.stats, Problems: w.problems}
}

func (s *WalkStats) add(o WalkStats) {
	s.Private += o.Private
	s.Excluded += o.Excluded
	s.Summarised += o.Summarised
	s.OversizeJSON += o.OversizeJSON
	s.Truncated += o.Truncated
}

// collect waits for forked sub-walkers and merges their results.
func (w *walker) collect() {
	w.wg.Wait()
	for _, c := range w.children {
		c.collect()
		w.entries = append(w.entries, c.entries...)
		w.problems = append(w.problems, c.problems...)
		w.stats.add(c.stats)
	}
}

// forkPoint reports whether rel is walked in its own goroutine: each
// top-level folder, each topic and each run. Sub-walkers share no mutable
// state; a forked topic or run reloads its (read-only) policy.
func forkPoint(rel string) bool {
	parts := strings.Split(rel, "/")
	switch {
	case len(parts) == 1:
		return rel != "topics" && rel != ""
	case parts[0] != "topics":
		return false
	case len(parts) == 2:
		return true
	default:
		return len(parts) == 4 && parts[2] == "runs"
	}
}

// fork walks rel in its own goroutine when it is a fork point, which keeps
// a large corpus walk short.
func (w *walker) fork(rel string, inherited bool) bool {
	if !forkPoint(rel) {
		return false
	}
	// Never wait for a child slot while holding one. Saturated walks
	// continue in the current goroutine with the same policy.
	select {
	case w.workers <- struct{}{}:
	default:
		return false
	}
	c := &walker{selected: w.selected, ctx: w.ctx, workers: w.workers, root: w.root, rootPolicy: w.rootPolicy, topics: map[string]Policy{}, broken: map[string]bool{}}
	w.children = append(w.children, c)
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer func() { <-w.workers }()
		c.dir(rel, inherited)
	}()
	return true
}

type walker struct {
	selected   walkSelection
	root       string
	rootPolicy Policy
	topics     map[string]Policy
	broken     map[string]bool // topics whose feeds.json is malformed
	entries    []Entry
	stats      WalkStats
	problems   []string
	ctx        context.Context
	workers    chan struct{}
	children   []*walker
	wg         sync.WaitGroup
}

// topicOf splits a corpus path into its topic and the topic-relative rest.
func topicOf(rel string) (string, string) {
	parts := strings.SplitN(rel, "/", 3)
	if len(parts) >= 2 && parts[0] == "topics" {
		if len(parts) == 2 {
			return parts[1], ""
		}
		return parts[1], parts[2]
	}
	return "", rel
}

func (w *walker) policyFor(topic string) Policy {
	if topic == "" {
		return w.rootPolicy
	}
	if p, ok := w.topics[topic]; ok {
		return p
	}
	p, err := loadPolicy(filepath.Join(w.root, "topics", topic), w.rootPolicy)
	if err != nil {
		w.problems = append(w.problems, err.Error()+" (topic withheld until policy is readable)")
		p = w.rootPolicy.limits()
		w.broken[topic] = true
	}
	w.topics[topic] = p
	return p
}

func (w *walker) excluded(rel string) bool {
	if anyMatch(w.rootPolicy.Exclude, rel) {
		return true
	}
	topic, inner := topicOf(rel)
	return topic != "" && inner != "" && anyMatch(w.policyFor(topic).Exclude, inner)
}

// private reports whether rel matches the private class in force: the
// topic's own list when its feeds.json sets one, else the corpus list.
func (w *walker) private(rel string) bool {
	topic, inner := topicOf(rel)
	if topic != "" && inner != "" {
		if p := w.policyFor(topic).Private; p != nil {
			return anyMatch(*p, inner)
		}
	}
	globs := DefaultPrivate
	if w.rootPolicy.Private != nil {
		globs = *w.rootPolicy.Private
	}
	return anyMatch(globs, rel)
}

func (w *walker) included(rel string) bool {
	if anyMatch(w.rootPolicy.Include, rel) {
		return true
	}
	topic, inner := topicOf(rel)
	return topic != "" && inner != "" && anyMatch(w.policyFor(topic).Include, inner)
}

func (w *walker) mayInclude(rel string) bool {
	for _, g := range w.rootPolicy.Include {
		if mayContain(g, rel) {
			return true
		}
	}
	topic, inner := topicOf(rel)
	if topic == "" || inner == "" {
		return false
	}
	for _, g := range w.policyFor(topic).Include {
		if mayContain(g, inner) {
			return true
		}
	}
	return false
}

// runDepth is the number of folders below runs/<run>/ that rel sits at, or
// -1 when rel is not inside a run.
func runDepth(rel string) int {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == "runs" && i+1 < len(parts) {
			return len(parts) - (i + 2)
		}
	}
	return -1
}

// dir indexes one folder. inherited is true below a run-depth or dataset
// folder: such subtrees are still entered, but only their README, INDEX
// and SUMMARY files (and Include matches) are indexed. Code trees and
// pruned folders are not entered at all.
func (w *walker) dir(rel string, inherited bool) {
	if w.ctx.Err() != nil {
		return
	}
	topic, _ := topicOf(rel)
	policy := w.policyFor(topic)
	if w.broken[topic] {
		return
	}
	listing, err := w.scan(rel)
	if err != nil {
		if w.ctx.Err() == nil {
			w.problems = append(w.problems, "unreadable folder: "+rel)
		}
		return
	}
	summarised := inherited || listing.code || summarises(rel, policy, listing.indexable)
	for _, item := range listing.files {
		if w.ctx.Err() != nil {
			return
		}
		child := path.Join(rel, item.Name())
		if !w.skipped(child, summarised) {
			w.add(item, child, topic, policy)
		}
	}
	for _, name := range listing.dirs {
		if w.ctx.Err() != nil {
			return
		}
		child := path.Join(rel, name)
		if w.enters(child, listing.code) && !w.fork(child, summarised) {
			w.dir(child, summarised)
		}
	}
}

func summarises(rel string, policy Policy, files int) bool {
	return files > policy.DatasetFiles || runDepth(rel) >= policy.RunDepth
}

// enters reports whether the walk descends into a folder: never into an
// excluded one, and into a code tree's subfolders only where an include rule
// could match.
func (w *walker) enters(child string, code bool) bool {
	return !w.excluded(child) && (!code || w.mayInclude(child))
}

// A missing directory key allows all its children. Selected names must also match the expected type.
type walkSelection map[string]map[string]os.FileMode

type directoryListing struct {
	files     []os.DirEntry
	dirs      []string
	indexable int
	code      bool
}

// Only the final entries and problems need sorting. Scan in bounded batches
// and retain selected children, but apply code and dataset rules to the whole
// directory. A sibling can change whether a cited file is visible.
func (w *walker) scan(rel string) (listing directoryListing, err error) {
	selected := w.selected[rel]
	dir, err := os.Open(filepath.Join(w.root, filepath.FromSlash(rel)))
	if err != nil {
		return
	}
	defer dir.Close()
	for {
		if err = w.ctx.Err(); err != nil {
			return
		}
		var items []os.DirEntry
		items, err = dir.ReadDir(256)
		for _, item := range items {
			name := item.Name()
			listing.code = listing.code || rel != "" && slices.Contains(codeMarkers, name)
			expected, listed := selected[name]
			keep := selected == nil || (listed && expected == item.Type())
			switch {
			case item.Type()&os.ModeSymlink != 0:
			case item.IsDir():
				if keep && !prunedDirs[name] && !strings.HasPrefix(name, ".") {
					listing.dirs = append(listing.dirs, name)
				}
			case item.Type().IsRegular() && name != PolicyFile && kindOf(name) != "":
				listing.indexable++
				if keep {
					listing.files = append(listing.files, item)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			return
		}
	}
}

func kindOf(name string) Kind { return kindByExt[strings.ToLower(filepath.Ext(name))] }

// skipped counts and reports a file that policy keeps out of the index.
func (w *walker) skipped(child string, summarised bool) bool {
	switch {
	case w.private(child):
		w.stats.Private++
	case w.excluded(child):
		w.stats.Excluded++
	case summarised && !summaryFile(path.Base(child)) && !w.included(child):
		w.stats.Summarised++
	default:
		return false
	}
	return true
}

// add records one indexable file, counting oversize JSON (skipped) and files
// that will be cut short.
func (w *walker) add(item os.DirEntry, child, topic string, policy Policy) {
	info, err := item.Info()
	if err != nil {
		return
	}
	kind := kindOf(item.Name())
	if kind == KindJSON && info.Size() > int64(policy.MaxJSONKB)*1024 {
		w.stats.OversizeJSON++
		return
	}
	e := Entry{
		Path: child, Size: info.Size(), MtimeNS: info.ModTime().UnixNano(), ChangedNS: changeTime(info),
		Kind: kind, Topic: topic, Feed: w.feedOf(child), MaxBytes: int64(policy.MaxFileKB) * 1024,
	}
	if e.Truncated() {
		w.stats.Truncated++
	}
	w.entries = append(w.entries, e)
}

// feedOf names the feed a file belongs to: a topic feeds.json feed if one
// matches, else the file's top folder inside its topic ("(root)" for files
// directly in the topic or corpus root).
func (w *walker) feedOf(rel string) string {
	topic, inner := topicOf(rel)
	if topic == "" {
		inner = rel
	} else {
		feeds := w.policyFor(topic).Feeds
		names := make([]string, 0, len(feeds))
		for name := range feeds {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if anyMatch(feeds[name], inner) {
				return name
			}
		}
	}
	if i := strings.Index(inner, "/"); i > 0 {
		return inner[:i]
	}
	return "(root)"
}
