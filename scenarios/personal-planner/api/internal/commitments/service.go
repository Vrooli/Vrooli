package commitments

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"personal-planner/internal/portfolioread"
)

type Service interface {
	List(context.Context) ([]Commitment, error)
	ListRevisions(context.Context, string) ([]Revision, error)
	Create(context.Context, CreateInput) (Commitment, error)
	UpdateState(context.Context, string, string, int64) (Commitment, error)
	Revise(context.Context, ReviseInput) (Commitment, Revision, error)
	GetWorkLinks(context.Context, string) (WorkLinks, error)
	ReplaceWorkLinks(context.Context, ReplaceWorkLinksInput) (WorkLinks, error)
	Link(context.Context, LinkInput) (Commitment, error)
	ResolveUpstream(ctx context.Context, id, choice string, expectedRevision int64) (Commitment, *Revision, error)
	ListForWork(context.Context, string) ([]Commitment, error)
}

type service struct {
	repo     Repository
	work     WorkItemReader
	upstream Upstream
}

const MaxWorkLinksPerCommitment = 1000

// NewService composes promises with Work existence checks and Portfolio's
// upstream facts. A nil upstream disables "source changed" detection.
func NewService(repo Repository, work WorkItemReader, upstream Upstream) Service {
	return &service{repo: repo, work: work, upstream: upstream}
}

func (s *service) List(c context.Context) ([]Commitment, error) {
	xs, err := s.repo.List(c)
	if err != nil {
		return nil, err
	}
	return s.annotate(c, xs)
}

func (s *service) ListForWork(c context.Context, workItemID string) ([]Commitment, error) {
	workItemID = strings.TrimSpace(workItemID)
	if workItemID == "" {
		return nil, ErrInvalidCommitment{"work_item_id", "required"}
	}
	xs, err := s.repo.ListForWork(c, workItemID)
	if err != nil {
		return nil, err
	}
	return s.annotate(c, xs)
}

func (s *service) one(c context.Context, x Commitment, err error) (Commitment, error) {
	if err != nil {
		return Commitment{}, err
	}
	xs, err := s.annotate(c, []Commitment{x})
	if err != nil {
		return Commitment{}, err
	}
	return xs[0], nil
}

func (s *service) Link(c context.Context, in LinkInput) (Commitment, error) {
	in.ID, in.GoalID, in.PortfolioRef = strings.TrimSpace(in.ID), strings.TrimSpace(in.GoalID), strings.TrimSpace(in.PortfolioRef)
	if in.ID == "" {
		return Commitment{}, ErrInvalidCommitment{"id", "required"}
	}
	if err := s.validateLinks(c, in.GoalID, in.PortfolioRef); err != nil {
		return Commitment{}, err
	}
	x, err := s.repo.Link(c, in)
	return s.one(c, x, err)
}

func (s *service) validateLinks(c context.Context, goalID, ref string) error {
	if ref != "" && !portfolioRef.MatchString(ref) {
		return ErrInvalidCommitment{"portfolio_ref", "use a Portfolio ref such as step:O10:M3 or line:O10"}
	}
	if goalID == "" {
		return nil
	}
	exists, err := s.repo.GoalExists(c, goalID)
	if err != nil {
		return err
	}
	if !exists {
		return ErrInvalidCommitment{"goal_id", "goal not found"}
	}
	return nil
}

// ResolveUpstream answers "Source changed". Both answers accept Portfolio's
// facts into the local planning baseline first (an idempotent local
// decision), then record the answer; accept also revises the promise.
func (s *service) ResolveUpstream(c context.Context, id, choice string, expectedRevision int64) (Commitment, *Revision, error) {
	id, choice = strings.TrimSpace(id), strings.TrimSpace(choice)
	if id == "" {
		return Commitment{}, nil, ErrInvalidCommitment{"id", "required"}
	}
	if choice != ChoiceAccept && choice != ChoiceKeep {
		return Commitment{}, nil, ErrInvalidCommitment{"choice", "must be accept or keep"}
	}
	stored, err := s.repo.Get(c, id)
	current, err := s.one(c, stored, err)
	if err != nil {
		return Commitment{}, nil, err
	}
	if current.Revision != expectedRevision {
		return Commitment{}, nil, ErrRevisionConflict{id}
	}
	change := current.Upstream
	if change == nil {
		return Commitment{}, nil, ErrInvalidCommitment{"choice", "Portfolio has no unanswered change for this promise"}
	}
	if choice == ChoiceAccept && change.Kind != UpstreamChanged {
		return Commitment{}, nil, ErrInvalidCommitment{"choice", "Portfolio no longer has a date to accept"}
	}
	if change.Kind == UpstreamChanged {
		if err := s.upstream.SetAccepted(c, change.PortfolioRef, true); err != nil {
			return Commitment{}, nil, fmt.Errorf("accept Portfolio facts: %w", err)
		}
	}
	boundary, reason := "", ""
	if choice == ChoiceAccept {
		boundary, reason = change.Boundary, "Accepted Portfolio's target "+change.Boundary
	}
	x, revision, err := s.repo.Resolve(c, id, expectedRevision, change.Fingerprint(), boundary, reason)
	if err != nil {
		return Commitment{}, nil, err
	}
	x, err = s.one(c, x, nil)
	return x, revision, err
}

