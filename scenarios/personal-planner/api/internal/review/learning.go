package review

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"personal-planner/internal/workspace"
)

const (
	learningRuleVersion = "confirmed-actuals-reserve-v1"
	learningMinTasks    = 8
	learningMinDays     = 3
	reserveStep         = 15
)

type Learning struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

func NewLearning(db database.SQLTxExecutor, clock schedule.Clock) Learning {
	return Learning{db, clock}
}

type LearningEvidence struct {
	WorkItemID, ActualID, Title, Cohort, LocalDate           string
	OriginalMinutes, ActualMinutes, ActualRevision, Revision int64
	ChangedScope                                             bool
}

type LearningEvidenceInput struct {
	WorkItemID, ActualID, Cohort                     string
	ExpectedActualRevision, ExpectedEvidenceRevision int64
	ChangedScope                                     bool
}

type LearningGroup struct {
	Name           string
	Evidence       []LearningEvidence
	DistinctDays   int
	MedianRatio    float64
	EnoughEvidence bool
}

type LearningOffer struct {
	ID, EvidenceKey, Cohort         string
	PreviousReserve, OfferedReserve int32
	ProfileRevision                 int64
	SampleCount                     int
	CoveredDates                    []string
}

type LearningCandidateActual struct {
	ID, LocalDate             string
	Revision, ReportedMinutes int64
}

type LearningCandidate struct {
	WorkItemID, Title, LocalDate, Cohort, SelectedActualID string
	EvidenceRevision                                       int64
	Actuals                                                []LearningCandidateActual
}

type LearningReport struct {
	Candidates                                                       []LearningCandidate
	StartDate, EndDate, RuleVersion                                  string
	WindowDays                                                       int32
	Completed, MissingCoverage, ChangedScope, NoEstimate, Unfinished int64
	Groups                                                           []LearningGroup
	Offer                                                            *LearningOffer
	LastDecision                                                     *LearningDecision
}

type LearningDecisionInput struct {
	OfferID, Choice, IdempotencyKey string
	ExpectedProfileRevision         int64
	WindowDays                      int32
}
type LearningDecision struct {
	OfferID, Choice, Cohort         string
	PreviousReserve, OfferedReserve int32
	ProfileRevision                 int64
	DecidedAt                       int64
}

type ErrLearningInput struct{ Reason string }

func (e ErrLearningInput) Error() string { return e.Reason }

type ErrLearningConflict struct{ Reason string }

func (e ErrLearningConflict) Error() string { return e.Reason }

// ValidLearnedReserveIncrease checks a persisted reserve adjustment without
// needing the current profile, which can differ from the one it was based on.
func ValidLearnedReserveIncrease(previous, offered int64) bool {
	return previous >= 0 && offered >= reserveStep && offered < 24*60 && offered-reserveStep == previous
}

