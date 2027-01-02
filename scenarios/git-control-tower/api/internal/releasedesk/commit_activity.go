package releasedesk

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (e *factExtractor) commitFacts(area *Area) {
	f := &area.Facts
	var commits []Commit
	for _, i := range area.Commits {
		c := e.snap.Commits[i]
		if c.Merge {
			continue
		}
		commits = append(commits, c)
	}
	f.Commits = len(commits)
	for _, c := range commits {
		if !c.HasBody {
			f.WithoutDescription++
		}
	}
	if len(commits) == 0 {
		return
	}
	// git log is newest first.
	f.LastCommitAt = commits[0].AuthoredAt
	f.FirstCommitAt = commits[len(commits)-1].AuthoredAt
	f.Series = detectSeries(commits)
	f.Activity = activity(commits)
}

var (
	seriesSuffix   = regexp.MustCompile(`(?i)^(.*?)[\s:,(\-–—]*\b(p|part|phase|slice|step|pass|wave|round|w)\s*-?(\d+)\)?\s*$`)
	trailingNumber = regexp.MustCompile(`^(.*?\D)\s*(\d+)\s*$`)
)

type seriesGroup struct {
	stem    string
	display string
	prefix  string
	numbers []int
	commits []Commit
}

// seriesStem strips a trailing ordinal ("p23", "part 4", "7") from a title.
func seriesStem(title string) (stem, prefix string, number int, numbered bool) {
	if m := seriesSuffix.FindStringSubmatch(title); m != nil && strings.TrimSpace(m[1]) != "" {
		n, _ := strconv.Atoi(m[3])
		return strings.TrimSpace(m[1]), strings.ToLower(m[2]), n, true
	}
	if m := trailingNumber.FindStringSubmatch(title); m != nil && len(strings.TrimSpace(m[1])) >= 4 {
		n, _ := strconv.Atoi(m[2])
		return strings.TrimSpace(strings.TrimRight(m[1], " :-–#")), "", n, true
	}
	return strings.TrimSpace(title), "", 0, false
}

// detectSeries groups commits whose titles share a stem. Commits arrive
// newest first.
func detectSeries(commits []Commit) []Series {
	groups, order := groupCommitSeries(commits)
	var out []Series
	for _, key := range order {
		g := groups[key]
		if len(g.commits) < 2 {
			continue
		}
		title := g.display
		if len(g.numbers) >= 2 {
			sort.Ints(g.numbers)
			title = fmt.Sprintf("%s %s%d–%s%d", g.display, g.prefix, g.numbers[0], g.prefix, g.numbers[len(g.numbers)-1])
		}
		s := Series{Title: title, Count: len(g.commits), LastCommit: g.commits[0].SHA, LastAt: g.commits[0].AuthoredAt, FirstCommit: g.commits[len(g.commits)-1].SHA, FirstAt: g.commits[len(g.commits)-1].AuthoredAt}
		for _, c := range g.commits {
			if !c.HasBody {
				s.WithoutDescription++
			}
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

const maxActivityBuckets = 26

// activity buckets commits by week, merging weeks when the span is long.
func activity(commits []Commit) []ActivityBucket {
	var times []time.Time
	for _, c := range commits {
		if t, err := time.Parse(time.RFC3339, c.AuthoredAt); err == nil {
			times = append(times, t.UTC())
		}
	}
	if len(times) == 0 {
		return nil
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	start := weekStart(times[0])
	weeks := int(weekStart(times[len(times)-1]).Sub(start).Hours()/(24*7)) + 1
	span := (weeks + maxActivityBuckets - 1) / maxActivityBuckets
	if span < 1 {
		span = 1
	}
	buckets := make([]ActivityBucket, (weeks+span-1)/span)
	for i := range buckets {
		buckets[i].WeekStart = start.AddDate(0, 0, 7*span*i).Format("2006-01-02")
	}
	for _, t := range times {
		i := int(weekStart(t).Sub(start).Hours()/(24*7)) / span
		if i >= 0 && i < len(buckets) {
			buckets[i].Commits++
		}
	}
	return buckets
}

func weekStart(t time.Time) time.Time {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	offset := (int(day.Weekday()) + 6) % 7
	return day.AddDate(0, 0, -offset)
}

func groupCommitSeries(commits []Commit) (map[string]*seriesGroup, []string) {
	groups := map[string]*seriesGroup{}
	var order []string
	for _, c := range commits {
		stem, prefix, n, numbered := seriesStem(c.Title)
		key := strings.ToLower(stem)
		if key == "" {
			continue
		}
		g := groups[key]
		if g == nil {
			g = &seriesGroup{stem: key, display: stem, prefix: prefix}
			groups[key] = g
			order = append(order, key)
		}
		if numbered {
			g.numbers = append(g.numbers, n)
		}
		g.commits = append(g.commits, c)
	}

	return groups, order
}