// annotate attaches Portfolio's unanswered upstream change to promises
// that follow a Portfolio ref.
func (s *service) annotate(c context.Context, xs []Commitment) ([]Commitment, error) {
	if s.upstream == nil {
		return xs, nil
	}
	following := false
	for _, x := range xs {
		following = following || x.PortfolioRef != ""
	}
	if !following {
		return xs, nil
	}
	snapshot, err := s.upstream.Current(c)
	if err != nil {
		return nil, fmt.Errorf("read Portfolio facts: %w", err)
	}
	byRef := make(map[string]portfolioread.Tracked, len(snapshot.Items))
	for _, row := range snapshot.Items {
		byRef[row.Item.Ref] = row
	}
	for i := range xs {
		xs[i].Upstream = upstreamChange(xs[i], byRef)
	}
	return xs, nil
}

func upstreamChange(x Commitment, byRef map[string]portfolioread.Tracked) *UpstreamChange {
	if x.PortfolioRef == "" || (x.State != StateActive && x.State != StateProposed) {
		return nil
	}
	row, observed := byRef[x.PortfolioRef]
	if !observed {
		return nil
	}
	change := UpstreamChange{PortfolioRef: x.PortfolioRef, Title: row.Item.Title}
	switch {
	case !row.Present:
		change.Kind = UpstreamOmitted
	case row.Item.Change == "withdrawn":
		change.Kind = UpstreamWithdrawn
	case row.Item.TargetDate == "" || row.Item.TargetDate == boundaryDate(x.PromisedBoundary):
		return nil
	default:
		change.Kind, change.Boundary = UpstreamChanged, row.Item.TargetDate
	}
	if change.Fingerprint() == x.UpstreamDecision {
		return nil
	}
	return &change
}

// boundaryDate is the civil date a promised boundary names.
func boundaryDate(boundary string) string {
	if len(boundary) >= len(time.DateOnly) {
		if _, err := time.Parse(time.DateOnly, boundary[:len(time.DateOnly)]); err == nil {
			return boundary[:len(time.DateOnly)]
		}
	}
	return ""
}

// portfolioRef is Portfolio's canonical typed ref shape.
var portfolioRef = regexp.MustCompile(`^(step:[A-Z0-9]+:M[0-9]+[a-z]?|line:[A-Z0-9]+)$`)

func (s *service) GetWorkLinks(ctx context.Context, id string) (WorkLinks, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return WorkLinks{}, ErrInvalidCommitment{"commitment_id", "required"}
	}
	return s.repo.GetWorkLinks(ctx, id)
}
func (s *service) ReplaceWorkLinks(ctx context.Context, in ReplaceWorkLinksInput) (WorkLinks, error) {
	in.CommitmentID = strings.TrimSpace(in.CommitmentID)
	if in.CommitmentID == "" {
		return WorkLinks{}, ErrInvalidCommitment{"commitment_id", "required"}
	}
	seen := map[string]bool{}
	for i, id := range in.WorkItemIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return WorkLinks{}, ErrInvalidCommitment{"work_item_ids", "must not contain empty IDs"}
		}
		if seen[id] {
			return WorkLinks{}, ErrInvalidCommitment{"work_item_ids", "duplicate IDs are not allowed"}
		}
		seen[id] = true
		in.WorkItemIDs[i] = id
	}
	if in.ExpectedRevision < 0 {
		return WorkLinks{}, ErrInvalidCommitment{"expected_revision", "must be nonnegative"}
	}
	if len(in.WorkItemIDs) > MaxWorkLinksPerCommitment {
		return WorkLinks{}, ErrInvalidCommitment{"work_item_ids", "exceeds the maximum number of linked work items"}
	}
	if len(in.WorkItemIDs) > 0 {
		if s.work == nil {
			return WorkLinks{}, ErrWorkItemLookupUnavailable{}
		}
		exists, err := s.work.ExistingWorkItemIDs(ctx, in.WorkItemIDs)
		if err != nil {
			return WorkLinks{}, err
		}
		for _, id := range in.WorkItemIDs {
			if !exists[id] {
				return WorkLinks{}, ErrWorkItemNotFound{id}
			}
		}
	}
	return s.repo.ReplaceWorkLinks(ctx, in)
}

