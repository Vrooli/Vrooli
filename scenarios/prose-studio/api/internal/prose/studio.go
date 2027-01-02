package prose

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"prose-studio/internal/jobs"
	"prose-studio/internal/models"
)

//go:embed library
var library embed.FS

type Situation struct {
	NamedDraft     bool     `json:"namedDraft,omitempty"`
	TimedScript    bool     `json:"timedScript,omitempty"`
	Pinned         bool     `json:"pinned,omitempty"`
	ReaderProfile  string   `json:"readerProfile,omitempty"`
	WordsPerMinute int      `json:"wordsPerMinute,omitempty"`
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	Instructions   string   `json:"instructions"`
	Skills         []string `json:"skills"`
	Examples       []string `json:"examples"`
	Sources        []string `json:"sources,omitempty"`
}
type Brief struct {
	Showcase        bool            `json:"showcase,omitempty"`
	MaterialFrom    string          `json:"materialFrom,omitempty"`
	Passage         *string         `json:"passage,omitempty"`
	RevisionOf      string          `json:"revisionOf,omitempty"`
	Version         int             `json:"version,omitempty"`
	Voice           string          `json:"voice,omitempty"`
	BrowserSources  []BrowserSource `json:"browserSources,omitempty"`
	OpeningID       string          `json:"openingId,omitempty"`
	FactIDs         []string        `json:"factIds,omitempty"`
	Message         string          `json:"message"`
	Situation       string          `json:"situation,omitempty"`
	Draft           string          `json:"draft,omitempty"`
	Context         string          `json:"context,omitempty"`
	Model           string          `json:"model,omitempty"`
	LocalOnly       bool            `json:"localOnly,omitempty"`
	CreativeFreedom string          `json:"creativeFreedom,omitempty"`
	ResearchQuery   string          `json:"researchQuery,omitempty"`
	SourceURLs      []string        `json:"sourceUrls,omitempty"`
	Research        bool            `json:"research,omitempty"`
	Count           int             `json:"count,omitempty"`
	Mode            string          `json:"mode,omitempty"`
	Preview         bool            `json:"preview,omitempty"`
	Route           string          `json:"route,omitempty"`
}
type Run struct {
	PrivateVoice *models.Binding `json:"privateVoice,omitempty"`

	OriginalBrief string                `json:"originalBrief,omitempty"`
	RecoveredFrom string                `json:"recoveredFrom,omitempty"`
	VoiceVersions []VoiceVersion        `json:"voiceVersions,omitempty"`
	Timing        *NarrationTiming      `json:"timing,omitempty"`
	ScriptTiming  *ScriptTiming         `json:"scriptTiming,omitempty"`
	Material      *jobs.WritingMaterial `json:"material,omitempty"`
	Claims        [][]jobs.ClaimReview  `json:"claims,omitempty"`
	// Grounding compares original drafts with retrieved passages or a writer's
	// numbered essay context. Matches are lexical hints for review.
	Grounding [][]GroundingFinding `json:"grounding,omitempty"`
	ID        string               `json:"id"`
	Status    string               `json:"status"`
	Request   Brief                `json:"request"`
	Situation *Situation           `json:"situation,omitempty"`
	Guidance  []string             `json:"guidance,omitempty"`
	Evidence  *ResearchEvidence    `json:"evidence,omitempty"`
	Sources   []string             `json:"sources,omitempty"`
	Drafts    []string             `json:"drafts,omitempty"`
	// AcceptedProse preserves prose from already-validated scene beats when a
	// later staged beat fails. It is recovery material only: Drafts stays empty
	// until the complete chapter is accepted.
	AcceptedProse string                  `json:"acceptedProse,omitempty"`
	AuthorChecks  []CandidateAuthorChecks `json:"authorChecks,omitempty"`
	Error         string                  `json:"error,omitempty"`
	CreatedAt     string                  `json:"createdAt"`
	Model         string                  `json:"model,omitempty"`
	Steps         []WritingStep           `json:"steps,omitempty"`
	LengthRepair  *LengthRepairLog        `json:"lengthRepair,omitempty"`
}
type Studio struct {
	contentDesk func(context.Context) (contentClient, error)
	service     *Service
	wake        chan struct{}
	skills      func(context.Context, []string) ([]string, error)
	research    func(context.Context, string, []string) (*ResearchEvidence, error)
}

