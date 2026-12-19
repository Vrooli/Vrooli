package review

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"

	"personal-planner/internal/httpx"
	r "personal-planner/internal/review"
	"personal-planner/internal/workspaceaccess"
)

// deliveryPreferencesPath is the REST alias of Get/SetReminderDelivery.
const deliveryPreferencesPath = "/api/v1/review/reminder-delivery"

var (
	errDeliveryUnavailable = errors.New("Notification Hub delivery requires a linked Planner owner and deployment setup")
	errInvalidDelivery     = errors.New("enter valid notification preferences")
)

// Delivery reads and saves the owner's reminder delivery settings. Only the
// verified, linked owner of a bound workspace may opt in, and only that
// owner learns the sender's setup state.
type Delivery struct {
	db    *database.RoutedDB
	setup func() r.DeliverySetup
}

func NewDelivery(db *database.RoutedDB, setup func() r.DeliverySetup) Delivery {
	return Delivery{db: db, setup: setup}
}

func (d Delivery) owner(ctx context.Context) (string, bool) {
	p, _ := identity.PrincipalFromContext(ctx)
	key, err := workspaceaccess.OwnerKey(ctx)
	available := d.setup != nil && err == nil && !database.IsTestMode(ctx) && p.CanonicalSubject != "" &&
		key == workspaceaccess.PartitionKey("bound", "", p.CanonicalSubject)
	return p.CanonicalSubject, available
}

// Status reads the settings with the sender's state for an available owner.
func (d Delivery) Status(ctx context.Context) (r.DeliveryStatus, error) {
	_, available := d.owner(ctx)
	status, err := r.ReadDeliveryStatus(ctx, d.db, available)
	if err != nil {
		return r.DeliveryStatus{}, err
	}
	if available {
		if state := d.setup(); state != r.DeliveryReady {
			status.Status = string(state)
			status.HubID = ""
		}
	}
	return status, nil
}

// Save replaces the settings at expectedRevision.
func (d Delivery) Save(ctx context.Context, settings r.DeliverySettings, expectedRevision int64) (r.DeliveryStatus, error) {
	recipient, available := d.owner(ctx)
	if !available {
		return r.DeliveryStatus{}, errDeliveryUnavailable
	}
	if _, err := r.SaveDeliverySettings(ctx, d.db, recipient, settings, expectedRevision); err != nil {
		var conflict r.ErrDeliveryConflict
		if errors.As(err, &conflict) {
			return r.DeliveryStatus{}, err
		}
		return r.DeliveryStatus{}, errors.Join(errInvalidDelivery, err)
	}
	return d.Status(ctx)
}

func deliveryError(err error) error {
	var conflict r.ErrDeliveryConflict
	switch {
	case errors.Is(err, errDeliveryUnavailable):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.As(err, &conflict):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, errInvalidDelivery):
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewError(connect.CodeInternal, errors.New("notification status is temporarily unavailable"))
}

func (h *connectHandler) GetReminderDelivery(ctx context.Context, _ *connect.Request[v.GetReminderDeliveryRequest]) (*connect.Response[v.GetReminderDeliveryResponse], error) {
	status, err := h.deps.Delivery.Status(ctx)
	if err != nil {
		return nil, deliveryError(err)
	}
	return connect.NewResponse(&v.GetReminderDeliveryResponse{Delivery: deliveryToProto(status)}), nil
}

func (h *connectHandler) SetReminderDelivery(ctx context.Context, req *connect.Request[v.SetReminderDeliveryRequest]) (*connect.Response[v.SetReminderDeliveryResponse], error) {
	in := req.Msg.GetSettings()
	settings := r.DeliverySettings{Kinds: in.GetKinds(), ReviewMinute: int(in.GetReviewMinute()), TransitionMinutes: int(in.GetTransitionMinutes()),
		WeeklyReviewWeekday: int(in.GetWeeklyReviewWeekday()), WeeklyReviewMinute: int(in.GetWeeklyReviewMinute())}
	status, err := h.deps.Delivery.Save(ctx, settings, req.Msg.GetExpectedRevision())
	if err != nil {
		return nil, deliveryError(err)
	}
	return connect.NewResponse(&v.SetReminderDeliveryResponse{Delivery: deliveryToProto(status)}), nil
}

func deliveryToProto(status r.DeliveryStatus) *v.ReminderDelivery {
	s := status.DeliverySettings
	return &v.ReminderDelivery{Revision: s.Revision, Available: status.Available, Status: status.Status,
		Settings: &v.ReminderDeliverySettings{Kinds: s.Kinds, ReviewMinute: int32(s.ReviewMinute), TransitionMinutes: int32(s.TransitionMinutes),
			WeeklyReviewWeekday: int32(s.WeeklyReviewWeekday), WeeklyReviewMinute: int32(s.WeeklyReviewMinute)}}
}

// mountDeliveryPreferences serves the REST alias. A PUT body starts from the
// stored settings, so fields it omits keep their values; without
// expected_revision it saves over the current revision.
func mountDeliveryPreferences(router *mux.Router, delivery Delivery) {
	router.HandleFunc(deliveryPreferencesPath, func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		status, err := delivery.Status(ctx)
		if err == nil && req.Method == http.MethodPut {
			input := struct {
				r.DeliverySettings
				ExpectedRevision *int64 `json:"expected_revision"`
			}{DeliverySettings: status.DeliverySettings}
			decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
			decoder.DisallowUnknownFields()
			if decodeErr := decoder.Decode(&input); decodeErr != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_settings", "Enter valid notification preferences.")
				return
			}
			expected := status.Revision
			if input.ExpectedRevision != nil {
				expected = *input.ExpectedRevision
			}
			status, err = delivery.Save(ctx, input.DeliverySettings, expected)
		}
		var conflict r.ErrDeliveryConflict
		switch {
		case errors.Is(err, errDeliveryUnavailable):
			httpx.WriteError(w, http.StatusConflict, "delivery_unavailable", "Notification Hub delivery requires a linked Planner owner and deployment setup.")
		case errors.As(err, &conflict):
			httpx.WriteError(w, http.StatusConflict, "revision_conflict", "Notification preferences changed; reload before saving.")
		case errors.Is(err, errInvalidDelivery):
			httpx.WriteError(w, http.StatusBadRequest, "invalid_settings", "Notification preferences could not be saved.")
		case err != nil:
			httpx.WriteError(w, http.StatusInternalServerError, "delivery_unavailable", "Notification status is temporarily unavailable.")
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(status)
		}
	}).Methods(http.MethodGet, http.MethodPut)
}
