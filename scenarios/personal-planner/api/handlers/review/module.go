package review

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"

	"personal-planner/internal/goals"
	"personal-planner/internal/module"
	r "personal-planner/internal/review"
)

// Module serves review. reminders are the readers reminder notices need
// from domains review cannot import (see r.Sources).
func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger, reminders r.Sources) module.Module {
	calendar := goals.PlanningCalendar(db)
	service := r.NewWorkspaceService(db, clock, calendar, goals.NewService(goals.NewSQLiteRepository(db, clock)), goals.NewOutlooks(db, clock, calendar))
	path, handler := gc.NewReviewServiceHandler(NewConnectHandler(Deps{Service: service, Learning: r.NewLearning(db, clock),
		Estimates: r.NewEstimates(db, clock, calendar), Priorities: r.NewPriorities(db, clock, calendar),
		Reminders: NewReminders(db, clock, reminders), Logger: logger}))
	return module.Module{Name: "review", Mount: func(router *mux.Router) {
		connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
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
	}, Endpoints: Endpoints}
}