func NewStudio(s *Service) *Studio {
	return &Studio{service: s, contentDesk: resolveContentDesk, wake: make(chan struct{}, 1), skills: readSkills, research: researchAnswer}
}

var slug = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,95}$")

func (v *Situation) validate() error {
	v.Title = strings.TrimSpace(v.Title)
	if !slug.MatchString(v.ID) || v.Title == "" || strings.TrimSpace(v.Instructions) == "" {
		return errors.New("a lowercase slug, title and writing instructions are required")
	}
	switch v.ReaderProfile {
	case "", "general", "resume", "cover-letter":
	default:
		return errors.New("unknown reader profile")
	}
	if v.WordsPerMinute < 0 || v.WordsPerMinute > 400 {
		return errors.New("invalid speaking pace")
	}
	if err := v.validateSkills(); err != nil {
		return err
	}
	if v.Skills == nil {
		v.Skills = []string{}
	}
	if v.Examples == nil {
		v.Examples = []string{}
	}
	return nil
}

func (s *Studio) PutSituation(ctx context.Context, v Situation) (Situation, error) {
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	if err := v.validate(); err != nil {
		return v, err
	}
	b, _ := json.Marshal(v)
	_, err := s.service.db.ExecContext(ctx, "INSERT INTO studio_situations(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", v.ID, string(b))
	return v, err
}

func loadLibrarySituations(add func([]byte) error) error {
	files, err := library.ReadDir("library")
	if err != nil {
		return err
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		b, err := library.ReadFile("library/" + f.Name())
		if err != nil {
			return err
		}
		if err = add(b); err != nil {
			return fmt.Errorf("%s: %w", f.Name(), err)
		}
	}
	return nil
}

func (s *Studio) Situations(ctx context.Context) ([]Situation, error) {
	byID := map[string]Situation{}
	add := func(b []byte) error {
		var v Situation
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		if err := v.validate(); err != nil {
			return err
		}
		byID[v.ID] = v
		return nil
	}
	if err := loadLibrarySituations(add); err != nil {
		return nil, err
	}
	rows, err := s.service.db.QueryContext(ctx, "SELECT payload FROM studio_situations")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = add(b); err != nil {
			return nil, err
		}
	}
	out := make([]Situation, 0, len(byID))
	for _, v := range byID {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, rows.Err()
}

func (s *Studio) Run(ctx context.Context, id string) (Run, error) {
	var b []byte
	var r Run
	err := s.service.db.QueryRowContext(ctx, "SELECT payload FROM studio_runs WHERE id=?", id).Scan(&b)
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	return r, err
}

func (s *Studio) Runs(ctx context.Context) ([]Run, error) {
	rows, err := s.service.db.QueryContext(ctx, "SELECT payload FROM studio_runs WHERE NOT EXISTS (SELECT 1 FROM desk_requests WHERE run_id=studio_runs.id) AND coalesce(json_extract(payload,'$.request.showcase'),0)=0 ORDER BY created DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var b []byte
		var r Run
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Studio) persist(ctx context.Context, r Run) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.service.db.ExecContext(ctx, "INSERT INTO studio_runs(id,created,status,payload) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,payload=excluded.payload", r.ID, r.CreatedAt, r.Status, string(b))
	return err
}

func (b *Brief) validateOrigin() error {
	if b.Showcase && (b.Situation == "" || b.RevisionOf != "" || b.Preview) {
		return errors.New("start a showcase example with an explicit situation and no preview or revision. Revisions inherit the source collection")
	}
	if b.MaterialFrom != "" {
		if b.RevisionOf != "" || b.OpeningID != "" || len(b.FactIDs) != 0 || b.Research {
			return errors.New("materialFrom reuses a saved selection locally. Omit revisionOf, openingId, factIds and research")
		}
		b.LocalOnly = true
	}
	return nil
}

