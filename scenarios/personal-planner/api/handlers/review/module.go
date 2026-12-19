package review

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"

	"personal-planner/internal/goals"
	"personal-planner/internal/module"
	r "personal-planner/internal/review"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

type workspaceClock struct {
	schedule.Clock
	location *time.Location
}

func (clock workspaceClock) Now() time.Time { return clock.Clock.Now().In(clock.location) }

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger, deliverySetup func() r.DeliverySetup) module.Module {
	calendar := goals.PlanningCalendar(db)
	service := r.NewWorkspaceService(db, clock, calendar, goals.NewService(goals.NewSQLiteRepository(db, clock)), goals.NewOutlooks(db, clock, calendar))
	delivery := NewDelivery(db, deliverySetup)
	path, handler := gc.NewReviewServiceHandler(NewConnectHandler(Deps{Service: service, Learning: r.NewLearning(db, clock),
		Estimates: r.NewEstimates(db, clock, calendar), Priorities: r.NewPriorities(db, clock, calendar), Delivery: delivery, Logger: logger}))
	return module.Module{Name: "review", Mount: func(router *mux.Router) {
		connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
		mountDeliveryPreferences(router, delivery)
		router.HandleFunc("/api/v1/review/calibration", func(w http.ResponseWriter, req *http.Request) {
			calibration, err := service.Calibration(req.Context(), req.URL.Query().Get("period"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(calibration)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/agent/read-model", func(w http.ResponseWriter, req *http.Request) {
			model, err := service.AgentReadModel(req.Context(), req.URL.Query().Get("period"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(model)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/goal-variances", func(w http.ResponseWriter, req *http.Request) {
			variances, err := service.GoalVariances(req.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(variances)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/today-signals", func(w http.ResponseWriter, req *http.Request) {
			signals, err := service.TodaySignals(req.Context(), req.URL.Query().Get("date"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(signals)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/goal-drifts", func(w http.ResponseWriter, req *http.Request) {
			drifts, err := service.GoalDrifts(req.Context(), req.URL.Query().Get("date"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(drifts)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/reminders", func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()
			if _, err := workspaceaccess.OwnerKey(ctx); err != nil {
				http.Error(w, "Workspace reminders are unavailable", http.StatusForbidden)
				return
			}
			location, err := workspace.ReadCurrentTimezone(ctx, db)
			if err != nil {
				http.Error(w, "Workspace reminder timezone is unavailable", http.StatusInternalServerError)
				return
			}
			reminders, err := r.NewService(db, workspaceClock{Clock: clock, location: location}).Reminders(ctx, req.URL.Query().Get("date"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reminders)
		}).Methods(http.MethodGet)
		// The daily "win" note is the day's reflection; these routes stay as
		// aliases until the browser moves to GetReflection/SaveReflection.
		router.HandleFunc("/api/v1/review/win", func(w http.ResponseWriter, req *http.Request) {
			reflection, err := service.Reflection(req.Context(), req.URL.Query().Get("date"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reflection)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/win", func(w http.ResponseWriter, req *http.Request) {
			var input struct {
				LocalDate string `json:"local_date"`
				Text      string `json:"text"`
			}
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				http.Error(w, "invalid win", http.StatusBadRequest)
				return
			}
			reflection, err := service.SaveReflection(req.Context(), input.LocalDate, input.Text)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reflection)
		}).Methods(http.MethodPut)
		router.HandleFunc("/api/v1/review/reminder-preferences", func(w http.ResponseWriter, req *http.Request) {
			preferences, err := service.ReminderPreferences(req.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(preferences)
		}).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/review/reminder-preferences", func(w http.ResponseWriter, req *http.Request) {
			var input r.ReminderPreferences
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				http.Error(w, "invalid reminder preferences", http.StatusBadRequest)
				return
			}
			preferences, err := service.SaveReminderPreferences(req.Context(), input)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(preferences)
		}).Methods(http.MethodPut)
	}, Endpoints: Endpoints}
}