func (s *service) ListRevisions(ctx context.Context, id string) ([]Revision, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrInvalidCommitment{"commitment_id", "required"}
	}
	return s.repo.ListRevisions(ctx, id)
}

func (s *service) Create(c context.Context, in CreateInput) (Commitment, error) {
	if strings.TrimSpace(in.Result) == "" {
		return Commitment{}, ErrInvalidCommitment{"result", "required"}
	}
	boundary := strings.TrimSpace(in.PromisedBoundary)
	if err := validatePromisedBoundary(boundary); err != nil {
		return Commitment{}, err
	}
	state := strings.TrimSpace(in.State)
	if state == "" {
		state = StateProposed
	}
	if !validState(state) {
		return Commitment{}, ErrInvalidCommitment{"state", "must be proposed, active, fulfilled, or cancelled"}
	}
	timezone := strings.TrimSpace(in.Timezone)
	if timezone == "" {
		timezone = "UTC"
	}
	goalID, ref := strings.TrimSpace(in.GoalID), strings.TrimSpace(in.PortfolioRef)
	if err := s.validateLinks(c, goalID, ref); err != nil {
		return Commitment{}, err
	}
	x, err := s.repo.Create(c, Commitment{GoalID: goalID, PortfolioRef: ref, Result: strings.TrimSpace(in.Result), DefinitionOfDone: strings.TrimSpace(in.DefinitionOfDone), PromisedBoundary: boundary, Timezone: timezone, Beneficiary: strings.TrimSpace(in.Beneficiary), Assumptions: strings.TrimSpace(in.Assumptions), ScopeExclusions: strings.TrimSpace(in.ScopeExclusions), State: state, Risk: RiskUnknown, AcknowledgmentStatus: AcknowledgmentUnknown, Revision: 1})
	return s.one(c, x, err)
}

func (s *service) UpdateState(c context.Context, id, state string, revision int64) (Commitment, error) {
	if strings.TrimSpace(id) == "" {
		return Commitment{}, ErrInvalidCommitment{"id", "required"}
	}
	if !validState(strings.TrimSpace(state)) {
		return Commitment{}, ErrInvalidCommitment{"state", "must be proposed, active, fulfilled, or cancelled"}
	}
	x, err := s.repo.UpdateState(c, id, strings.TrimSpace(state), revision)
	return s.one(c, x, err)
}

func (s *service) Revise(c context.Context, in ReviseInput) (Commitment, Revision, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Commitment{}, Revision{}, ErrInvalidCommitment{"id", "required"}
	}
	boundary := strings.TrimSpace(in.PromisedBoundary)
	if err := validatePromisedBoundary(boundary); err != nil {
		return Commitment{}, Revision{}, err
	}
	ack := strings.TrimSpace(in.AcknowledgmentStatus)
	if ack == "" {
		ack = AcknowledgmentUnknown
	}
	x, revision, err := s.repo.Revise(c, ReviseInput{ID: strings.TrimSpace(in.ID), PromisedBoundary: boundary, Assumptions: strings.TrimSpace(in.Assumptions), ScopeExclusions: strings.TrimSpace(in.ScopeExclusions), Reason: strings.TrimSpace(in.Reason), AcknowledgmentStatus: ack, ExpectedRevision: in.ExpectedRevision})
	if err != nil {
		return Commitment{}, Revision{}, err
	}
	x, err = s.one(c, x, nil)
	return x, revision, err
}

func validatePromisedBoundary(boundary string) error {
	for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339} {
		if _, err := time.Parse(layout, boundary); err == nil {
			return nil
		}
	}
	return ErrInvalidCommitment{"promised_boundary", "use an ISO date or date and time"}
}

func validState(state string) bool {
	return state == StateProposed || state == StateActive || state == StateFulfilled || state == StateCancelled
}
