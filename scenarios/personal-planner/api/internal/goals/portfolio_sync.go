package goals

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// PortfolioLine is one initiative Portfolio publishes, as the goals projection
// needs it. The planner maps Portfolio's schedule into these neutral rows, so
// this package depends on no other domain.
type PortfolioLine struct {
	// Ref is the line's stable Portfolio id ("O3").
	Ref, Title string
	// Milestones are the line's dated milestones, in Portfolio's order.
	Milestones []PortfolioMilestone
}

// PortfolioMilestone is one dated Portfolio milestone of a line.
type PortfolioMilestone struct {
	// Ref is the milestone's stable ref ("O3:M1").
	Ref, Title, DueDate string
}

// GoalID and MilestoneID name a Portfolio-derived goal and milestone in this
// workspace. They are derived from Portfolio's own stable refs, so a repeated
// sync updates the same rows instead of copying them.
func GoalID(line string) string     { return "portfolio:" + line }
func MilestoneID(ref string) string { return "portfolio:" + ref }

// executor is the write surface the projection needs. A *sql.Tx and the
// runtime's database executor both satisfy it.
type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// SyncPortfolio projects Portfolio's lines and milestones into this workspace's
// goals. It is idempotent: it creates what is missing and updates a title or a
// date only when Portfolio actually changed it, so a repeated pass never churns
// revisions or fights the owner. It never completes, reopens, deletes or
// re-parents anything: those stay the owner's decisions.
func SyncPortfolio(ctx context.Context, exec executor, owner string, nowUnix int64, lines []PortfolioLine) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return ErrUnverifiedGoalPrincipal{}
	}
	for _, line := range lines {
		ref := strings.TrimSpace(line.Ref)
		title := strings.TrimSpace(line.Title)
		if ref == "" || title == "" || len(line.Milestones) == 0 {
			// A line with nothing dated is not a goal the planner can forecast.
			continue
		}
		goalID := GoalID(ref)
		if err := upsertPortfolioGoal(ctx, exec, goalID, title, nowUnix); err != nil {
			return err
		}
		if _, err := exec.ExecContext(ctx, `INSERT OR IGNORE INTO goal_owners (goal_id, owner_subject) VALUES (?,?)`, goalID, owner); err != nil {
			return fmt.Errorf("own portfolio goal %q: %w", goalID, err)
		}
		for _, m := range line.Milestones {
			mref, mtitle := strings.TrimSpace(m.Ref), strings.TrimSpace(m.Title)
			if mref == "" {
				continue
			}
			if mtitle == "" {
				mtitle = mref
			}
			if err := upsertPortfolioMilestone(ctx, exec, MilestoneID(mref), goalID, mtitle, strings.TrimSpace(m.DueDate), nowUnix); err != nil {
				return err
			}
		}
	}
	return nil
}

// upsertPortfolioGoal creates the goal if absent; otherwise it updates only the
// fields Portfolio changed, leaving status, progress and completion alone.
func upsertPortfolioGoal(ctx context.Context, exec executor, id, title string, nowUnix int64) error {
	res, err := exec.ExecContext(ctx, `INSERT INTO goals
		(id,title,purpose,status,progress_method,progress_basis_points,target_basis_points,target_date,completed_date,created_at,updated_at,revision)
		VALUES (?,?,'',?,'milestones',0,10000,'','',?,?,1)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, updated_at=excluded.updated_at, revision=goals.revision+1
		WHERE goals.title<>excluded.title`,
		id, title, StatusActive, nowUnix, nowUnix)
	if err != nil {
		return fmt.Errorf("project portfolio goal %q: %w", id, err)
	}
	_ = res
	return nil
}

// upsertPortfolioMilestone creates the milestone if absent; otherwise it updates
// a changed title or date. A completed milestone is left finished, and its first
// observed date stays as the original.
func upsertPortfolioMilestone(ctx context.Context, exec executor, id, goalID, title, dueDate string, nowUnix int64) error {
	_, err := exec.ExecContext(ctx, `INSERT INTO milestones
		(id,goal_id,title,criteria,due_date,original_due_date,completed_date,status,created_at,updated_at,revision)
		VALUES (?,?,?,'',?,?,'',?,?,?,1)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, due_date=excluded.due_date, updated_at=excluded.updated_at, revision=milestones.revision+1
		WHERE milestones.status<>? AND (milestones.title<>excluded.title OR milestones.due_date<>excluded.due_date)`,
		id, goalID, title, dueDate, dueDate, MilestoneOpen, nowUnix, nowUnix, MilestoneDone)
	if err != nil {
		return fmt.Errorf("project portfolio milestone %q: %w", id, err)
	}
	return nil
}
