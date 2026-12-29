package steps

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"image-tools/internal/access"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
)

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z") }

// Only the stored revision needs input hashes. On reopening a draft, an
// updated library classification also applies to references, plates and masks.
type declaration struct {
	Picture
	Digests []string `json:"input_digests,omitempty"`
}

func inputCover(ctx context.Context, hashes []string) bool {
	d := safety.FromContext(ctx)
	if d == nil {
		return false
	}
	for _, hash := range hashes {
		origin, err := d.Lookup(ctx, hash)
		if err != nil || origin != nil && safety.ShowCover(origin) {
			return true
		}
		if d.PhotoFactsByHash != nil {
			facts, err := d.PhotoFactsByHash(ctx, access.Owner(ctx), hash)
			if err != nil || facts != nil && safety.ShowCover(facts) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) Edit(ctx context.Context, id string, input Input) (Picture, error) {
	return e.edit(ctx, id, input, nil)
}

func (e *Engine) edit(ctx context.Context, id string, input Input, request *Request) (Picture, error) {
	var base Picture
	var err error
	create := id == ""
	if create {
		id = uuid.NewString()
	} else {
		base, err = e.Get(ctx, id, "")
		if err != nil {
			return Picture{}, err
		}
		if base.Builtin || input.Kind != "" && (base.Kind == "tool") != (input.Kind == "tool") {
			return Picture{}, errors.New("save a new copy to use this tool")
		}
		if input.Alias == "" {
			input.ToolName = base.ToolName
		}
		if input.BaseRevision != "" && base.Revision != input.BaseRevision {
			return Picture{}, ErrConflict
		}
		if input.InputRef == "" {
			input.InputRef = base.InputRef
		}
		if input.PhotoID == "" {
			input.PhotoID = base.PhotoID
		}
		if input.PhotoID != base.PhotoID || input.InputRef != base.InputRef {
			return Picture{}, errors.New("start a new picture to change the original")
		}
		if input.Kind == "" {
			input.Kind = base.Kind
		}
		if input.Title == "" {
			input.Title = base.Title
		}
	}
	if input.Kind == "" {
		input.Kind = "picture"
	}
	switch input.Kind {
	case "picture", "draft":
	case "tool":
		input.Steps = slices.Clone(input.Steps)
		for i, step := range input.Steps {
			input.Steps[i], _ = withoutApprovals(step, false)
		}
	default:
		return Picture{}, fmt.Errorf("kind must be picture, draft or tool")
	}
	if len(input.Title) > 512 || len(input.Asks) > 128 {
		return Picture{}, errors.New("shorten the title or use fewer prompts")
	}
	if err := expandFollowups(&input); err != nil {
		return Picture{}, err
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" {
		input.Title = "Untitled"
	}
	owner := access.Owner(ctx)
	jobs.OutputClaims.RLock()
	defer jobs.OutputClaims.RUnlock()
	photo := input.PhotoID
	// Once imported, the definition remains attached to its original version,
	// even if a folder scan or a new generation changed the library thumbnail.
	if !create {
		input.PhotoID = ""
	}
	assets, err := e.sources(ctx, &input)
	if err != nil {
		return Picture{}, err
	}
	steps, err := e.plan(ctx, input, assets, base)
	if err != nil {
		return Picture{}, err
	}
	stamp := now()
	p := Picture{ToolName: input.ToolName, ID: id, PhotoID: photo, Version: Version{Revision: uuid.NewString(), CreatedAt: stamp}, InputRef: input.InputRef, Kind: input.Kind, Title: input.Title, Asks: input.Asks, Steps: steps, Status: "draft"}
	hashes := slices.Compact(slices.Sorted(maps.Values(assets)))
	p.InputCover = inputCover(ctx, hashes)
	if len(steps) == 0 {
		p.ResultRef = p.InputRef
	}
	if err := e.cached(ctx, &p); err != nil {
		return Picture{}, err
	}
	spec, err := json.Marshal(declaration{Picture: p, Digests: hashes})
	if err != nil {
		return Picture{}, err
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return Picture{}, err
	}
	defer tx.Rollback()
	if create {
		_, err = tx.ExecContext(ctx, `INSERT INTO step_picture(id,owner_key,photo_id,kind,head,updated_at) VALUES(?,?,?,?,?,?)`, id, owner, photo, p.Kind, p.Revision, stamp)
	} else {
		var changed sql.Result
		changed, err = tx.ExecContext(ctx, `UPDATE step_picture SET head=?,kind=?,updated_at=? WHERE id=? AND owner_key=? AND head=?`, p.Revision, p.Kind, stamp, id, owner, base.Revision)
		if err == nil {
			if n, _ := changed.RowsAffected(); n != 1 {
				return Picture{}, ErrConflict
			}
		}
	}
	if err != nil {
		return Picture{}, err
	}
	if request != nil {
		p.Status = "running"
	}
	if err = saveRevision(ctx, tx, p, base.Revision, spec, request, 0, ""); err != nil {
		return Picture{}, err
	}
	if create && input.Alias != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO step_alias(picture_id,owner_key,name) VALUES(?,?,?)`, id, owner, input.Alias); err != nil {
			return Picture{}, err
		}
	}
	if len(input.Annotation) > 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO step_annotation(revision_id,value) VALUES(?,?)`, p.Revision, string(input.Annotation)); err != nil {
			return Picture{}, err
		}
	}
	// A cache hit visible in a draft is a choice too. Another picture can
	// be permanently erased before this revision is ever rendered.
	for _, s := range p.Steps {
		if s.Off || s.State == "old" || s.ResultRef == "" {
			continue
		}
		if err := jobs.ClaimOutput(ctx, tx, p.Revision, s.ResultRef); err != nil {
			return Picture{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO step_pick(revision_id,step_id,owner_key,recipe) VALUES(?,?,?,?)`, p.Revision, s.ID, owner, s.Recipe); err != nil {
			return Picture{}, err
		}
	}
	for key := range assets {
		if err = jobs.ClaimOutput(ctx, tx, p.Revision, key); err != nil {
			return Picture{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Picture{}, err
	}
	if request != nil {
		e.launch(ctx, id, p.Revision)
	}
	return e.Get(ctx, id, p.Revision)
}

func saveRevision(ctx context.Context, tx *sql.Tx, p Picture, parent string, spec []byte, req *Request, cursor int, msg string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO step_revision(id,picture_id,parent_id,definition,created_at) VALUES(?,?,?,?,?)`, p.Revision, p.ID, parent, string(spec), p.CreatedAt); err != nil {
		return err
	}
	actor := access.Caller(ctx)
	attempt := 0
	if req != nil {
		attempt = 1
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO step_run(revision_id,status,result_ref,cursor,error_text,attempt,actor,app) VALUES(?,?,?,?,?,?,?,?)`, p.Revision, p.Status, p.ResultRef, cursor, msg, attempt, actor.Kind, actor.App); err != nil {
		return err
	}
	if req == nil {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO step_request(revision_id,owner_key,operation_id,fingerprint,preset_id,snapshot) VALUES(?,?,?,?,?,?)`, p.Revision, access.Owner(ctx), req.OperationID, req.Fingerprint, req.PresetID, string(req.Snapshot))
	return err
}

func (e *Engine) Restore(ctx context.Context, id, revision string) (Picture, error) {
	return e.RestoreFrom(ctx, id, revision, "")
}

// RestoreFrom moves the head only if it still matches the version that was
// visible when the user chose Undo. The comparison and the move are atomic.
func (e *Engine) RestoreFrom(ctx context.Context, id, revision, base string) (Picture, error) {
	if revision == "" {
		return Picture{}, ErrNotFound
	}
	p, err := e.Get(ctx, id, revision)
	if err != nil {
		return Picture{}, err
	}
	result, err := e.DB.ExecContext(ctx, `UPDATE step_picture SET head=?,kind=?,updated_at=? WHERE id=? AND owner_key=? AND (?='' OR head=?)`, revision, p.Kind, now(), id, access.Owner(ctx), base, base)
	if err == nil {
		if n, _ := result.RowsAffected(); n != 1 {
			return Picture{}, ErrConflict
		}
	}
	return p, err
}

func (e *Engine) List(ctx context.Context, photo, kind string) ([]Picture, error) {
	return e.ListForJob(ctx, photo, kind, "")
}

// ListForJob resolves a job back to its pictures, including failed attempts.
// Always read the current head so opening Activity cannot undo later changes.
func (e *Engine) ListForJob(ctx context.Context, photo, kind, jobID string) ([]Picture, error) {
	query := ` FROM step_picture WHERE owner_key=? AND NOT EXISTS (SELECT 1 FROM step_alias WHERE picture_id=step_picture.id AND archived=1)`
	args := []any{access.Owner(ctx)}
	if photo != "" {
		query += " AND photo_id=?"
		args = append(args, photo)
	}
	if kind == "creations" {
		// Rendering promotes a draft to a library picture. Its first declaration
		// still distinguishes a creation from edits to an existing photo.
		query += ` AND (kind='draft' OR (kind='picture' AND EXISTS (
			SELECT 1 FROM step_revision v WHERE v.picture_id=step_picture.id
			AND v.parent_id='' AND json_extract(v.definition,'$.kind')='draft'
		)))`
	} else if kind != "" {
		query += " AND kind=?"
		args = append(args, kind)
	}
	if jobID != "" {
		query += ` AND id IN (SELECT v.picture_id FROM step_attempt a
			JOIN step_revision v ON v.id=a.revision_id WHERE a.job_id=?)`
		args = append(args, jobID)
	}
	if kind == "creations" {
		// Keep all recoverable drafts but bound the cost of loading histories
		// for finished pictures. Photos owns the full collection.
		query = ` FROM (
			SELECT id,kind,updated_at,row_number() OVER (PARTITION BY kind ORDER BY updated_at DESC) AS position` +
			query + `) WHERE kind='draft' OR position<=4`
	}
	rows, err := e.DB.QueryContext(ctx, "SELECT id"+query+" ORDER BY updated_at DESC", args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := make([]Picture, 0, len(ids))
	for _, id := range ids {
		p, err := e.Get(ctx, id, "")
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if photo == "" && kind == "tool" && jobID == "" {
		out = append(out, e.builtins...)
	}
	return out, nil
}

func (e *Engine) Get(ctx context.Context, id, revision string) (Picture, error) {
	for _, item := range e.builtins {
		if item.ID == id && (revision == "" || revision == item.Revision) {
			return item, nil
		}
	}
	var raw, status, ref, msg, jobID, photo, kind, head, name, annotation, choices string
	var cursor int
	err := e.DB.QueryRowContext(ctx, `SELECT v.definition,u.status,u.result_ref,u.error_text,u.job_id,u.cursor,p.photo_id,p.kind,p.head,
		COALESCE(a.name,''),COALESCE(b.value,''),COALESCE(c.choices,'')
		FROM step_picture p JOIN step_revision v ON p.id=v.picture_id JOIN step_run u ON u.revision_id=v.id
		LEFT JOIN step_alias a ON a.picture_id=p.id LEFT JOIN step_annotation b ON b.revision_id=v.id
		LEFT JOIN step_binding c ON c.revision_id=v.id
		WHERE COALESCE(a.archived,0)=0 AND p.owner_key=? AND p.id=? AND v.id=COALESCE(NULLIF(?,''),p.head)`, access.Owner(ctx), id, revision).Scan(&raw, &status, &ref, &msg, &jobID, &cursor, &photo, &kind, &head, &name, &annotation, &choices)
	if errors.Is(err, sql.ErrNoRows) {
		return Picture{}, ErrNotFound
	}
	if err != nil {
		return Picture{}, err
	}
	var stored declaration
	if err = json.Unmarshal([]byte(raw), &stored); err != nil {
		return Picture{}, err
	}
	p := stored.Picture
	p.InputCover = p.InputCover || inputCover(ctx, stored.Digests)
	if err := p.applyBinding(choices); err != nil {
		return Picture{}, err
	}
	p.Alias, p.Annotation = name, json.RawMessage(annotation)
	p.Status, p.ResultRef, p.Error, p.PhotoID = status, ref, msg, photo
	if photo != "" && e.Photos != nil {
		_, facts, err := e.Photos.PhotoFacts(ctx, access.Owner(ctx), photo)
		p.InputCover = p.InputCover || err != nil || safety.ShowCover(facts)
	}
	if p.Revision == head {
		p.Kind = kind
	}
	if cursor < len(p.Steps) && cursor >= 0 {
		if status == "running" && jobID == "" {
			stage, _ := e.reviews.Load(p.Revision)
			p.ReviewStage, _ = stage.(string)
		}
		if jobID != "" {
			p.Steps[cursor].JobID = jobID
			p.ActiveJob = e.activeJob(ctx, status, jobID)
		}
		if msg != "" {
			p.Steps[cursor].Error = msg
		}
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT v.id,v.created_at,u.result_ref,COALESCE(json_extract(v.definition,'$.input_cover'),0) FROM step_revision v JOIN step_run u ON v.id=u.revision_id WHERE v.picture_id=? ORDER BY v.created_at,v.rowid`, id)
	if err != nil {
		return Picture{}, err
	}
	for rows.Next() {
		var v Version
		if err = rows.Scan(&v.Revision, &v.CreatedAt, &v.ResultRef, &v.Cover); err != nil {
			rows.Close()
			return Picture{}, err
		}
		p.Versions = append(p.Versions, v)
	}
	if err = rows.Err(); err != nil {
		return Picture{}, err
	}
	rows.Close()
	if err = e.cached(ctx, &p); err != nil {
		return Picture{}, err
	}
	if err = e.history(ctx, &p); err != nil {
		return Picture{}, err
	}
	return p, nil
}

// Job messages may include private diagnostics. Only expose complete, known
// generation stages and numeric counters in the picture response.
var publicStage = regexp.MustCompile(`^(Checking (source|result) safety policy|Checking (source|second|result) frames · [0-9]{1,5}|Staging source media|Rendering local video|Extracting video stills|Exporting animation|Publishing verified output|Loading (image engine|model)|Starting sampling|Finishing image|Releasing image model|(Loading (text encoder|image model)|Encoding prompt|Sampling step [0-9]{1,5} of [0-9]{1,5})( · layer [0-9]{1,5} of [0-9]{1,5})?)$`)

func publicReviewStage(message string) string {
	if message == safety.CheckingPicture {
		return message
	}
	if strings.HasPrefix(message, safety.WaitingForCheck+". ") {
		return safety.WaitingForCheck
	}
	return ""
}

// A revision can outlive its worker. Never replace a usable picture with
// an error when a job has been removed or is no longer visible to its owner.
func (e *Engine) activeJob(ctx context.Context, status, id string) *ActiveJob {
	if status != "running" || e.Jobs == nil {
		return nil
	}
	job, err := e.Jobs.Get(ctx, id)
	if err != nil || job.State.Terminal() {
		return nil
	}
	active := &ActiveJob{
		ID: job.ID, State: job.State, Progress: job.Progress, StartAfter: job.Meta["start_after"],
		CapacityWait: job.Meta[jobs.MetaCapacityWait] == "true",
		Retrying:     job.State == jobs.StateQueued && job.Meta[jobs.MetaCapacityRetries] != "",
	}
	active.Shortfall, active.WaitingSince = job.WaitDetails()
	if job.State == jobs.StateRunning {
		active.StartedAt = job.StartedAt
		active.Stage = publicReviewStage(job.Message)
		if active.Stage == "" {
			active.Stage = publicStage.FindString(job.Message)
		}
	}
	return active
}

func (e *Engine) cached(ctx context.Context, p *Picture) error {
	recipes := map[string][]int{}
	args := []any{access.Owner(ctx)}
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Off {
			continue
		}
		if _, ok := recipes[s.Recipe]; !ok {
			args = append(args, s.Recipe)
		}
		recipes[s.Recipe] = append(recipes[s.Recipe], i)
	}
	if len(recipes) == 0 {
		return nil
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT recipe,ref,job_id,model,cover FROM step_result WHERE owner_key=? AND recipe IN (?`+strings.Repeat(",?", len(recipes)-1)+")", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var recipe, ref, job, model string
		var cover bool
		if err := rows.Scan(&recipe, &ref, &job, &model, &cover); err != nil {
			return err
		}
		for _, i := range recipes[recipe] {
			s := &p.Steps[i]
			s.ResultRef, s.JobID, s.Cover = ref, job, cover
			if model != "" {
				s.Model = model
			}
			s.State = stateOf(s.Off, s.Slow, recipe, recipe)
		}
	}
	return rows.Err()
}

func (e *Engine) history(ctx context.Context, p *Picture) error {
	rows, err := e.DB.QueryContext(ctx, `SELECT DISTINCT k.step_id,r.recipe,r.ref,r.job_id,r.model,r.seed,r.cover
		FROM step_revision v JOIN step_pick k ON k.revision_id=v.id
		JOIN step_result r ON r.recipe=k.recipe AND r.owner_key=k.owner_key
		WHERE v.picture_id=? AND r.owner_key=? ORDER BY r.created_at`, p.ID, access.Owner(ctx))
	if err != nil {
		return err
	}
	defer rows.Close()
	covered := map[string]bool{}
	byID := map[string]*Planned{}
	for i := range p.Steps {
		byID[p.Steps[i].ID] = &p.Steps[i]
	}
	for rows.Next() {
		var id string
		var r Result
		if err = rows.Scan(&id, &r.Recipe, &r.Ref, &r.JobID, &r.Model, &r.Seed, &r.Cover); err != nil {
			return err
		}
		r.Cover = r.Cover || p.InputCover
		if r.Cover {
			covered[r.Ref] = true
		}
		if s := byID[id]; s != nil {
			s.Results = append(s.Results, r)
		}
	}
	for i := range p.Versions {
		v := &p.Versions[i]
		v.Cover = v.Cover || p.InputCover || covered[v.ResultRef]
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		s.Cover = s.Cover || p.InputCover || covered[s.ResultRef]
	}
	p.Cover = p.InputCover || covered[p.ResultRef]
	return rows.Err()
}

func pick(ctx context.Context, tx *sql.Tx, rev, id string, res Result) error {
	owner := access.Owner(ctx)
	if err := jobs.ClaimOutput(ctx, tx, rev, res.Ref); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO step_result(owner_key,recipe,ref,job_id,model,seed,created_at,cover)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(owner_key,recipe) DO NOTHING`, owner, res.Recipe, res.Ref, res.JobID, res.Model, res.Seed, now(), res.Cover); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO step_pick(revision_id,step_id,owner_key,recipe) VALUES(?,?,?,?)
		ON CONFLICT(revision_id,step_id) DO NOTHING`, rev, id, owner, res.Recipe)
	return err
}
