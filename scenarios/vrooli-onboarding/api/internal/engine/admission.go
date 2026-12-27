package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

const applyReviewTTL = 15 * time.Minute

// localTarget is this computer. A request for another one is relayed before it
// gets here.
const localTarget = "local"

type applyReviewRecord struct {
	Target              string `json:"target"`
	PlanID              string `json:"plan_id"`
	PlanDigest          string `json:"plan_digest"`
	Revision            string `json:"revision"`
	ConsentReceiptID    string `json:"consent_receipt_id"`
	ExpiresAt           string `json:"expires_at"`
	ActorSource         string `json:"actor_source"`
	ActorSubject        string `json:"actor_subject"`
	ConsumedBy          string `json:"consumed_by,omitempty"`
	ConsumedOperationID string `json:"consumed_operation_id,omitempty"`
}

type applyAdmissionRecord struct {
	Target           string `json:"target"`
	PlanID           string `json:"plan_id"`
	PlanDigest       string `json:"plan_digest"`
	ExpectedRevision string `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
	RunID            string `json:"run_id"`
	CreatedAt        string `json:"created_at,omitempty"`
	ActorSource      string `json:"actor_source"`
	ActorSubject     string `json:"actor_subject"`
}

var applyAdmissionMu sync.Mutex

func newOpaqueID(prefix string) (string, error) {
	bytes := make([]byte, 18)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate %s identity: %w", prefix, err)
	}
	return prefix + "-" + base64.RawURLEncoding.EncodeToString(bytes), nil
}

func applyReviewPath(receiptID string) (string, error) {
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(statePath), "apply-reviews", receiptID+".json"), nil
}

func applyAdmissionPath(idempotencyKey string) (string, error) {
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(idempotencyKey))
	return filepath.Join(filepath.Dir(statePath), "apply-admissions", hex.EncodeToString(digest[:])+".json"), nil
}

func applyTargetLockPath(target string) (string, error) {
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(target)))
	return filepath.Join(filepath.Dir(statePath), "apply-target-"+hex.EncodeToString(digest[:])+".lock"), nil
}

func persistAdmissionFile(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return storage.WriteFileAtomic(path, append(data, '\n'), storage.SecretFilePerm)
}

func loadApplyReview(receiptID string) (applyReviewRecord, error) {
	path, err := applyReviewPath(receiptID)
	if err != nil {
		return applyReviewRecord{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return applyReviewRecord{}, err
	}
	var review applyReviewRecord
	if err := json.Unmarshal(data, &review); err != nil {
		return applyReviewRecord{}, fmt.Errorf("decode apply review: %w", err)
	}
	return review, nil
}

func verifiedApplyActor(ctx context.Context) (string, string, error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || strings.TrimSpace(principal.Subject) == "" {
		return "", "", errors.New("verified apply actor required")
	}
	return string(principal.Source), strings.TrimSpace(principal.Subject), nil
}

func reviewApply(ctx context.Context, request applydomain.ReviewRequest) (applydomain.Review, error) {
	actorSource, actorSubject, err := verifiedApplyActor(ctx)
	if err != nil {
		return applydomain.Review{}, err
	}
	// The review is a server-produced receipt over the exact plan currently
	// shown. A recommendation or a saved draft never creates this record.
	plan, err := buildCurrentApplyPlan(ctx, request.Target)
	if err != nil {
		return applydomain.Review{}, err
	}
	if strings.TrimSpace(request.PlanID) == "" || strings.TrimSpace(request.PlanDigest) == "" || strings.TrimSpace(request.ExpectedRevision) == "" {
		return applydomain.Review{}, errors.New("plan_id, plan_digest, and expected_revision are required")
	}
	if request.PlanID != plan.PlanID || request.PlanDigest != plan.Digest || request.ExpectedRevision != plan.Revision {
		return applydomain.Review{}, errors.New("stale or changed apply plan; refresh review")
	}
	receiptID, err := newOpaqueID("consent")
	if err != nil {
		return applydomain.Review{}, err
	}
	record := applyReviewRecord{Target: plan.Target, PlanID: plan.PlanID, PlanDigest: plan.Digest, Revision: plan.Revision, ConsentReceiptID: receiptID, ExpiresAt: installation.Now().UTC().Add(applyReviewTTL).Format(time.RFC3339), ActorSource: actorSource, ActorSubject: actorSubject}
	path, err := applyReviewPath(receiptID)
	if err != nil {
		return applydomain.Review{}, err
	}
	if err := persistAdmissionFile(path, record); err != nil {
		return applydomain.Review{}, fmt.Errorf("persist apply review: %w", err)
	}
	return applydomain.Review{Target: record.Target, PlanID: record.PlanID, PlanDigest: record.PlanDigest, Revision: record.Revision, ConsentReceiptID: record.ConsentReceiptID, ExpiresAt: record.ExpiresAt}, nil
}

// admitRun ties one yes to one run, once. Both planners come through here.
//
// The caller fills in what was agreed to. prepare builds the run after checking
// that a fresh plan is still that same plan; it may return a run that an
// interrupted attempt already published.
//
// Admission is a check-then-persist transaction. The durable files survive an API
// restart, while the mutex closes the concurrent same-process gap so two retries
// cannot both create a run before either admission record exists.
func admitRun(ctx context.Context, asked applyAdmissionRecord, prepare func(actorSource, actorSubject string) (applyRun, error)) (applyRun, error) {
	actorSource, actorSubject, err := verifiedApplyActor(ctx)
	if err != nil {
		return applyRun{}, err
	}
	asked.ActorSource, asked.ActorSubject = actorSource, actorSubject
	applyAdmissionMu.Lock()
	defer applyAdmissionMu.Unlock()
	statePath, err := installation.SettingsPath()
	if err != nil {
		return applyRun{}, err
	}
	release, err := platform.AcquireFileLockContext(ctx, filepath.Join(filepath.Dir(statePath), ".apply-admission.lock"))
	if err != nil {
		return applyRun{}, fmt.Errorf("lock apply admission: %w", err)
	}
	defer release()
	path, err := applyAdmissionPath(asked.IdempotencyKey)
	if err != nil {
		return applyRun{}, err
	}
	// Resolve a retry before planning again. The first accepted run may already
	// have changed what the plan was made from while the client waited for its
	// response; that must not turn a lost response into a false refusal.
	if run, found, err := loadExistingApplyAdmission(path, asked); err != nil || found {
		return run, err
	}
	run, err := prepare(actorSource, actorSubject)
	if err != nil {
		return applyRun{}, err
	}
	// Do not publish an admission record until the exact run it names is durable.
	if _, published := applyRunSnapshot(run.ID); !published {
		if err := persistApplyRun(run); err != nil {
			return applyRun{}, fmt.Errorf("persist apply run: %w", err)
		}
	}
	asked.RunID, asked.CreatedAt = run.ID, installation.Now().UTC().Format(time.RFC3339)
	if err := persistAdmissionFile(path, asked); err != nil {
		return applyRun{}, fmt.Errorf("persist apply admission: %w", err)
	}
	return run, nil
}

func admitApply(ctx context.Context, request applydomain.StartRequest) (applyRun, error) {
	if strings.TrimSpace(request.PlanID) == "" || strings.TrimSpace(request.PlanDigest) == "" || strings.TrimSpace(request.ExpectedRevision) == "" || strings.TrimSpace(request.ConsentReceiptID) == "" || strings.TrimSpace(request.IdempotencyKey) == "" {
		return applyRun{}, errors.New("plan_id, plan_digest, expected_revision, consent_receipt_id, and idempotency_key are required")
	}
	if request.Target = strings.TrimSpace(request.Target); request.Target == "" {
		request.Target = localTarget
	}
	asked := applyAdmissionRecord{Target: request.Target, PlanID: request.PlanID, PlanDigest: request.PlanDigest, ExpectedRevision: request.ExpectedRevision, IdempotencyKey: request.IdempotencyKey}
	return admitRun(ctx, asked, func(actorSource, actorSubject string) (applyRun, error) {
		plan, err := buildCurrentApplyPlan(ctx, request.Target)
		if err != nil {
			return applyRun{}, err
		}
		if err := checkApplyReplayEligibility(plan.Target, plan.Items); err != nil {
			return applyRun{}, err
		}
		if request.PlanID != plan.PlanID || request.PlanDigest != plan.Digest || request.ExpectedRevision != plan.Revision {
			return applyRun{}, errors.New("stale or changed apply plan; refresh review")
		}
		review, err := matchingReview(request, plan, actorSource, actorSubject)
		if err != nil {
			return applyRun{}, err
		}
		return reserveReviewedRun(ctx, request, plan, review)
	})
}

// matchingReview finds the receipt of a person who saw exactly this plan.
func matchingReview(request applydomain.StartRequest, plan applydomain.Plan, actorSource, actorSubject string) (applyReviewRecord, error) {
	review, err := loadApplyReview(request.ConsentReceiptID)
	if err != nil {
		return applyReviewRecord{}, errors.New("consent receipt was not found")
	}
	expiresAt, err := time.Parse(time.RFC3339, review.ExpiresAt)
	if err != nil || !expiresAt.After(installation.Now().UTC()) {
		return applyReviewRecord{}, errors.New("consent receipt is expired")
	}
	if review.Target != plan.Target || review.PlanID != plan.PlanID || review.PlanDigest != plan.Digest || review.Revision != plan.Revision {
		return applyReviewRecord{}, errors.New("consent receipt does not match the current apply plan")
	}
	if review.ActorSource != actorSource || review.ActorSubject != actorSubject {
		return applyReviewRecord{}, errors.New("consent receipt does not match the current apply actor")
	}
	return review, nil
}

// reserveReviewedRun consumes the receipt for one run before that run is
// published, so a crash cannot let a second operation reuse the same consent. The
// operation id lets the original retry finish when a later write failed.
func reserveReviewedRun(ctx context.Context, request applydomain.StartRequest, plan applydomain.Plan, review applyReviewRecord) (applyRun, error) {
	if review.ConsumedBy != "" {
		if review.ConsumedOperationID != request.IdempotencyKey {
			return applyRun{}, errors.New("consent receipt does not match the current apply plan")
		}
		if run, ok := applyRunSnapshot(review.ConsumedBy); ok {
			return run, nil
		}
	}
	run, err := buildApplyRun(ctx, plan)
	if err != nil {
		return applyRun{}, err
	}
	if review.ConsumedBy != "" {
		// The first attempt reserved this operation but did not publish its run.
		run.ID = review.ConsumedBy
		return run, nil
	}
	review.ConsumedBy, review.ConsumedOperationID = run.ID, request.IdempotencyKey
	path, err := applyReviewPath(review.ConsentReceiptID)
	if err != nil {
		return applyRun{}, err
	}
	if err := persistAdmissionFile(path, review); err != nil {
		return applyRun{}, fmt.Errorf("persist consent consumption: %w", err)
	}
	return run, nil
}

// loadExistingApplyAdmission resolves an accepted idempotency key before the
// current plan is rebuilt. A missing record starts a new admission; all other
// read errors stop the transaction instead of being mistaken for absence.
func loadExistingApplyAdmission(path string, asked applyAdmissionRecord) (applyRun, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return applyRun{}, false, nil
	}
	if err != nil {
		return applyRun{}, false, fmt.Errorf("read apply admission: %w", err)
	}
	var admission applyAdmissionRecord
	if err := json.Unmarshal(data, &admission); err != nil {
		return applyRun{}, false, errors.New("idempotency record is corrupt")
	}
	if admission.PlanDigest != asked.PlanDigest || (admission.PlanID != "" && admission.PlanID != asked.PlanID) || (admission.Target != "" && admission.Target != asked.Target) || admission.ActorSource != asked.ActorSource || admission.ActorSubject != asked.ActorSubject {
		return applyRun{}, false, errors.New("idempotency key was already used for different apply input")
	}
	run, ok := applyRunSnapshot(admission.RunID)
	if !ok {
		return applyRun{}, false, errors.New("idempotency record points to a missing apply run")
	}
	return run, true, nil
}
