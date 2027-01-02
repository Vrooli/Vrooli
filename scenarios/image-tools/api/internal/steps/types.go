package steps

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"image-tools/internal/jobs"
	"image-tools/internal/storage"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

var (
	ErrConflict = errors.New("this picture changed in another window. Reopen it to edit the latest version")
	ErrNotFound = errors.New("picture or revision not found")
)

type Result struct {
	Cover  bool   `json:"cover,omitempty"`
	Ref    string `json:"ref"`
	Recipe string `json:"recipe"`
	JobID  string `json:"job_id,omitempty"`
	Model  string `json:"model,omitempty"`
	Seed   int64  `json:"seed"`
}

type Plate struct {
	Ref    string `json:"ref"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Step struct {
	GenerationOnly bool           `json:"generation_only,omitempty"`
	Plates         []Plate        `json:"plates,omitempty"`
	ID             string         `json:"id"`
	Tool           string         `json:"tool"`
	Params         map[string]any `json:"params,omitempty"`
	Off            bool           `json:"off,omitempty"`
	From           string         `json:"from,omitempty"`
	InputRef       string         `json:"input_ref,omitempty"`
	ReferenceStep  string         `json:"reference_step,omitempty"`
	ReferenceRef   string         `json:"reference_ref,omitempty"`
	MaskRef        string         `json:"mask_ref,omitempty"`
	Model          string         `json:"model,omitempty"`
	Seed           *int64         `json:"seed,omitempty"`
	UseRef         string         `json:"use_ref,omitempty"`
}

// Planned is computed by the server. A client cannot forge a made recipe.
type Planned struct {
	Cover bool `json:"cover,omitempty"`
	Step
	Recipe    string   `json:"recipe"`
	State     string   `json:"state"`
	Slow      bool     `json:"slow"`
	ResultRef string   `json:"result_ref,omitempty"`
	JobID     string   `json:"job_id,omitempty"`
	Error     string   `json:"error,omitempty"`
	Results   []Result `json:"results,omitempty"`
}

type Input struct {
	ToolName
	BaseRevision string   `json:"base_revision,omitempty"`
	PhotoID      string   `json:"photo_id,omitempty"`
	InputRef     string   `json:"input_ref,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Title        string   `json:"title,omitempty"`
	Asks         []string `json:"asks,omitempty"`
	Steps        []Step   `json:"steps"`
}

type Version struct {
	Cover     bool   `json:"cover,omitempty"`
	Revision  string `json:"revision"`
	CreatedAt string `json:"created_at"`
	ResultRef string `json:"result_ref,omitempty"`
}

// ActiveJob is read with the revision. It is never part of a user's
// declaration or cache key. Job payloads and host diagnostics stay in Jobs.
type ActiveJob struct {
	Shortfall    *jobs.Shortfall `json:"shortfall,omitempty"`
	WaitingSince *time.Time      `json:"waiting_since,omitempty"`
	Stage        string          `json:"stage,omitempty"`
	StartedAt    *time.Time      `json:"started_at,omitempty"`
	ID           string          `json:"id"`
	State        jobs.State      `json:"state"`
	Progress     int             `json:"progress"`
	StartAfter   string          `json:"start_after,omitempty"`
	CapacityWait bool            `json:"capacity_wait,omitempty"`
	Retrying     bool            `json:"retrying,omitempty"`
}

type Picture struct {
	ReviewStage string     `json:"review_stage,omitempty"`
	ActiveJob   *ActiveJob `json:"active_job,omitempty"`
	InputCover  bool       `json:"input_cover,omitempty"`
	ToolName
	Builtin bool `json:"builtin,omitempty"`
	Version
	ID       string    `json:"id"`
	PhotoID  string    `json:"photo_id,omitempty"`
	InputRef string    `json:"input_ref,omitempty"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Asks     []string  `json:"asks,omitempty"`
	Steps    []Planned `json:"steps"`
	Versions []Version `json:"versions"`
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
}

type Database interface {
	jobs.SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Queue interface {
	Recorder
	Get(context.Context, string) (jobs.Job, error)
	Wait(context.Context, string) (jobs.Job, error)
	GetByClientOperation(context.Context, string) (jobs.Job, error)
}

type Photos interface {
	PhotoFacts(context.Context, string, string) (string, map[string]string, error)
}

type Submission struct {
	Operation    string
	OperationID  string
	InputRef     string
	ReferenceRef string
	MaskRef      string
	Model        string
	Seed         int64
	Params       json.RawMessage
}

type Submit func(context.Context, Submission) (string, error)

type Engine struct {
	previews      previewSourceCache
	reviews       sync.Map // active instant checks, revision -> public stage
	BatchAllowed  func(context.Context) bool
	VideoModel    func(string) string
	builtins      []Picture
	DB            Database
	Blobs         Blobs
	Guard         storage.Guard
	Photos        Photos
	Jobs          Queue
	AI            Submit
	SelectAI      func(context.Context, Submission) (string, error)
	Video         Submit
	KeepMade      func(context.Context, string, string, string) (string, error)
	ProtectMade   func(context.Context, string, string, string) error
	ModelDigest   func(string) string
	AdapterDigest func(string) string
	// Lifetime belongs to the API. Disconnects never cancel accepted work.
	Lifetime      context.Context
	ResumeContext func(context.Context) context.Context
	locks         [256]sync.Mutex
}
