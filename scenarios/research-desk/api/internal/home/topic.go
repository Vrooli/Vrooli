package home

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Topic is everything the desk derives about one topic folder.
type Topic struct {
	Slug string
	// Aliases are names under topics/ that resolve to this topic or one of
	// its subdirectories. A link through one names this topic.
	Aliases []string
	Dir     string
	Title   Text
	Mission *FileFact
	// LastResearchWrite is the newest write in the topic's run folders;
	// mission edits (Mission) and reviews (LastReview) are separate.
	// Topics sort by it.
	LastResearchWrite ResearchWrite
	// LastReview is the newest review with a section for this topic.
	LastReview    *ReviewTouch
	CommissionIDs []string // newest last write first
	// Live, Paused, Limited and Halted are the commissions with a manager
	// window open, by state; never summed into one "running".
	Live, Paused, Limited, Halted []string
	Check                         MissionCheck
	Documents                     TopicDocuments
	// Unreadable lists the runs folder when it exists but cannot be read
	//: the topic's run folders, and so their commissions' runs,
	// are then unknown.
	Unreadable []Evidence
}

// MissionCheck is one topic's summary from mission_check.py --json, the
// skill's MISSION.md parser. The desk never parses MISSION.md itself.
type MissionCheck struct {
	Mode   string
	Open   int
	Active int
	Landed int
	// Landed10d and LastLandedAt are mission_check.py's: the README's Landed (10 d) column and the newest
	// `landed <date>`; the pace sensor reads them.
	Landed10d    int
	LastLandedAt string
	Errors       []string
	Warnings     []string
	Workstreams  []Workstream
	Evidence
}

// Workstream is one row of mission_check.py's workstream_rows.
type Workstream struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Showcase string `json:"showcase"`
	// Title is the row's destination: what the workstream lands.
	Title     string `json:"destination"`
	Magnitude string `json:"magnitude"`
}

// ResearchWrite is the newest write in a topic's run folders and the
// commission owning that folder.
type ResearchWrite struct {
	Topic string
	Time
	// CommissionID owns the run folder; empty for an unowned folder.
	CommissionID string
	State        State
	// Note says when the owner is paused or ended: a write then is a fact
	// the operator needs.
	Note string
}

// ReviewTouch is the newest review file naming a topic.
type ReviewTouch struct {
	ReviewID string
	File     FileFact
}

// writeNote is what a run-folder write at `at` under a commission means, or
// "". A write before an ended commission's end is ordinary.
func writeNote(c *Commission, at time.Time) string {
	switch c.State {
	case StatePaused:
		// The goal row changes when the goal is paused; a write before that
		// was made while it ran.
		if c.Session != nil && !c.Session.GoalUpdated.IsZero() && !at.After(c.Session.GoalUpdated) {
			return ""
		}
		return "written while paused: an owner may still be running"
	case StateLimited:
		return "written while limited: an owner may still be running"
	case StateHalted:
		return "written while halted: an owner may still be running"
	case StateEnded:
		if c.Ended.Known && !at.After(c.Ended.Value) {
			return ""
		}
		return "written after the commission ended: an owner may still be running"
	case StateStopped:
		return "written while the manager window is closed: an owner may still be running"
	}
	return ""
}

// MissionChecker runs the skill's mission_check.py over the research home
// and returns its JSON output.
type MissionChecker interface {
	MissionCheck(ctx context.Context, researchDir string) (output []byte, source string, err error)
}

// Topics is the topic list and how a folder name under topics/ resolves.
type topicIndex struct {
	topics []*Topic
	// names maps every listed folder name, aliases included, to its topic.
	names map[string]string
}

// of resolves a folder name under topics/ to its topic's slug.
func (x topicIndex) of(name string) (string, bool) {
	slug, ok := x.names[name]
	return slug, ok
}

