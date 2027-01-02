package releasedesk

import (
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// AreaRule maps repository paths to release areas. Rules come from the
// repository contract's target kinds when the pinned commit has one, so new
// collection roots need no desk change.
type AreaRule struct {
	Kind    string
	Root    string // "scenarios" for "scenarios/*" or "cmd" for an exact root
	Each    bool   // true when the root has a trailing "/*"
	Marker  string // optional file that must exist under a child directory
	Exclude []string
}

// AreaRules is ordered most specific first.
type AreaRules []AreaRule

// DefaultAreaRules apply when the pinned commit has no repository contract.
func DefaultAreaRules() AreaRules {
	return AreaRules{
		{Kind: "scenario", Root: "scenarios", Each: true},
		{Kind: "package", Root: "packages", Each: true},
		{Kind: "resource", Root: "resources", Each: true},
	}
}

type pinnedContract struct {
	Scenario repocontract.ScenarioSpec `json:"scenario"`
	Targets  struct {
		Kinds map[string]struct {
			Roots   []string `json:"roots"`
			Exclude []string `json:"exclude"`
			Marker  string   `json:"marker"`
		} `json:"kinds"`
	} `json:"targets"`
}

func (c pinnedContract) cliManifest() string {
	rel := c.Scenario.WellKnownPaths[string(repocontract.ScenarioPathCLIManifest)]
	if rel != "." && fs.ValidPath(rel) && !strings.ContainsRune(rel, '\\') {
		return rel
	}
	// Older trees predate well_known_paths. Use the shared default.
	fallback, _ := repocontract.ScenarioCLIManifestRel("")
	return fallback
}

// ParseAreaRules reads target kinds from a repository contract. The project
// root "." is never an area rule; unmatched paths fall back to their first
// segment.
func ParseAreaRules(contract []byte) (AreaRules, bool) {
	var parsed pinnedContract
	if json.Unmarshal(contract, &parsed) != nil {
		return nil, false
	}
	return parsed.areaRules()
}

func (parsed pinnedContract) areaRules() (AreaRules, bool) {
	var rules AreaRules
	for kind, spec := range parsed.Targets.Kinds {
		for _, root := range spec.Roots {
			root = strings.Trim(strings.TrimSpace(root), "/")
			if root == "" || root == "." {
				continue
			}
			rule := AreaRule{Kind: kind, Root: root, Marker: spec.Marker, Exclude: spec.Exclude}
			if strings.HasSuffix(root, "/*") {
				rule.Root = strings.TrimSuffix(root, "/*")
				rule.Each = true
			}
			if strings.ContainsAny(rule.Root, "*?[") {
				continue
			}
			rules = append(rules, rule)
		}
	}
	if len(rules) == 0 {
		return nil, false
	}
	sortAreaRules(rules)
	return rules, true
}

// AreaRef identifies the area a path belongs to.
type AreaRef struct {
	Key   string
	Path  string
	Label string
	Kind  string
}

// Resolver assigns paths to areas. markerExists reports whether a marker file
// exists at either pinned commit.
type Resolver struct {
	rules        AreaRules
	markerExists func(string) bool
	cache        map[string]AreaRef
}

func NewResolver(rules AreaRules, markerExists func(string) bool) *Resolver {
	if markerExists == nil {
		markerExists = func(string) bool { return true }
	}
	return &Resolver{rules: rules, markerExists: markerExists, cache: map[string]AreaRef{}}
}

// Resolve returns the area for a slash-separated repository path.
func (r *Resolver) Resolve(p string) AreaRef {
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	dir := path.Dir(p)
	if ref, ok := r.cache[dir]; ok {
		return ref
	}
	ref := r.resolve(p)
	r.cache[dir] = ref
	return ref
}

func (r *Resolver) resolve(p string) AreaRef {
	for _, rule := range r.rules {
		if !strings.HasPrefix(p+"/", rule.Root+"/") {
			continue
		}
		rest := strings.TrimPrefix(p, rule.Root)
		rest = strings.TrimPrefix(rest, "/")
		areaPath := rule.Root
		label := path.Base(rule.Root)
		if rule.Each {
			child, _, hasChild := strings.Cut(rest, "/")
			if !hasChild || child == "" {
				// A file directly under a collection root (scenarios/README.md)
				// belongs to the collection itself.
				break
			}
			areaPath = rule.Root + "/" + child
			label = child
			if rule.Marker != "" && !r.markerExists(areaPath+"/"+rule.Marker) {
				continue
			}
		}
		if excluded(areaPath, rule.Exclude) {
			continue
		}
		return AreaRef{Key: areaPath, Path: areaPath, Label: label, Kind: rule.Kind}
	}
	first, _, nested := strings.Cut(p, "/")
	if !nested {
		return AreaRef{Key: ".", Path: ".", Label: "Repository root", Kind: "other"}
	}
	return AreaRef{Key: first, Path: first, Label: first, Kind: "other"}
}

func excluded(areaPath string, patterns []string) bool {
	for _, pattern := range patterns {
		pattern = strings.Trim(pattern, "/")
		if ok, _ := path.Match(pattern, areaPath); ok {
			return true
		}
	}
	return false
}

func sortAreaRules(rules AreaRules) {
	sort.SliceStable(rules, func(i, j int) bool {
		di, dj := strings.Count(rules[i].Root, "/"), strings.Count(rules[j].Root, "/")
		if rules[i].Each {
			di++
		}
		if rules[j].Each {
			dj++
		}
		if di != dj {
			return di > dj
		}
		if rules[i].Root != rules[j].Root {
			return rules[i].Root < rules[j].Root
		}
		return rules[i].Kind < rules[j].Kind
	})
}
