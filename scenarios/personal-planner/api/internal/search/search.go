// Package search reads the current private Planner title projection.
package search

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"personal-planner/internal/sourceintake"
)

const MaxQueryRunes = 160
const resultLimit = 30

type Result struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	ParentID    string `json:"parent_id,omitempty"`
	Source      string `json:"source"`
	SourceLabel string `json:"source_label,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
	Date        string `json:"date,omitempty"`
}

type Results struct {
	Items   []Result `json:"items"`
	HasMore bool     `json:"has_more"`
}

func ValidQuery(query string) bool {
	return utf8.ValidString(query) && utf8.RuneCountInString(query) <= MaxQueryRunes
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Only titles and their native destinations belong in this query. Source
// intake owns one current visible title per intent. Calendar sync payloads,
// whose visible projection is busy time, never enter this title projection.
const titleProjection = `
SELECT 'work',w.id,w.title,'','planner',w.source_label,'','' FROM work_items w
  WHERE w.status NOT IN ('source_managed','source_released')
    AND NOT EXISTS (SELECT 1 FROM scheduling_source_intents s WHERE s.work_item_id=w.id)
UNION ALL
SELECT 'commitment',id,result,'','planner','','','' FROM commitments
UNION ALL
SELECT 'goal',g.id,g.title,'','planner','','','' FROM goals g
  JOIN goal_owners o ON o.goal_id=g.id WHERE o.owner_subject=?
UNION ALL
SELECT 'milestone',m.id,m.title,m.goal_id,'planner','','','' FROM milestones m
  JOIN goal_owners o ON o.goal_id=m.goal_id WHERE o.owner_subject=?
UNION ALL
SELECT 'event',e.id,e.title,'',CASE WHEN n.event_id IS NULL THEN 'planner' ELSE 'nooch' END,'',e.range_start,''
  FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id
  LEFT JOIN calendar_event_meal_origins n ON n.event_id=e.id
  WHERE o.owner_subject=? AND NOT EXISTS (SELECT 1 FROM calendar_event_cancellations c WHERE c.event_id=e.id)
UNION ALL
SELECT 'source',i.id,COALESCE(json_extract(i.intent_json,'$.title'),''),'',i.source_id,'','',
  COALESCE(json_extract(i.intent_json,'$.constraints.validUntil'),'') FROM scheduling_source_intents i
  WHERE i.source_id IN (?,?) AND NOT COALESCE(json_extract(i.intent_json,'$.removed'),0)
`

func Titles(ctx context.Context, db queryer, owner, query string, now time.Time) (Results, error) {
	result := Results{Items: []Result{}}
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, titleProjection, owner, owner, owner, sourceintake.AgentWorkSource, sourceintake.AgentManagerSource)
	if err != nil {
		return Results{}, fmt.Errorf("query private title projection: %w", err)
	}
	defer rows.Close()

	phrase := strings.Join(words, " ")
	type ranked struct {
		item Result
		text string
		rank int
	}
	matches := []ranked{}
	for rows.Next() {
		var item Result
		var validUntil string
		if err := rows.Scan(&item.Kind, &item.ID, &item.Title, &item.ParentID, &item.Source, &item.SourceLabel, &item.Date, &validUntil); err != nil {
			return Results{}, fmt.Errorf("read private title: %w", err)
		}
		title := strings.Join(strings.Fields(strings.ToLower(item.Title)), " ")
		rank := rankTitle(title, phrase, words)
		if rank < 0 {
			continue
		}
		if item.Kind == "source" {
			until, err := time.Parse(time.RFC3339Nano, validUntil)
			item.Stale = err != nil || !now.Before(until)
		}
		matches = append(matches, ranked{item, title, rank})
	}
	if err := rows.Err(); err != nil {
		return Results{}, fmt.Errorf("scan private title projection: %w", err)
	}

	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		switch {
		case a.rank != b.rank:
			return a.rank < b.rank
		case a.text != b.text:
			return a.text < b.text
		case a.item.Kind != b.item.Kind:
			return a.item.Kind < b.item.Kind
		default:
			return a.item.ID < b.item.ID
		}
	})
	result.HasMore = len(matches) > resultLimit
	for _, match := range matches[:min(len(matches), resultLimit)] {
		result.Items = append(result.Items, match.item)
	}
	return result, nil
}

func rankTitle(title, phrase string, words []string) int {
	switch {
	case title == phrase:
		return 0
	case strings.HasPrefix(title, phrase):
		return 1
	case strings.Contains(title, phrase):
		return 2
	}
	for _, word := range words {
		if !strings.Contains(title, word) {
			return -1
		}
	}
	return 3
}
