package studio

import "encoding/json"

type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Finding struct {
	CarriedFrom string `json:"carriedFrom,omitempty"`
	CheckKey    string `json:"checkKey,omitempty"`
	ID          string `json:"id"`
	Severity    string `json:"severity"`
	Facet       string `json:"facet"`
	State       string `json:"state"`
	Skill       string `json:"skill"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Evidence    string `json:"evidence"`
	Fix         string `json:"fix"`
}

type FeedbackEntry struct {
	ID          string           `json:"id"`
	Author      string           `json:"author"`
	Role        string           `json:"role"`
	Initials    string           `json:"initials,omitempty"`
	Body        string           `json:"body"`
	Verdict     string           `json:"verdict,omitempty"`
	Ratings     map[string]int   `json:"ratings,omitempty"`
	Markups     []map[string]any `json:"markups"`
	Attachments []map[string]any `json:"attachments"`
	CreatedAt   string           `json:"createdAt"`
}

type Feedback struct {
	Verdict     string           `json:"verdict"`
	Recorded    bool             `json:"recorded"`
	RecordedAt  string           `json:"recordedAt,omitempty"`
	Scores      map[string]int   `json:"scores"`
	Notes       string           `json:"notes"`
	Markups     []map[string]any `json:"markups"`
	Attachments []map[string]any `json:"attachments"`
	Entries     []FeedbackEntry  `json:"entries"`
}

type Check struct {
	Label  string `json:"label"`
	Status string `json:"status"`
	Note   string `json:"note"`
}

type DeviceMetrics struct {
	Perf          *int    `json:"perf,omitempty"`
	A11y          *int    `json:"a11y,omitempty"`
	BP            *int    `json:"bp,omitempty"`
	SEO           *int    `json:"seo,omitempty"`
	LCP           float64 `json:"lcp"`
	FCP           float64 `json:"fcp"`
	CLS           float64 `json:"cls"`
	TBT           float64 `json:"tbt"`
	LoadMs        float64 `json:"loadMs"`
	JSKb          float64 `json:"jsKb"`
	CSSKb         float64 `json:"cssKb"`
	FontKb        float64 `json:"fontKb"`
	ImageKb       float64 `json:"imageKb"`
	Requests      int     `json:"requests"`
	ConsoleErrors int     `json:"consoleErrors"`
}

type LighthouseInfo struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type Metrics struct {
	Desktop    DeviceMetrics  `json:"desktop"`
	Mobile     DeviceMetrics  `json:"mobile"`
	JSKb       float64        `json:"jsKb"`
	WeightKb   float64        `json:"weightKb"`
	Lighthouse LighthouseInfo `json:"lighthouse"`
	MeasuredBy string         `json:"measuredBy,omitempty"`
}

type CaptureMeta struct {
	RanAt     string `json:"ranAt"`
	Viewports string `json:"viewports"`
	Engine    string `json:"engine,omitempty"`
	Hash      string `json:"hash,omitempty"`
}

type Version struct {
	CreatedAt  string         `json:"createdAt"`
	Sequence   int            `json:"sequence"` // One-based insertion order within this work.
	Revises    string         `json:"revises,omitempty"`
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	Date       string         `json:"date"`
	Author     string         `json:"author"`
	Status     string         `json:"status"`
	Notes      string         `json:"notes"`
	Media      string         `json:"media"`
	Entry      string         `json:"entry,omitempty"`
	Regions    []string       `json:"regions,omitempty"`
	Preview    string         `json:"preview"`
	Thumb      string         `json:"thumb,omitempty"`
	ImageDims  string         `json:"imageDims,omitempty"`
	SourceHash string         `json:"sourceHash,omitempty"`
	Metrics    *Metrics       `json:"metrics"`
	Capture    *CaptureMeta   `json:"capture"`
	Checks     []Check        `json:"checks,omitempty"`
	Findings   []Finding      `json:"findings"`
	Feedback   Feedback       `json:"feedback"`
	Trace      map[string]any `json:"trace,omitempty"`
}

type Work struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"projectId"`
	Title        string          `json:"title"`
	Target       string          `json:"target"`
	Kind         string          `json:"kind"`
	FormatKey    string          `json:"formatKey"`
	FormatLabel  string          `json:"formatLabel"`
	ScopeKey     string          `json:"scopeKey"`
	ScopeLabel   string          `json:"scopeLabel"`
	Updated      string          `json:"updated"`
	Lifecycle    string          `json:"lifecycle,omitempty"`
	Archived     bool            `json:"archived"`
	PrimaryLabel string          `json:"primaryLabel,omitempty"`
	Thumb        string          `json:"thumb,omitempty"`
	Concept      json.RawMessage `json:"concept"`
	Versions     []Version       `json:"versions"`
}

type DecisionOption struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Effect string `json:"effect"`
}

