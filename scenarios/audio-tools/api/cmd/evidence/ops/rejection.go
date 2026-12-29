package ops

import (
	"audio-tools/internal/evidence"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type controlFile struct {
	Path   string
	SHA256 string
}
type controlCase struct {
	Key        string `json:"case_key"`
	Take       string `json:"take_id"`
	Reference  string `json:"reference_text"`
	Hypothesis string `json:"hypothesis_text"`
	Critical   *int
	Accepted   bool
}
type FrozenCase struct {
	Key         string `json:"case_key"`
	Reference   string `json:"reference"`
	NoTarget    bool   `json:"no_target,omitempty"`
	RawSHA256   string `json:"raw_stt_sha256,omitempty"`
	AudioPath   string `json:"audio_path"`
	AudioSHA256 string `json:"audio_sha256"`
	SourceKind  string `json:"source_kind"`
}
type controlResult struct {
	RequiresReview                                                *int    `json:"requires_review"`
	AcceptanceRate                                                float64 `json:"acceptance_rate"`
	Schema, Scope, Decision, Platform, Condition, Version, Critic string
	Job                                                           evidence.Job
	Route                                                         string `json:"route_id"`
	Promoted                                                      *bool
	Comparisons, Accepted                                         int
	Critical                                                      *int `json:"critical_defects"`
	Reasons                                                       []string
	Cases                                                         []controlCase
	Lock                                                          controlFile
	Frozen                                                        controlFile `json:"frozen_cases"`
	Tier                                                          controlFile `json:"tier_file"`
	DB                                                            controlFile `json:"evidence_db"`
}

func digestFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// The caller supplies the trusted lock independently of the control report.
// Never run schema migrations against the locked evaluation database.
func (r controlResult) verify(ctx context.Context, lockPath string) error {
	return r.verifyControl(ctx, lockPath, nil)
}

func (r controlResult) verifyControl(ctx context.Context, lockPath string, q *evidence.Qualification) error {
	if r.Schema != "audio-tools.control-result/v2" || r.Scope != "fixed_reference" || r.Job != evidence.JobDictate || !slices.Contains([]string{"critic:au5-dictation-v2", "critic:au5-dictation-v3", "critic:au5-dictation-v4"}, r.Critic) || (q == nil && r.Decision != "reject") || r.Promoted == nil || *r.Promoted || r.Route == "" || r.Version == "" || r.Critical == nil || r.Comparisons == 0 || r.Comparisons != len(r.Cases) {
		return errors.New("expected an unpromoted fixed-reference dictation control result")
	}
	if q != nil && (r.Decision != "keep" || r.Critic != "critic:au5-dictation-v4" || *r.Critical != 0 || r.Accepted != r.Comparisons || r.RequiresReview == nil || *r.RequiresReview != 0 || r.AcceptanceRate != 1 || r.Comparisons < evidence.DefaultRule().Dictation.MinComparisons) {
		return errors.New("qualification requires a complete passing fixed-reference cohort")
	}
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	var lock struct {
		Schema string
		Files  []controlFile
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != r.Lock.SHA256 || json.Unmarshal(raw, &lock) != nil || lock.Schema != "audio-tools.evidence-lock/v1" {
		return errors.New("control evidence lock mismatch")
	}
	pins := map[string]string{}
	for _, file := range lock.Files {
		digest, err := digestFile(file.Path)
		if err != nil {
			return err
		}
		if digest != file.SHA256 {
			return fmt.Errorf("locked file changed: %s", file.Path)
		}
		pins[filepath.Clean(file.Path)] = digest
	}
	for _, file := range []controlFile{r.DB, r.Frozen, r.Tier} {
		if file.SHA256 == "" || pins[filepath.Clean(file.Path)] != file.SHA256 {
			return fmt.Errorf("unverified control input: %s", file.Path)
		}
	}
	plan, declared := evidence.DefaultServingRoutes().Resolve(r.Route)
	if declared {
		found := plan.SourceDictionarySHA == ""
		for _, digest := range pins {
			found = found || digest == plan.SourceDictionarySHA
		}
		if !found || plan.Version != r.Version || plan.Job != r.Job || plan.RouteID != r.Route {
			return errors.New("control does not match serving contract")
		}
	}
	raw, err = os.ReadFile(filepath.Clean(r.Frozen.Path))
	if err != nil {
		return err
	}
	var frozen struct {
		Scope string
		Cases []FrozenCase
	}
	if json.Unmarshal(raw, &frozen) != nil || len(frozen.Cases) != r.Comparisons {
		return errors.New("incomplete frozen cohort")
	}
	if q != nil {
		if frozen.Scope != "software_regression" {
			return errors.New("qualification requires a software_regression cohort")
		}
		q.BaseModel = r.Route
		if declared {
			q.BaseModel = plan.BaseModel
			q.ContractSHA256 = plan.SHA256()
		}
	}
	refs := map[string]FrozenCase{}
	for _, c := range frozen.Cases {
		refs[c.Key] = c
	}
	db, err := r.openSnapshot()
	if err != nil {
		return err
	}
	defer db.Close()
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM evidence_takes WHERE job=? AND route_id=? AND platform=? AND condition=?", r.Job, r.Route, r.Platform, r.Condition).Scan(&count); err != nil {
		return err
	}
	if count != r.Comparisons {
		return errors.New("candidate take count differs from frozen cohort")
	}
	critical, accepted := 0, 0
	seenAudio := map[string]bool{}
	captures := captureSet{pins: pins, frozen: frozen.Cases, inferences: map[string]bool{}}
	phases := map[string]bool{}
	byCase := map[string]string{}
	for _, c := range r.Cases {
		if c.Key == "" || c.Reference == "" || refs[c.Key].Reference != c.Reference || c.Critical == nil || *c.Critical < 0 || (c.Accepted && *c.Critical > 0) {
			return fmt.Errorf("invalid control case %q", c.Key)
		}
		frozenInput := refs[c.Key]
		delete(refs, c.Key)
		var version, hypothesis string
		var rawText sql.NullString
		err := db.QueryRowContext(ctx, `SELECT json_extract(t.metadata_json,'$.candidate_version'),json_extract(t.metadata_json,'$.hypothesis_text'),json_extract(t.metadata_json,'$.raw_text')
 FROM evidence_takes t JOIN evidence_cases c ON c.id=t.case_id AND c.job=t.job
 WHERE c.frozen=1 AND c.case_key=? AND t.id=? AND t.job=? AND t.route_id=? AND t.platform=? AND t.condition=?`, c.Key, c.Take, r.Job, r.Route, r.Platform, r.Condition).Scan(&version, &hypothesis, &rawText)
		if err != nil || version != r.Version || hypothesis != c.Hypothesis {
			return fmt.Errorf("control take mismatch for %q", c.Key)
		}
		if declared && (!rawText.Valid || plan.Apply(rawText.String) != hypothesis) {
			return fmt.Errorf("serving contract replay differs for %q", c.Key)
		}
		if q != nil {
			if seenAudio[frozenInput.AudioSHA256] {
				return errors.New("duplicate audio in frozen cohort")
			}
			seenAudio[frozenInput.AudioSHA256] = true
			phase, err := captures.verifyCapture(ctx, db, c, frozenInput, q)
			if err != nil {
				return fmt.Errorf("qualification case %s: %w", c.Key, err)
			}
			phases[phase] = true
			byCase[c.Key] = phase
		}
		critical += *c.Critical
		if c.Accepted {
			accepted++
		}
	}
	if critical != *r.Critical || accepted != r.Accepted || (q == nil && accepted == count) {
		return errors.New("inconsistent control totals")
	}
	if q != nil {
		if !phases["cold"] || !phases["warm"] {
			return errors.New("qualification requires cold and warm measurements")
		}
		comparison, _ := json.Marshal([]any{r.Frozen.SHA256, r.Tier.SHA256, byCase})
		q.ComparisonSHA256 = fmt.Sprintf("%x", sha256.Sum256(comparison))
	}
	return nil
}

func (r controlResult) openSnapshot() (*sql.DB, error) {
	path, err := filepath.Abs(r.DB.Path)
	if err != nil {
		return nil, err
	}
	// immutable=1 ignores the write-ahead log. A hash of the main file
	// cannot authorize state parked in a sidecar or omit a later failure.
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Stat(path + suffix)
		if err == nil && info.Size() > 0 {
			return nil, errors.New("qualification requires a standalone database snapshot")
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	dbURL := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}
	return sql.Open("sqlite", dbURL.String())
}

func (r controlResult) destination(target string) (*evidence.Store, error) {
	if strings.HasPrefix(target, "file:") || strings.Contains(target, "?") {
		return nil, errors.New("expected a plain destination database path")
	}
	if src, err := os.Stat(filepath.Clean(r.DB.Path)); err != nil {
		return nil, err
	} else if dst, err := os.Stat(target); err == nil && os.SameFile(src, dst) {
		return nil, errors.New("refusing to modify the locked source database")
	}
	return evidence.Open(target)
}

// ImportRejection imports vetoes only. Positive results cannot authorize service.
func ImportRejection(ctx context.Context, target, lockPath, resultPath string) (evidence.RouteRejection, error) {
	var out evidence.RouteRejection
	raw, err := os.ReadFile(resultPath)
	if err != nil {
		return out, err
	}
	var r controlResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return out, err
	}
	if err := r.verify(ctx, lockPath); err != nil {
		return out, err
	}
	store, err := r.destination(target)
	if err != nil {
		return out, err
	}
	defer store.Close()
	reason := fmt.Sprintf("%s: %d critical defects across %d cases. %s", r.Critic, *r.Critical, r.Comparisons, strings.Join(r.Reasons, ", "))
	out = evidence.RouteRejection{Job: r.Job, RouteID: r.Route, Version: r.Version, Reason: reason, ResultSHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}
	_, err = store.DB().ExecContext(ctx, `INSERT INTO evidence_route_rejections(job,route_id,version,result_sha256,reason) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, out.Job, out.RouteID, out.Version, out.ResultSHA256, out.Reason)
	return out, err
}
