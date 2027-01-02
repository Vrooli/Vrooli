package releasedesk

import (
	"time"
)

// Desk is the operator's durable release workspace for one ref pair. It is a
// single revisioned document: every change is a compare-and-swap on Revision.
// Area summaries live in the shared summary cache (keyed by content
// fingerprint) and AI execution lives in gct_review_jobs; the desk only points
// at them.
type Desk struct {
	ID           string              `json:"id"`
	RepositoryID string              `json:"repository_id"`
	BaseRef      string              `json:"base_ref"`
	HeadRef      string              `json:"head_ref"`
	SnapshotID   string              `json:"snapshot_id"`
	Revision     uint64              `json:"revision"`
	OpenedAt     time.Time           `json:"opened_at"`
	UpdatedAt    time.Time           `json:"updated_at"`
	PinnedAt     time.Time           `json:"pinned_at"`
	Marks        map[string]AreaMark `json:"marks,omitempty"`
	Run          Run                 `json:"run"`
	Themes       ThemeSet            `json:"themes"`
	Draft        Draft               `json:"draft"`
	Privacy      PrivacyState        `json:"privacy"`
	Version      string              `json:"version,omitempty"`
	Movement     *Movement           `json:"movement,omitempty"`
}

type AreaMark struct {
	Highlighted   bool      `json:"highlighted,omitempty"`
	Excluded      bool      `json:"excluded,omitempty"`
	ManualSummary string    `json:"manual_summary,omitempty"`
	ManualAt      time.Time `json:"manual_at,omitempty"`
}

// AreaJob is the current advisory job for one area in this desk.
type AreaJob struct {
	JobID           string    `json:"job_id"`
	Fingerprint     string    `json:"fingerprint"`
	Tier            string    `json:"tier"`
	State           string    `json:"state,omitempty"` // queued, running, succeeded, failed, cancelled
	Error           string    `json:"error,omitempty"`
	ErrorCode       string    `json:"error_code,omitempty"`
	Retryable       bool      `json:"retryable,omitempty"`
	Tokens          int64     `json:"tokens,omitempty"`
	Charge          int64     `json:"charge,omitempty"`
	ChargeKnown     bool      `json:"charge_known,omitempty"`
	ExecutionMillis int64     `json:"execution_millis,omitempty"` // Measured by the execution owner, independent of desk polling.
	DurationMs      int64     `json:"duration_ms,omitempty"`
	FinishedAt      time.Time `json:"finished_at,omitempty"`
	// Force skips the summary cache (an explicit Redo or Retry).
	Force bool `json:"force,omitempty"`
}

type AreaRun struct {
	State      string             `json:"state,omitempty"` // idle, running, succeeded, partial, cancelled
	Tier       string             `json:"tier,omitempty"`
	RequestKey string             `json:"request_key,omitempty"`
	Pending    []string           `json:"pending,omitempty"`
	Active     map[string]AreaJob `json:"active,omitempty"`
	Jobs       map[string]AreaJob `json:"jobs,omitempty"` // latest job per area, including finished
	Requested  []string           `json:"requested,omitempty"`
	StartedAt  time.Time          `json:"started_at,omitempty"`
	FinishedAt time.Time          `json:"finished_at,omitempty"`
	Cached     int                `json:"cached,omitempty"`
}

type StageRun struct {
	JobID      string    `json:"job_id,omitempty"`
	State      string    `json:"state,omitempty"` // idle, running, succeeded, failed, cancelled
	RequestKey string    `json:"request_key,omitempty"`
	Note       string    `json:"note,omitempty"`
	Error      string    `json:"error,omitempty"`
	ErrorCode  string    `json:"error_code,omitempty"`
	Retryable  bool      `json:"retryable,omitempty"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Applied    bool      `json:"applied,omitempty"`
}

type Run struct {
	Superseded []string            `json:"superseded,omitempty"`
	Areas      AreaRun             `json:"areas"`
	Themes     StageRun            `json:"themes"`
	Draft      StageRun            `json:"draft"`
	Sections   map[string]StageRun `json:"sections,omitempty"`
}

type Theme struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Tagline  string   `json:"tagline,omitempty"`
	AreaKeys []string `json:"area_keys"`
	Edited   bool     `json:"edited,omitempty"`
}

type ThemeSet struct {
	Themes        []Theme   `json:"themes,omitempty"`
	ProposedAt    time.Time `json:"proposed_at,omitempty"`
	Note          string    `json:"note,omitempty"`
	OperatorMoves int       `json:"operator_moves,omitempty"`
	Revision      uint64    `json:"revision,omitempty"`
}

type Block struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // paragraph or bullet
	Label   string   `json:"label,omitempty"`
	Text    string   `json:"text"`
	Sources []string `json:"sources,omitempty"`
}

type Proposal struct {
	Basis     map[string]string `json:"basis,omitempty"`
	Heading   string            `json:"heading"`
	Markdown  string            `json:"markdown"`
	Blocks    []Block           `json:"blocks,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	Note      string            `json:"note,omitempty"`
}