// readTopics lists the real topic folders whose names follow NamePattern,
// and their run folders keyed by folder name. A symbolic link into a listed
// topic, including archived background, names its owning topic.
// Run folders are walked later, once their owner's interval end is known.
func readTopics(researchDir string) (topicIndex, map[string][]RunFolder, error) {
	topicsDir := filepath.Join(researchDir, "topics")
	entries, err := os.ReadDir(topicsDir)
	if err != nil {
		return topicIndex{}, nil, err
	}
	realTopics, _ := filepath.EvalSymlinks(topicsDir)
	runs := map[string][]RunFolder{}
	index := topicIndex{names: map[string]string{}}
	aliases := map[string]string{}
	for _, entry := range entries {
		if !FolderID.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(topicsDir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			if slug, ok := topicAliasOwner(realTopics, path); ok {
				aliases[entry.Name()] = slug
			}
			continue
		}
		if !entry.IsDir() {
			continue
		}
		t := &Topic{Slug: entry.Name(), Dir: path}
		t.Documents = readTopicDocuments(path, researchDir)
		index.topics = append(index.topics, t)
		index.names[t.Slug] = t.Slug
		missionPath := filepath.Join(t.Dir, "MISSION.md")
		if fact, ok := stat(missionPath); ok {
			t.Mission = &fact
		}
		if title, ok := firstHeading(missionPath); ok {
			t.Title = title
		} else if title, ok := firstHeading(filepath.Join(t.Dir, "README.md")); ok {
			t.Title = title
		} else {
			t.Title = Text{Evidence: Unknown("no MISSION.md or README.md title")}
		}
		runsDir := filepath.Join(t.Dir, "runs")
		runEntries, err := os.ReadDir(runsDir)
		if err != nil && !absent(err) {
			t.Unreadable = append(t.Unreadable, Unreadable(runsDir, err))
		}
		for _, runEntry := range runEntries {
			if !runEntry.IsDir() {
				continue
			}
			run := RunFolder{Topic: t.Slug, Path: filepath.Join(runsDir, runEntry.Name())}
			if fact, ok := stat(filepath.Join(run.Path, "CHECKPOINT.md")); ok {
				run.Checkpoint = &fact
			}
			runs[runEntry.Name()] = append(runs[runEntry.Name()], run)
		}
	}
	for _, t := range index.topics {
		for alias, slug := range aliases {
			if t.Slug == slug {
				index.names[alias] = slug
				t.Aliases = append(t.Aliases, alias)
			}
		}
		sort.Strings(t.Aliases)
	}
	return index, runs, nil
}

func topicAliasOwner(topicsDir, path string) (string, bool) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil || topicsDir == "" || !pathWithin(topicsDir, target) {
		return "", false
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		return "", false
	}
	rel, err := filepath.Rel(topicsDir, target)
	if err != nil {
		return "", false
	}
	slug, _, _ := strings.Cut(rel, string(filepath.Separator))
	return slug, FolderID.MatchString(slug)
}

// applyMissionCheck attaches mission_check.py's per-topic summary.
func applyMissionCheck(topics []*Topic, output []byte, source string, at time.Time, err error) {
	if err != nil {
		for _, t := range topics {
			t.Check.Evidence = Unknown("mission_check.py unavailable: " + err.Error())
		}
		return
	}
	var rows []struct {
		Topic        string         `json:"topic"`
		Mode         string         `json:"mode"`
		Workstreams  map[string]int `json:"workstreams"`
		Rows         []Workstream   `json:"workstream_rows"`
		Landed10d    int            `json:"landed_10d"`
		LastLandedAt string         `json:"last_landed_at"`
		Errors       []string       `json:"errors"`
		Warnings     []string       `json:"warnings"`
	}
	if jsonErr := json.Unmarshal(output, &rows); jsonErr != nil {
		for _, t := range topics {
			t.Check.Evidence = Unknown("mission_check.py output is not the expected JSON list: " + jsonErr.Error())
		}
		return
	}
	byTopic := map[string]int{}
	duplicates := map[string]bool{}
	for i, row := range rows {
		if _, exists := byTopic[row.Topic]; exists {
			duplicates[row.Topic] = true
		}
		byTopic[row.Topic] = i
	}
	for _, t := range topics {
		i, ok := byTopic[t.Slug]
		if !ok {
			t.Check.Evidence = Unknown("mission_check.py did not report this topic")
			continue
		}
		row := rows[i]
		if duplicates[t.Slug] {
			t.Check.Evidence = Unknown("mission_check.py reported this topic more than once")
			continue
		}
		if reason := invalidMissionCheckRow(row); reason != "" {
			t.Check.Evidence = Unknown("mission_check.py returned an incomplete owner record: " + reason)
			continue
		}
		t.Check = MissionCheck{
			Mode:         row.Mode,
			Open:         row.Workstreams["open"],
			Active:       row.Workstreams["active"],
			Landed:       row.Workstreams["landed"],
			Landed10d:    row.Landed10d,
			LastLandedAt: row.LastLandedAt,
			Errors:       row.Errors,
			Warnings:     row.Warnings,
			Workstreams:  row.Rows,
			Evidence:     Evidence{Known: true, Source: source, AsOf: at},
		}
	}
}