func (s *Studio) Submit(ctx context.Context, b Brief, manual bool) (Run, error) {
	if err := b.validateOrigin(); err != nil {
		return Run{}, err
	}
	if b.RevisionOf != "" {
		return s.revise(ctx, b, manual)
	}
	if b.Passage != nil {
		return Run{}, errors.New("passage requires revisionOf")
	}
	if b.Version != 0 {
		return Run{}, errors.New("version requires revisionOf")
	}
	return s.submit(ctx, b, manual, nil)
}

func (s *Studio) submit(ctx context.Context, b Brief, manual bool, parent *Run) (Run, error) {
	r, err := s.prepareSubmission(ctx, b, manual, parent)
	if err != nil {
		return r, err
	}
	return s.enqueue(ctx, r, manual)
}

func (s *Studio) prepareSubmission(ctx context.Context, b Brief, manual bool, parent *Run) (Run, error) {
	var r Run
	if parent != nil {
		r.RecoveredFrom = parent.ID
		if len(parent.Request.SourceURLs) > 0 && len(parent.Evidence.Citations) > 0 {
			r.Evidence = &ResearchEvidence{Citations: append([]ResearchCitation(nil), parent.Evidence.Citations...)}
		}
	}
	if manual {
		if strings.TrimSpace(b.Draft) == "" {
			return r, errors.New("a draft is required")
		}
	} else if strings.TrimSpace(b.Message) == "" {
		return r, ErrEmptyQuery
	}
	if err := b.setWritingDefaults(); err != nil {
		return r, err
	}
	if err := s.prepareVoice(ctx, &b, &r); err != nil {
		return r, err
	}
	if err := s.resolveWritingContext(ctx, b, parent, &r); err != nil {
		return r, err
	}
	return s.prepareRun(r, b, manual)
}

func (b *Brief) setWritingDefaults() error {
	if b.CreativeFreedom == "" {
		b.CreativeFreedom = "adaptive"
	}
	if _, ok := creativeDirections[b.CreativeFreedom]; !ok {
		return errors.New("choose strict, adaptive or open creative freedom")
	}
	if b.Count == 0 {
		b.Count = 2
	}
	if b.Count < 1 || b.Count > 2 {
		return errors.New("choose one or two drafts")
	}
	if b.Mode == "" {
		b.Mode = "completion"
	}
	if b.Mode != "completion" && b.Mode != "agent" {
		return errors.New("choose completion or agent mode")
	}
	if !validRewriteRoute(b.Route) {
		return errors.New("unknown rewrite route")
	}
	if b.Route == RewriteRouteInstructional && b.Passage != nil {
		return errors.New("the instructional rewrite route applies to the whole piece, not a passage")
	}
	return b.validateResearch()
}

func (s *Studio) prepareVoice(ctx context.Context, b *Brief, r *Run) error {
	if b.Voice != "" {
		b.LocalOnly = true
		refs, err := s.pinVoice(ctx, b.Voice)
		if err != nil {
			return err
		}
		if _, err = s.voiceInput(ctx, refs); err != nil {
			return err
		}
		r.VoiceVersions = refs
	}
	if b.LocalOnly && b.Research {
		return errors.New("web research requires permission to send a query off this host")
	}
	return nil
}

func (s *Studio) resolveWritingContext(ctx context.Context, b Brief, parent, r *Run) error {
	if parent != nil && parent.Situation != nil && len(parent.Guidance) > 0 {
		// Failed lookups occur after guidance and factual material are resolved.
		// Keep that exact snapshot even if the playbook or fact bank has changed.
		r.Situation = parent.Situation
		r.Guidance = parent.Guidance
		r.Material = parent.Material
		return nil
	}
	if b.Situation != "" {
		list, err := s.Situations(ctx)
		if err != nil {
			return err
		}
		for _, v := range list {
			if v.ID == b.Situation {
				r.Situation = &v
				break
			}
		}
		if r.Situation == nil {
			return errors.New("unknown situation")
		}
	}
	material, err := s.materialFor(ctx, b)
	if err != nil {
		return err
	}
	r.Material = material
	return nil
}