func windowDays(days int32) (int32, error) {
	if days == 0 {
		return 30, nil
	}
	if days != 30 && days != 90 {
		return 0, ErrLearningInput{"choose a 30- or 90-day review window"}
	}
	return days, nil
}
func (s Learning) Get(ctx context.Context, days int32) (LearningReport, error) {
	days, err := windowDays(days)
	if err != nil {
		return LearningReport{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return LearningReport{}, err
	}
	defer tx.Rollback()
	report, err := s.report(ctx, tx, days)
	if err != nil {
		return LearningReport{}, err
	}
	return report, tx.Commit()
}

func (s Learning) report(ctx context.Context, db database.SQLExecutor, days int32) (LearningReport, error) {
	profile, err := workspace.InspectPlanningProfile(ctx, db)
	if err != nil {
		return LearningReport{}, err
	}
	zone, err := time.LoadLocation(profile.Timezone)
	if err != nil {
		return LearningReport{}, err
	}
	now := s.clock.Now().In(zone)
	start := now.AddDate(0, 0, 1-int(days))
	report := LearningReport{WindowDays: days, RuleVersion: learningRuleVersion, StartDate: start.Format("2006-01-02"), EndDate: now.Format("2006-01-02")}
	// Stored offsets and the workspace zone can be on opposite sides of the
	// date line. Include two adjacent dates, then confirm the exact civil day.
	completedFrom := start.AddDate(0, 0, -2).Format("2006-01-02")
	completedUntil := now.AddDate(0, 0, 3).Format("2006-01-02")
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_items WHERE status NOT IN ('complete','archived','cancelled','source_released')`).Scan(&report.Unfinished); err != nil {
		return report, err
	}
	groups, err := readLearningEvidence(ctx, db, zone, completedFrom, completedUntil, &report)
	if err != nil {
		return report, err
	}
	report.Groups = groupLearningEvidence(groups)
	report.Candidates, err = readLearningCandidates(ctx, db, zone, completedFrom, completedUntil, report)
	if err != nil {
		return report, err
	}
	report.LastDecision, err = lastLearningDecision(ctx, db, false)
	if err != nil {
		return report, err
	}
	report.Offer, err = qualifyReserveOffer(ctx, db, profile, report)
	return report, err
}

const learningEvidenceSQL = `SELECT w.id,w.title,w.original_estimate_minutes,w.completed_at,
		COALESCE(e.cohort,''), COALESCE(e.changed_scope,0) OR EXISTS (
			SELECT 1 FROM work_item_estimation_changes m WHERE m.work_item_id=w.id AND m.reason_code='scope_changed'
		),COALESCE(e.revision,0),COALESCE(a.id,''),COALESCE(a.reported_minutes,0),COALESCE(a.local_date,''),COALESCE(a.revision,0)
		FROM work_items w LEFT JOIN review_learning_evidence e ON e.work_item_id=w.id
		LEFT JOIN focus_effective_manual_actuals a ON a.id=e.actual_id AND a.revision=e.actual_revision AND a.work_item_id=w.id
		  AND a.local_date BETWEEN ? AND ?
		WHERE w.status='complete' AND w.completed_at<>'' AND w.completed_at>=? AND w.completed_at<?
		ORDER BY w.completed_at,w.id`

func readLearningEvidence(ctx context.Context, db database.SQLExecutor, zone *time.Location, completedFrom, completedUntil string, report *LearningReport) (map[string][]LearningEvidence, error) {
	rows, err := db.QueryContext(ctx, learningEvidenceSQL, report.StartDate, report.EndDate, completedFrom, completedUntil)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := map[string][]LearningEvidence{}
	for rows.Next() {
		var e LearningEvidence
		var completed string
		if err := rows.Scan(&e.WorkItemID, &e.Title, &e.OriginalMinutes, &completed, &e.Cohort, &e.ChangedScope, &e.Revision, &e.ActualID, &e.ActualMinutes, &e.LocalDate, &e.ActualRevision); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, completed)
		if err != nil {
			continue
		}
		date := at.In(zone).Format("2006-01-02")
		if date < report.StartDate || date > report.EndDate {
			continue
		}
		report.Completed++
		switch {
		case e.ChangedScope:
			report.ChangedScope++
		case e.OriginalMinutes <= 0:
			report.NoEstimate++
		case e.Cohort == "" || e.ActualID == "" || e.ActualMinutes <= 0 || e.LocalDate < report.StartDate || e.LocalDate > report.EndDate:
			report.MissingCoverage++
		default:
			groups[e.Cohort] = append(groups[e.Cohort], e)
		}
	}
	return groups, rows.Err()
}

const learningCandidatesSQL = `SELECT w.id,w.title,w.completed_at,COALESCE(e.revision,0),COALESCE(e.cohort,''),COALESCE(e.actual_id,''),
		a.id,a.revision,a.reported_minutes,a.local_date
		FROM work_items w JOIN focus_effective_manual_actuals a ON a.work_item_id=w.id
		LEFT JOIN review_learning_evidence e ON e.work_item_id=w.id
		WHERE w.status='complete' AND w.completed_at<>'' AND w.completed_at>=? AND w.completed_at<?
		  AND w.original_estimate_minutes>0 AND a.reported_minutes>0 AND a.local_date BETWEEN ? AND ?
		  AND COALESCE(e.changed_scope,0)=0 AND NOT EXISTS (
		    SELECT 1 FROM work_item_estimation_changes m WHERE m.work_item_id=w.id AND m.reason_code='scope_changed'
		  )
		ORDER BY w.completed_at DESC,w.id,a.local_date DESC,a.id`

func readLearningCandidates(ctx context.Context, db database.SQLExecutor, zone *time.Location, completedFrom, completedUntil string, report LearningReport) ([]LearningCandidate, error) {
	rows, err := db.QueryContext(ctx, learningCandidatesSQL, completedFrom, completedUntil, report.StartDate, report.EndDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []LearningCandidate
	for rows.Next() {
		var c LearningCandidate
		var actual LearningCandidateActual
		var completed string
		if err := rows.Scan(&c.WorkItemID, &c.Title, &completed, &c.EvidenceRevision, &c.Cohort, &c.SelectedActualID,
			&actual.ID, &actual.Revision, &actual.ReportedMinutes, &actual.LocalDate); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, completed)
		if err != nil {
			continue
		}
		c.LocalDate = at.In(zone).Format("2006-01-02")
		if c.LocalDate < report.StartDate || c.LocalDate > report.EndDate {
			continue
		}
		if len(candidates) > 0 && candidates[len(candidates)-1].WorkItemID == c.WorkItemID {
			current := &candidates[len(candidates)-1]
			current.Actuals = append(current.Actuals, actual)
		} else {
			c.Actuals = []LearningCandidateActual{actual}
			candidates = append(candidates, c)
		}
	}
	return candidates, rows.Err()
}

func groupLearningEvidence(groups map[string][]LearningEvidence) []LearningGroup {
	var out []LearningGroup
	for name, evidence := range groups {
		g := LearningGroup{Name: name, Evidence: evidence}
		days := map[string]bool{}
		ratios := make([]float64, 0, len(evidence))
		for _, e := range evidence {
			days[e.LocalDate] = true
			ratios = append(ratios, float64(e.ActualMinutes)/float64(e.OriginalMinutes))
		}
		sort.Float64s(ratios)
		middle := len(ratios) / 2
		g.MedianRatio = ratios[middle]
		if len(ratios)%2 == 0 {
			g.MedianRatio = (ratios[middle-1] + ratios[middle]) / 2
		}
		g.DistinctDays = len(days)
		g.EnoughEvidence = len(evidence) >= learningMinTasks && len(days) >= learningMinDays
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b LearningGroup) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func qualifyReserveOffer(ctx context.Context, db database.SQLExecutor, profile workspace.Profile, report LearningReport) (*LearningOffer, error) {
	if profile.DailyCapacityMinutes < 0 || profile.DailyCapacityMinutes > 24*60 ||
		profile.ReserveMinutes < 0 || profile.ReserveMinutes >= 24*60-reserveStep ||
		profile.DailyCapacityMinutes-profile.ReserveMinutes <= reserveStep {
		return nil, nil
	}
	hasCohort := slices.ContainsFunc(report.Groups, func(g LearningGroup) bool { return g.EnoughEvidence })
	if !hasCohort {
		return nil, nil
	}
	lastApplied, err := lastLearningDecision(ctx, db, true)
	if err != nil {
		return nil, err
	}
	plans, err := readCoveredPlans(ctx, db, report.StartDate, report.EndDate)
	if err != nil {
		return nil, err
	}
	for _, g := range report.Groups {
		if !g.EnoughEvidence {
			continue
		}
		proofs := excessCoveredDays(g, plans, profile, lastApplied)
		if len(proofs) < learningMinDays {
			continue
		}
		// Only the supporting dates and observations give the offer identity.
		// Reopening with a different window cannot repeat the same adjustment.
		evidenceKey := learningDigest(struct {
			Cohort string
			Days   []coveredDay
		}{g.Name, proofs})
		var used bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM review_learning_decisions WHERE evidence_key=?)`, evidenceKey).Scan(&used); err != nil {
			return nil, err
		}
		if used {
			continue
		}
		previousReserve := int32(profile.ReserveMinutes)
		offer := &LearningOffer{EvidenceKey: evidenceKey, Cohort: g.Name, PreviousReserve: previousReserve, OfferedReserve: previousReserve + reserveStep,
			ProfileRevision: profile.Revision, SampleCount: len(g.Evidence)}
		for _, day := range proofs {
			offer.CoveredDates = append(offer.CoveredDates, day.Date)
		}
		offer.ID = learningDigest(offer)
		return offer, nil
	}
	return nil, nil
}