// invalidMissionCheckRow rejects shapes that would otherwise turn missing
// owner data into a known zero. mission_check.py emits every workstream status
// count, including zero, plus the separate Later count.
func invalidMissionCheckRow(row struct {
	Topic        string         `json:"topic"`
	Mode         string         `json:"mode"`
	Workstreams  map[string]int `json:"workstreams"`
	Rows         []Workstream   `json:"workstream_rows"`
	Landed10d    int            `json:"landed_10d"`
	LastLandedAt string         `json:"last_landed_at"`
	Errors       []string       `json:"errors"`
	Warnings     []string       `json:"warnings"`
}) string {
	if row.Workstreams == nil {
		return "workstreams counts are missing"
	}
	if row.Rows == nil {
		return "workstream_rows census is missing"
	}
	for _, status := range []string{"open", "active", "landed", "proposed", "paused", "declined", "retired", "later"} {
		if _, ok := row.Workstreams[status]; !ok {
			return "workstreams count for " + status + " is missing"
		}
	}
	for status, count := range row.Workstreams {
		if count < 0 {
			return "workstreams count for " + status + " is negative"
		}
	}
	seen := make(map[string]bool, len(row.Rows))
	for _, stream := range row.Rows {
		if strings.TrimSpace(stream.ID) == "" || strings.TrimSpace(stream.Status) == "" {
			return "a workstream row is missing its id or status"
		}
		if seen[stream.ID] {
			return "workstream_rows contains duplicate id " + stream.ID
		}
		seen[stream.ID] = true
	}
	census := make(map[string]int, len(row.Rows))
	for _, stream := range row.Rows {
		census[stream.Status]++
	}
	statusSet := make(map[string]struct{}, len(row.Workstreams)+len(census))
	for status := range row.Workstreams {
		if status != "later" {
			statusSet[status] = struct{}{}
		}
	}
	for status := range census {
		statusSet[status] = struct{}{}
	}
	statuses := make([]string, 0, len(statusSet))
	for status := range statusSet {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	for _, status := range statuses {
		if status == "later" {
			continue // Later rows are a separate owner bucket, not workstreams.
		}
		if row.Workstreams[status] != census[status] {
			return "workstreams count for " + status + " does not match the workstream_rows census"
		}
	}
	return ""
}

// linkTopics fills each topic's commissions from the commissions' topic refs,
// its last research write from every run folder, owned or not, and its
// newest review. Commissions arrive sorted newest first.
func linkTopics(topics []*Topic, commissions []*Commission, unowned []RunFolder, reviews []*Review) {
	bySlug := map[string]*Topic{}
	for _, t := range topics {
		bySlug[t.Slug] = t
		t.LastResearchWrite = ResearchWrite{Topic: t.Slug, Time: Time{Evidence: Unknown("no file in any run folder")}}
	}
	activity := func(run RunFolder, c *Commission) {
		t := bySlug[run.Topic]
		if t == nil || !run.LastWrite.Known || (t.LastResearchWrite.Known && !run.LastWrite.Value.After(t.LastResearchWrite.Value)) {
			return
		}
		w := ResearchWrite{Topic: t.Slug, Time: run.LastWrite}
		if c != nil {
			w.CommissionID, w.State, w.Note = c.ID, c.State, writeNote(c, run.LastWrite.Value)
		}
		t.LastResearchWrite = w
	}
	for _, run := range unowned {
		activity(run, nil)
	}
	for _, r := range reviews {
		if r.Review == nil {
			continue
		}
		for _, slug := range r.Topics {
			if t := bySlug[slug]; t != nil && (t.LastReview == nil || r.Review.Modified.After(t.LastReview.File.Modified)) {
				t.LastReview = &ReviewTouch{ReviewID: r.ID, File: *r.Review}
			}
		}
	}
	for _, c := range commissions {
		for _, run := range c.Runs {
			activity(run, c)
		}
		for _, ref := range c.Topics {
			t, ok := bySlug[ref.Topic]
			if !ok {
				continue
			}
			t.CommissionIDs = append(t.CommissionIDs, c.ID)
			switch c.State {
			case StateLive:
				t.Live = append(t.Live, c.ID)
			case StatePaused:
				t.Paused = append(t.Paused, c.ID)
			case StateLimited:
				t.Limited = append(t.Limited, c.ID)
			case StateHalted:
				t.Halted = append(t.Halted, c.ID)
			}
		}
	}
	sort.SliceStable(topics, func(i, j int) bool {
		a, b := topics[i].LastResearchWrite, topics[j].LastResearchWrite
		if a.Known != b.Known {
			return a.Known
		}
		return a.Value.After(b.Value)
	})
}

// LatestResearchWrite is the newest write in any topic's run folders.
func (s *Snapshot) LatestResearchWrite() ResearchWrite {
	out := ResearchWrite{Time: Time{Evidence: Unknown("no file in any run folder")}}
	for _, t := range s.Topics {
		if w := t.LastResearchWrite; w.Known && (!out.Known || w.Value.After(out.Value)) {
			out = w
		}
	}
	return out
}