// A new format gets its own guidance. Only the explicit evidence selection
// crosses this boundary, never a generated draft or the old private context.
func (s *Studio) materialFor(ctx context.Context, b Brief) (*jobs.WritingMaterial, error) {
	if b.MaterialFrom == "" {
		return jobs.WritingSelection(ctx, s.service.db, b.OpeningID, b.FactIDs)
	}
	old, err := s.Run(ctx, b.MaterialFrom)
	if err != nil {
		return nil, err
	}
	if old.Status != "done" || len(old.Drafts) == 0 || old.Material == nil || (old.Material.Opening == nil && len(old.Material.Facts) == 0) {
		return nil, errors.New("select a completed run with saved job material")
	}
	return old.Material, nil
}

func (s *Studio) prepareRun(r Run, b Brief, manual bool) (Run, error) {
	if b.Model != "" && !models.SupportsRole(b.Model) && !(manual && b.RevisionOf != "" && b.Model == "author.generator") {
		return r, errors.New("unknown writing role. Choose a writing role in Models & corpora or use prose-studio write models, then start a new run")
	}
	r.ID = uuid.NewString()
	r.Request = b
	r.CreatedAt = s.service.now().UTC().Format(time.RFC3339Nano)
	r.Status = "queued"
	if manual {
		r.Status = "done"
		r.Drafts = []string{b.Draft}
		r.attachBrowserSources()
		r.reviewClaims()
		r.refreshAuthorChecks()
	}
	return r, nil
}

func (s *Studio) enqueue(ctx context.Context, r Run, manual bool) (Run, error) {
	if err := s.persist(ctx, r); err != nil {
		return r, err
	}
	if !manual {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return r, nil
}

// One worker per scenario process bounds local inference pressure. Never
// automatically replay a potentially billed call interrupted by a restart.
func (s *Studio) Start(ctx context.Context) error {
	_, err := s.service.db.ExecContext(ctx, `UPDATE studio_runs SET status='failed',payload=json_set(payload,'$.status','failed','$.error','Interrupted by restart. Review the brief and retry.') WHERE status='running'`)
	if err != nil {
		return err
	}
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			err := s.next(ctx)
			if err == nil {
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				slog.Error("studio queue", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			case <-ticker.C:
			}
		}
	}()
	return nil
}

func (s *Studio) next(ctx context.Context) error {
	var id string
	if err := s.service.db.QueryRowContext(ctx, "SELECT id FROM studio_runs WHERE status='queued' ORDER BY created LIMIT 1").Scan(&id); err != nil {
		return err
	}
	r, err := s.Run(ctx, id)
	if err != nil {
		return err
	}
	r.Status = "running"
	// Claim the job only if cancellation or another worker did not win.
	claim, err := s.service.db.ExecContext(ctx, "UPDATE studio_runs SET status='running',payload=json_set(payload,'$.status','running') WHERE id=? AND status='queued'", id)
	if err != nil {
		return err
	}
	if n, err := claim.RowsAffected(); err != nil || n == 0 {
		return err
	}
	job, cancel := context.WithTimeout(ctx, 60*time.Minute)
	defer cancel()
	if err = s.compose(job, &r); err != nil {
		r.Status = "failed"
		r.Error = err.Error()
	} else {
		r.Status = "done"
	}
	r.reviewClaims()
	r.refreshAuthorChecks()
	return s.persist(ctx, r)
}

func (r *Run) reviewClaims() {
	if r.Material != nil {
		r.Claims = nil
		for _, draft := range r.Drafts {
			r.Claims = append(r.Claims, jobs.ReviewClaims(draft, r.Material.Facts))
		}
	}
	if refs := r.attributionSources(); len(refs) > 0 {
		r.Grounding = nil
		for _, draft := range r.Drafts {
			r.Grounding = append(r.Grounding, GroundDraft(draft, refs))
		}
	}
}
