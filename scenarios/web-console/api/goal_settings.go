package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type goalItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type goalSettings struct {
	MaxFollowUps   *int       `json:"maxFollowUps,omitempty"`
	CompactPercent *int       `json:"compactPercent,omitempty"`
	Guidance       string     `json:"guidance,omitempty"`
	Reference      string     `json:"reference,omitempty"`
	Rules          []goalRule `json:"rules,omitempty"`
}

type goalRule struct {
	ID       string `json:"id"`
	Trigger  string `json:"trigger"`
	Enabled  bool   `json:"enabled"`
	Action   string `json:"action"`
	Agent    string `json:"agent"`
	Model    string `json:"model"`
	Guidance string `json:"guidance"`
}

type goalLink struct {
	ID        string    `json:"id"`
	Rule      goalRule  `json:"rule"`
	Summary   string    `json:"summary"`
	SessionID string    `json:"sessionId,omitempty"`
	Status    string    `json:"status"`
	At        time.Time `json:"at"`
}

var goalRuleID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
var goalTriggers = map[string]string{
	"conflict":     "concurrent edits to the same files",
	"service":      "unavailable service",
	"tool":         "missing tool",
	"verification": "failed verification",
}

func (s *goalSettings) validate() error {
	if s == nil {
		return goalInvalid("Provide goal settings.")
	}
	if n := s.MaxFollowUps; n != nil && (*n < 1 || *n > 1000) {
		return goalInvalid("Choose 1 to 1,000 follow-ups.")
	}
	if n := s.CompactPercent; n != nil && (*n < 1 || *n > 100) {
		return goalInvalid("Choose a compaction threshold from 1 to 100%.")
	}
	s.Guidance = strings.TrimSpace(s.Guidance)
	s.Reference = strings.TrimSpace(s.Reference)
	if len(s.Guidance) > 4096 || strings.ContainsRune(s.Guidance, 0) {
		return goalInvalid("Enter guidance up to 4 KiB.")
	}
	if s.Reference != "" {
		u, err := url.Parse(s.Reference)
		if err != nil || len(s.Reference) > 2048 || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return goalInvalid("Use a reference link without login credentials.")
		}
	}
	if len(s.Rules) > 16 {
		return goalInvalid("A goal can have up to 16 rules.")
	}
	ids, enabled := map[string]bool{}, map[string]bool{}
	for i := range s.Rules {
		rule := &s.Rules[i]
		rule.Guidance = strings.TrimSpace(rule.Guidance)
		if !goalRuleID.MatchString(rule.ID) || ids[rule.ID] || goalTriggers[rule.Trigger] == "" || len(rule.Guidance) > 2048 || strings.ContainsRune(rule.Guidance, 0) || len(rule.Model) > 256 ||
			(rule.Agent != "opencode" && rule.Agent != "codex") || (rule.Action != "suggest" && rule.Action != "parallel" && rule.Action != "transfer") {
			return goalInvalid("Check the linked session rule, agent and instructions.")
		}
		ids[rule.ID] = true
		if rule.Enabled {
			if enabled[rule.Trigger] {
				return goalInvalid("Enable only one rule for each condition.")
			}
			enabled[rule.Trigger] = true
		}
	}
	return nil
}

// Edits are durable metadata. They never type, change the goal's state, or
// extend a receipt/reconnection deadline while a turn is in progress.
func (g *conversationGoal) activity(action, detail string) {
	g.History = append([]goalEvent{{time.Now().UTC(), action, detail}}, g.History...)
	if len(g.History) > 100 {
		g.History = g.History[:100]
	}
}