type plannedGroup struct {
	Date, WorkID  string
	Minutes, Days int64
}
type coveredDay struct {
	Date            string
	Planned, Actual int64
	Evidence        []string
}

func readCoveredPlans(ctx context.Context, db database.SQLExecutor, start, end string) ([]plannedGroup, error) {
	rows, err := db.QueryContext(ctx, `WITH day_counts AS (
		SELECT work_item_id,COUNT(DISTINCT local_date) days FROM calendar_allocations WHERE state='accepted' GROUP BY work_item_id
	) SELECT a.local_date,a.work_item_id,SUM(a.duration_minutes),d.days FROM calendar_allocations a
		JOIN day_counts d ON d.work_item_id=a.work_item_id WHERE a.state='accepted' AND a.local_date BETWEEN ? AND ?
		GROUP BY a.local_date,a.work_item_id,d.days ORDER BY a.local_date,a.work_item_id`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []plannedGroup
	for rows.Next() {
		var p plannedGroup
		if err := rows.Scan(&p.Date, &p.WorkID, &p.Minutes, &p.Days); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

func excessCoveredDays(group LearningGroup, plans []plannedGroup, profile workspace.Profile, lastDecision *LearningDecision) []coveredDay {
	confirmed := make(map[string]LearningEvidence, len(group.Evidence))
	for _, e := range group.Evidence {
		confirmed[e.WorkItemID] = e
	}
	var out []coveredDay
	cutoff := ""
	if lastDecision != nil && lastDecision.Choice == "accept" {
		zone, _ := time.LoadLocation(profile.Timezone)
		cutoff = time.Unix(lastDecision.DecidedAt, 0).In(zone).Format("2006-01-02")
	}
	for i := 0; i < len(plans); {
		date := plans[i].Date
		result := coveredDay{Date: date}
		valid := date > cutoff
		for i < len(plans) && plans[i].Date == date {
			p := plans[i]
			i++
			e, found := confirmed[p.WorkID]
			if !found || p.Days != 1 || e.LocalDate != date {
				valid = false
				continue
			}
			result.Planned += p.Minutes
			result.Actual += e.ActualMinutes
			result.Evidence = append(result.Evidence, fmt.Sprintf("%s:%d", e.ActualID, e.ActualRevision))
		}
		if valid && result.Planned >= int64(profile.DailyCapacityMinutes-profile.ReserveMinutes) && result.Actual-result.Planned >= reserveStep {
			out = append(out, result)
		}
	}
	return out
}

func lastLearningDecision(ctx context.Context, db database.SQLExecutor, onlyAccepted bool) (*LearningDecision, error) {
	var d LearningDecision
	err := db.QueryRowContext(ctx, `SELECT offer_id,choice,cohort,previous_reserve,offered_reserve,profile_revision,decided_at
		FROM review_learning_decisions WHERE (?=0 OR choice='accept') ORDER BY decided_at DESC,rowid DESC LIMIT 1`, onlyAccepted).
		Scan(&d.OfferID, &d.Choice, &d.Cohort, &d.PreviousReserve, &d.OfferedReserve, &d.ProfileRevision, &d.DecidedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !ValidLearnedReserveIncrease(int64(d.PreviousReserve), int64(d.OfferedReserve)) {
		return nil, errors.New("stored learning decision has invalid reserve minutes")
	}
	return &d, nil
}

func learningDigest(input any) string {
	data, _ := json.Marshal(input)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