type Section struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	ThemeID     string    `json:"theme_id,omitempty"`
	Heading     string    `json:"heading"`
	Markdown    string    `json:"markdown"`
	Blocks      []Block   `json:"blocks,omitempty"`
	Edited      bool      `json:"edited,omitempty"`
	EditedAt    time.Time `json:"edited_at,omitempty"`
	GeneratedAt time.Time `json:"generated_at,omitempty"`
	Proposal    *Proposal `json:"proposal,omitempty"`
	AreaKeys    []string  `json:"area_keys,omitempty"`
	Revision    uint64    `json:"revision,omitempty"`
	// Fingerprints of the areas behind this section when it was written.
	Basis map[string]string `json:"basis,omitempty"`
	// Removing a privacy finding protects the section from regeneration while
	// leaving the other generated claims subject to evidence review.
	PrivacyEditOnly bool `json:"privacy_edit_only,omitempty"`
}

type DraftVersion struct {
	Number    int       `json:"number"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
	Label     string    `json:"label"`
}

type Draft struct {
	Title       string         `json:"title,omitempty"`
	TitleEdited bool           `json:"title_edited,omitempty"`
	Sections    []Section      `json:"sections,omitempty"`
	WrittenAt   time.Time      `json:"written_at,omitempty"`
	Style       string         `json:"style,omitempty"`
	Versions    []DraftVersion `json:"versions,omitempty"`
}

type PrivacyState struct {
	// Kept records findings the operator reviewed and chose to keep, by ID.
	Kept map[string]time.Time `json:"kept,omitempty"`
	// Removed records findings whose text the desk deleted at the operator's
	// request, by ID, so the audit trail survives the text change.
	Removed map[string]ResolvedFinding `json:"removed,omitempty"`
	// Terms are operator-listed private words (partner names, unpublished
	// plan titles) checked in addition to the built-in rules.
	Terms []PrivateTerm `json:"terms,omitempty"`
}

type ResolvedFinding struct {
	Category string    `json:"category"`
	Excerpt  string    `json:"excerpt"`
	Section  string    `json:"section"`
	Heading  string    `json:"heading"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

type Movement struct {
	Moved         bool      `json:"moved"`
	PinnedHead    string    `json:"pinned_head"`
	CurrentHead   string    `json:"current_head"`
	NewCommits    int       `json:"new_commits"`
	AffectedAreas []string  `json:"affected_areas,omitempty"`
	BaseMoved     bool      `json:"base_moved,omitempty"`
	PinnedBase    string    `json:"pinned_base,omitempty"`
	CurrentBase   string    `json:"current_base,omitempty"`
	Rewritten     bool      `json:"rewritten,omitempty"`
	CheckedAt     time.Time `json:"checked_at"`
	Detail        string    `json:"detail,omitempty"`
}

func (d *Desk) mark(key string) AreaMark {
	if d.Marks == nil {
		return AreaMark{}
	}
	return d.Marks[key]
}

func (d *Desk) setMark(key string, mark AreaMark) {
	if d.Marks == nil {
		d.Marks = map[string]AreaMark{}
	}
	if mark == (AreaMark{}) {
		delete(d.Marks, key)
		return
	}
	d.Marks[key] = mark
}

func (d *Desk) section(id string) (*Section, bool) {
	for i := range d.Draft.Sections {
		if d.Draft.Sections[i].ID == id {
			return &d.Draft.Sections[i], true
		}
	}
	return nil, false
}

func (d *Desk) themeOf(areaKey string) string {
	for _, theme := range d.Themes.Themes {
		for _, key := range theme.AreaKeys {
			if key == areaKey {
				return theme.ID
			}
		}
	}
	return ""
}

func (d *Desk) addVersion(author, label string, now time.Time) {
	d.Draft.Versions = append(d.Draft.Versions, DraftVersion{Number: len(d.Draft.Versions) + 1, Author: author, CreatedAt: now, Label: label})
	if len(d.Draft.Versions) > 50 {
		d.Draft.Versions = d.Draft.Versions[len(d.Draft.Versions)-50:]
	}
}
