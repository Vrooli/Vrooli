package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/encoding/protojson"
)

// A plan review is an opaque, short-lived local handle over the wishes the
// server planned. It never encodes wishes (or a private source locator) into
// the plan ID, a deep link, a client history entry, or a change journal.
type planReviewRecord struct {
	Target       string            `json:"target"`
	PlanID       string            `json:"plan_id"`
	Wishes       []json.RawMessage `json:"wishes"`
	ExpiresAt    string            `json:"expires_at"`
	CreatedAt    string            `json:"created_at"`
	ActorSource  string            `json:"actor_source,omitempty"`
	ActorSubject string            `json:"actor_subject,omitempty"`
}

func planReviewPath(id string) (string, error) {
	if !strings.HasPrefix(id, "plan-") || !validApplyRunID(id) {
		return "", errPlanUnknown
	}
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(statePath), "plan-reviews", id+".json"), nil
}

func planReviewActor(ctx context.Context) (string, string) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || strings.TrimSpace(principal.Subject) == "" {
		return "", ""
	}
	return string(principal.Source), strings.TrimSpace(principal.Subject)
}

func planReviewActorMatches(record planReviewRecord, actorSource, actorSubject string) bool {
	if strings.TrimSpace(record.ActorSubject) == "" && strings.TrimSpace(record.ActorSource) == "" {
		return true
	}
	return record.ActorSource == actorSource && record.ActorSubject == actorSubject
}

var errPlanLift = connect.NewError(connect.CodeFailedPrecondition, errors.New("That is not something this plan can allow."))

// applyReviewLifts applies a person's allowed lifts to the wishes the server
// stored behind an opaque review handle. It never accepts a locator from the
// client and only changes the flags that a lift names.
func applyReviewLifts(wishes []*libraryv1.Wish, lifts []*libraryv1.Lift) error {
	for _, lift := range lifts {
		if lift == nil || strings.TrimSpace(lift.GetAppId()) == "" {
			return errPlanLift
		}
		kind := lift.GetKind()
		switch kind {
		case libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE, libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY, libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN:
		default:
			return errPlanLift
		}
		matched := false
		for _, wish := range wishes {
			switch asked := wish.GetWish().(type) {
			case *libraryv1.Wish_AddApp:
				if asked.AddApp.GetAppId() != lift.GetAppId() {
					continue
				}
				switch kind {
				case libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY:
					asked.AddApp.WithoutCopy = true
				case libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN:
					asked.AddApp.TryAgain = true
				default:
					return errPlanLift
				}
				matched = true
			case *libraryv1.Wish_UpdateApp:
				if asked.UpdateApp.GetAppId() != lift.GetAppId() {
					continue
				}
				switch kind {
				case libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE:
					asked.UpdateApp.SetMineAside = true
				case libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY:
					asked.UpdateApp.WithoutCopy = true
				case libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN:
					asked.UpdateApp.TryAgain = true
				}
				matched = true
			case *libraryv1.Wish_GoBack:
				if asked.GoBack.GetAppId() != lift.GetAppId() {
					continue
				}
				if kind != libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY {
					return errPlanLift
				}
				asked.GoBack.WithoutCopy = true
				matched = true
			}
		}
		if !matched {
			return errPlanLift
		}
	}
	return nil
}

func encodePlanWishes(wishes []*libraryv1.Wish) ([]json.RawMessage, error) {
	packed := make([]json.RawMessage, 0, len(wishes))
	for _, wish := range wishes {
		data, err := protojson.Marshal(wish)
		if err != nil {
			return nil, err
		}
		packed = append(packed, data)
	}
	return packed, nil
}

func decodePlanWishes(packed []json.RawMessage) ([]*libraryv1.Wish, error) {
	if len(packed) == 0 {
		return nil, errPlanEmpty
	}
	wishes := make([]*libraryv1.Wish, 0, len(packed))
	for _, data := range packed {
		wish := &libraryv1.Wish{}
		if err := protojson.Unmarshal(data, wish); err != nil {
			return nil, errPlanUnknown
		}
		wishes = append(wishes, wish)
	}
	return wishes, nil
}

func persistPlanReview(ctx context.Context, id string, wishes []*libraryv1.Wish, expires time.Time) error {
	path, err := planReviewPath(id)
	if err != nil {
		return err
	}
	packed, err := encodePlanWishes(wishes)
	if err != nil {
		return err
	}
	actorSource, actorSubject := planReviewActor(ctx)
	record := planReviewRecord{
		Target: localTarget, PlanID: id, Wishes: packed,
		ExpiresAt: expires.UTC().Format(time.RFC3339), CreatedAt: installation.Now().UTC().Format(time.RFC3339),
		ActorSource: actorSource, ActorSubject: actorSubject,
	}
	if err := persistAdmissionFile(path, record); err != nil {
		return fmt.Errorf("persist plan review: %w", err)
	}
	return nil
}

func loadPlanReview(id string) (planReviewRecord, error) {
	path, err := planReviewPath(id)
	if err != nil {
		return planReviewRecord{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return planReviewRecord{}, errPlanUnknown
	}
	var record planReviewRecord
	if err := json.Unmarshal(data, &record); err != nil || record.PlanID != id || record.Target == "" {
		return planReviewRecord{}, errPlanUnknown
	}
	return record, nil
}

func planReviewExpiry(record planReviewRecord, now time.Time) error {
	expires, err := time.Parse(time.RFC3339, record.ExpiresAt)
	if err != nil || !now.Before(expires) || expires.After(now.Add(libraryPlanTTL)) {
		_ = clearPlanReview(record.PlanID)
		return errPlanMoved
	}
	return nil
}

// clearPlanReview removes the short-lived record that carries private package
// locators. Expired records are never read again.
func clearPlanReview(id string) error {
	path, err := planReviewPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// sealPlanSources keeps private source locators in the short-lived review
// record only. The change journal receives the opaque review handle and the
// executor resolves it when that exact step runs.
func sealPlanSources(plan *library.Plan, reviewID string) error {
	for index := range plan.Steps {
		switch plan.Steps[index].Action {
		case applydomain.AddPackage, applydomain.UpdatePackage:
		default:
			continue
		}
		step := &plan.Steps[index]
		agreed, err := applydomain.ReadAgreedPackage(step.Value)
		if err != nil {
			return err
		}
		if agreed.Wish.Source == "" && agreed.SourceReview == "" {
			continue
		}
		agreed.Wish.Source = ""
		agreed.SourceReview = reviewID
		value, err := agreed.Value()
		if err != nil {
			return err
		}
		step.Value = value
	}
	return nil
}

func resolvePlanReviewSource(reviewID, app string, action appinstall.Action) (string, error) {
	record, err := loadPlanReview(reviewID)
	if err != nil {
		return "", errors.New("the package source for this change is no longer available. Ask for it again")
	}
	if err := planReviewExpiry(record, installation.Now()); err != nil {
		return "", errors.New("the package source for this change is no longer available. Ask for it again")
	}
	wishes, err := decodePlanWishes(record.Wishes)
	if err != nil {
		return "", errors.New("the package source for this change could not be read. Ask for it again")
	}
	for _, wish := range wishes {
		switch action {
		case appinstall.ActionAdd:
			if add := wish.GetAddApp(); add != nil && add.GetAppId() == app && add.GetSource() != "" {
				return add.GetSource(), nil
			}
		case appinstall.ActionUpdate:
			if update := wish.GetUpdateApp(); update != nil && update.GetAppId() == app && update.GetSource() != "" {
				return update.GetSource(), nil
			}
		}
	}
	return "", errors.New("the package source for this change is no longer available. Ask for it again")
}