type Decision struct {
	ID             string           `json:"id"`
	WorkID         string           `json:"workId"`
	VersionLabel   string           `json:"versionLabel"`
	CompareLabel   string           `json:"compareLabel,omitempty"`
	Template       string           `json:"template"`
	Status         string           `json:"status"`
	HubAsk         string           `json:"hubAsk,omitempty"`
	HubState       string           `json:"hubState,omitempty"`
	SentAt         string           `json:"sentAt,omitempty"`
	Packet         string           `json:"packet"`
	Fidelity       string           `json:"fidelity"`
	Question       string           `json:"question"`
	Recommendation string           `json:"recommendation"`
	Rationale      string           `json:"rationale"`
	ApproveEffect  string           `json:"approveEffect,omitempty"`
	Form           string           `json:"form,omitempty"`
	Options        []DecisionOption `json:"options"`
	Answer         string           `json:"answer,omitempty"`
	AnswerNote     string           `json:"answerNote,omitempty"`
	AnswerSummary  string           `json:"answerSummary,omitempty"`
	AnsweredAt     string           `json:"answeredAt,omitempty"`
}

type ReviewItem struct {
	Pending      bool      `json:"pending"`
	ID           string    `json:"id"`
	WorkID       string    `json:"workId"`
	WorkTitle    string    `json:"workTitle"`
	ProjectID    string    `json:"projectId,omitempty"`
	VersionLabel string    `json:"versionLabel"`
	Target       string    `json:"target"`
	FormatKey    string    `json:"formatKey,omitempty"`
	FormatLabel  string    `json:"formatLabel,omitempty"`
	ScopeLabel   string    `json:"scopeLabel,omitempty"`
	Media        string    `json:"media,omitempty"`
	Notes        string    `json:"notes,omitempty"`
	Status       string    `json:"status,omitempty"`
	State        string    `json:"state"`
	DecisionID   string    `json:"decisionId,omitempty"`
	Question     string    `json:"question,omitempty"`
	Verdict      string    `json:"verdict,omitempty"`
	OpenFindings int       `json:"openFindings"`
	Decision     *Decision `json:"decision,omitempty"`
}

type ReviewSummary struct {
	All         int `json:"all"`
	NeedsAnswer int `json:"needsAnswer"`
	InReview    int `json:"inReview"`
	Decided     int `json:"decided"`
}

type DecisionTemplate struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Source string `json:"source"`
	Hint   string `json:"hint"`
}

var decisionTemplates = []DecisionTemplate{
	{ID: "ux-redesign", Label: "UX redesign — today vs proposal", Source: "prompt-manager skill store · present-ux-decisions", Hint: "Today captured beside the proposal, one card per option, packet attached. Entry template: ux-decision."},
	{ID: "compare-before-after", Label: "Before / after compare", Source: "Notification Hub · compare-before-after", Hint: "One change as before and after, with a slider."},
	{ID: "choose-drafts", Label: "Choose between drafts", Source: "Notification Hub · choose-between-drafts", Hint: "Two or three finished options side by side."},
	{ID: "plan-tradeoffs", Label: "Option tradeoffs", Source: "Notification Hub · plan-tradeoffs", Hint: "Several options against a few criteria."},
	{ID: "approve-action", Label: "Single action approval", Source: "Notification Hub · approve-action", Hint: "One action: effect, risk and undo."},
	{ID: "batch-group", Label: "Batch by group", Source: "Notification Hub · batch-by-group", Hint: "A list or batch grouped so the operator switches groups on."},
}

type GenerationOutcome struct {
	WorkID      string `json:"workId"`
	Label       string `json:"label"`
	Verdict     string `json:"verdict,omitempty"`
	ExecutionID string `json:"executionId,omitempty"`
}
type GeneratorHistory struct {
	Agent    string              `json:"agent"`
	Model    string              `json:"model"`
	Outcomes []GenerationOutcome `json:"outcomes"`
}

type QualityLedger struct {
	Generators []GeneratorHistory `json:"generators"`
	Patterns   []Pattern          `json:"patterns"`
	Skills     []SkillTrust       `json:"skills"`
	Facets     []FacetCount       `json:"facets"`
	FixQueue   []FixQueueItem     `json:"fixQueue"`
}

type SkillTrust struct {
	Name             string   `json:"name"`
	Note             string   `json:"note,omitempty"`
	Score            float64  `json:"score,omitempty"`
	Trusted          bool     `json:"trusted,omitempty"`
	Reviews          int      `json:"reviews"`
	FindingsOpen     int      `json:"findingsOpen"`
	FindingsResolved int      `json:"findingsResolved"`
	Facets           []string `json:"facets,omitempty"`
	Signal           string   `json:"signal"`
}

type FacetCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Open  int    `json:"open"`
}

type FixQueueItem struct {
	WorkID       string `json:"workId"`
	VersionLabel string `json:"versionLabel"`
	FindingID    string `json:"findingId"`
	Severity     string `json:"severity"`
	State        string `json:"state"`
	Title        string `json:"title"`
	Skill        string `json:"skill"`
	Where        string `json:"where"`
}