func (c *conversationGoals) editGoal(ctx context.Context, id string, r *goalRecord, q goalRequest) error {
	g := r.Goal
	if g.Mode != "managed" {
		return goalInvalid("Only managed goals support editing.")
	}
	switch q.Action {
	case "edit":
		q.Objective = strings.TrimSpace(q.Objective)
		if q.Objective == "" || len(q.Objective) > 65536 || strings.ContainsRune(q.Objective, 0) || len(q.Checklist) > 32 {
			return goalInvalid("Enter an objective up to 64 KiB and up to 32 checks.")
		}
		for i := range q.Checklist {
			item := &q.Checklist[i]
			item.Text = strings.TrimSpace(item.Text)
			if item.Text == "" || len(item.Text) > 512 || strings.ContainsRune(item.Text, 0) {
				return goalInvalid("Each check needs text up to 512 bytes.")
			}
		}
		if g.Objective != q.Objective {
			g.Checks = nil
		}
		g.Objective, g.Checklist = q.Objective, q.Checklist
		g.activity("Objective updated", "The next follow-up will include the current objective and checklist.")
	case "configure":
		if err := q.Settings.validate(); err != nil {
			return err
		}
		for _, rule := range q.Settings.Rules {
			if !rule.Enabled {
				continue
			}
			if c.validateLink == nil {
				return goalInvalid("Linked sessions are unavailable.")
			}
			if err := c.validateLink(ctx, id, rule); err != nil {
				return err
			}
		}
		r.LinkOwner = goalLinkOwner(ctx)
		g.Settings = *q.Settings
		// A suggestion is valid only for the exact rule the operator saved.
		for i := range g.Links {
			link := &g.Links[i]
			if link.Status == "suggested" && !g.ruleActive(link.Rule) {
				link.Status = "dismissed"
			}
		}
		g.activity("Settings updated", "Changes apply at the next decision.")
	}
	r.RefreshObjective = true
	if r.Compaction != nil {
		r.Compaction.Edited = true
	}
	return c.save(ctx, id, r)
}

func (g *conversationGoal) ruleActive(rule goalRule) bool {
	for _, r := range g.Settings.Rules {
		if r.Enabled && r == rule {
			return true
		}
	}
	return false
}

func (g *conversationGoal) instructions() string {
	var b strings.Builder
	b.WriteString(g.Objective)
	if len(g.Checklist) > 0 {
		b.WriteString("\n\nOperator checklist:")
		for _, item := range g.Checklist {
			mark := " "
			if item.Done {
				mark = "x"
			}
			fmt.Fprintf(&b, "\n- [%s] %s", mark, item.Text)
		}
	}
	if s := g.Settings.Guidance; s != "" {
		b.WriteString("\n\nStanding guidance:\n" + s)
	}
	if ref := g.Settings.Reference; ref != "" {
		b.WriteString("\nReference chat (use only with existing access): " + ref)
	}
	var categories []string
	for _, rule := range g.Settings.Rules {
		if rule.Enabled && !g.usedRule(rule.ID) {
			categories = append(categories, rule.Trigger+" = "+goalTriggers[rule.Trigger])
		}
	}
	if len(categories) > 0 {
		b.WriteString("\n\nFor an unresolved technical blocker, even if other work can continue, report one line immediately before GOAL-STATUS per matching category: GOAL-BLOCKER: <category> - <short task description>. Categories: " + strings.Join(categories, ", ") + ". Never include private data, approvals, policy refusals or requests for access. Use the normal blocked status for required human decisions.")
	}
	for _, link := range g.Links {
		if link.Status == "linked" && link.Rule.Action != "transfer" {
			fmt.Fprintf(&b, "\nA separate session (%s) owns the %s blocker. Continue independent work only. Verify the result before claiming completion.", link.SessionID, goalTriggers[link.Rule.Trigger])
		}
	}
	return b.String()
}

func (r *goalRecord) decisionInput(in goalDecisionInput) goalDecisionInput {
	in.Objective = r.Goal.instructions()
	in.MaxFollowUps = r.Goal.Settings.MaxFollowUps
	in.CompactPercent = r.Goal.Settings.CompactPercent
	in.RefreshObjective = r.RefreshObjective && !in.Initial
	return in
}
