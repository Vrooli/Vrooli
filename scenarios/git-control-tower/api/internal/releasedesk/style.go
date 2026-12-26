package releasedesk

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// StyleExample is one published release the draft imitates.
type StyleExample struct {
	Version     string `json:"version"`
	Source      string `json:"source"`
	Description string `json:"description"`
	Excerpt     string `json:"excerpt,omitempty"`
}

// Style is the writing guide sent to the draft model.
type Style struct {
	Guide    string         `json:"guide"`
	Examples []StyleExample `json:"examples"`
}

// publishedShapes describe the releases published before release files lived
// in the repository. They were read from GitHub during the design session
// (PR #309 is v3.2.0, PR #270 is v3.1.0); repository release files take
// precedence once they exist.
var publishedShapes = []StyleExample{
	{Version: "v3.2.0", Source: "builtin:pr-309", Description: "Release notes used as the PR body. A themed story of about 1,000 words: title \"Vrooli vX.Y.Z: tagline\", a short overview with concrete counts, then \"Name: tagline\" sections, each with one short paragraph and bold-label bullets, then Getting started, Road ahead and Contributors."},
	{Version: "v3.1.0", Source: "builtin:pr-270", Description: "A short Overview list of the main changes, one line each."},
}

const styleGuide = `Write release notes that also serve as the pull-request body.
- Title: "Vrooli <version>: <short tagline>".
- Overview: one paragraph, plain words, concrete counts (commits, areas added, removed).
- One section per theme, in the given order. Heading "<Theme name>: <tagline>". A one- or two-sentence paragraph, then 2–4 bullets "**Label:** sentence".
- Getting started: how to try the release, in two or three sentences.
- Road ahead: what is in progress, only from the evidence given.
- Say what changed for the reader. No emoji, no superlatives, no internal IDs, plan names, money, private people or local paths.
- Every paragraph and bullet cites the area claim refs it rests on.`

var releaseFile = regexp.MustCompile(`^docs/releases/(v\d+\.\d+\.\d+)\.md$`)

// learnStyle reads up to two of the newest release files at the head commit.
func learnStyle(ctx context.Context, git GitReader, dir string, head *treeIndex) []StyleExample {
	type found struct {
		version string
		path    string
	}
	var files []found
	for _, p := range head.under("docs/releases/") {
		if m := releaseFile.FindStringSubmatch(p); m != nil && head.sizes[p] <= maxBlobBytes {
			files = append(files, found{m[1], p})
		}
	}
	sort.Slice(files, func(i, j int) bool { return compareSemver(files[i].version, files[j].version) > 0 })
	if len(files) > 2 {
		files = files[:2]
	}
	var ids []string
	for _, f := range files {
		ids = append(ids, head.blobs[f.path])
	}
	blobs, _ := readBlobs(ctx, git, dir, ids)
	var out []StyleExample
	for _, f := range files {
		text := string(blobs[head.blobs[f.path]])
		if text == "" {
			continue
		}
		out = append(out, StyleExample{Version: f.version, Source: f.path, Description: "Release file in the repository.", Excerpt: boundText(text, 6000)})
	}
	return out
}

// StyleFor combines repository release files with the published shapes.
func StyleFor(snap *Snapshot) Style {
	examples := append([]StyleExample(nil), snap.Style...)
	have := map[string]bool{}
	for _, e := range examples {
		have[e.Version] = true
	}
	for _, shape := range publishedShapes {
		if len(examples) >= 2 {
			break
		}
		if !have[shape.Version] {
			examples = append(examples, shape)
		}
	}
	return Style{Guide: styleGuide, Examples: examples}
}

type semver struct{ major, minor, patch int }

func parseSemver(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return semver{}, false
	}
	var out [3]int
	for i, p := range parts {
		p = strings.SplitN(p, "-", 2)[0]
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, false
		}
		out[i] = n
	}
	return semver{out[0], out[1], out[2]}, true
}

func compareSemver(a, b string) int {
	x, okA := parseSemver(a)
	y, okB := parseSemver(b)
	if !okA || !okB {
		return strings.Compare(a, b)
	}
	for _, d := range []int{x.major - y.major, x.minor - y.minor, x.patch - y.patch} {
		if d != 0 {
			return d
		}
	}
	return 0
}

// ValidVersion reports whether v is "vMAJOR.MINOR.PATCH".
func ValidVersion(v string) bool {
	return regexp.MustCompile(`^v\d{1,4}\.\d{1,4}\.\d{1,4}$`).MatchString(v)
}

// SuggestVersion recommends a minor release after the base version and names
// a major release as the alternative when areas were removed.
func SuggestVersion(snap *Snapshot) (suggested, reason, alternative, altReason string) {
	base := snap.Base.Version
	if base == "" {
		for _, e := range snap.Style {
			if base == "" || compareSemver(e.Version, base) > 0 {
				base = e.Version
			}
		}
	}
	v, ok := parseSemver(base)
	if !ok {
		return "v0.1.0", "No earlier release was found, so this is the first numbered release.", "", ""
	}
	suggested = fmt.Sprintf("v%d.%d.0", v.major, v.minor+1)
	reason = fmt.Sprintf("A minor release after %s: %d areas added or changed.", base, snap.Totals.NewAreas+snap.Totals.ChangedAreas)
	if snap.Totals.RemovedAreas > 0 {
		alternative = fmt.Sprintf("v%d.0.0", v.major+1)
		altReason = fmt.Sprintf("%s also fits: %d areas were removed.", alternative, snap.Totals.RemovedAreas)
	}
	return suggested, reason, alternative, altReason
}
