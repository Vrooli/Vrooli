package work

import (
	"encoding/json"
	"log"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	internalwork "personal-planner/internal/work"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	store := internalwork.NewStore(db, clock, internalwork.StoreOptions{})
	path, handler := workconnect.NewWorkServiceHandler(NewConnectHandler(Deps{
		Store: store, Dependencies: internalwork.NewDependencyCommands(db),
		SessionPolicies: internalwork.NewSessionPolicyCommands(db), Logger: logger,
	}))
	return module.Module{Name: "work", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		mountLifecycle(r, db, clock)
		mountRESTAliases(r, store)
	}, Endpoints: Endpoints}
}

// mountRESTAliases keeps the pre-Connect snooze, complete and estimate routes
// for existing callers. Each is a thin alias over the same Store command as
// SnoozeWork, CompleteWork and SetWorkEstimate; new callers use Connect.
func mountRESTAliases(r *mux.Router, store *internalwork.Store) {
	r.HandleFunc("/api/v1/work/{id}/snooze", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Until  string `json:"until"`
			Reason string `json:"reason"`
		}
		if decodeAlias(w, req, &body) {
			_, err := store.Snooze(req.Context(), internalwork.SnoozeInput{ID: mux.Vars(req)["id"], Until: body.Until, Reason: body.Reason})
			aliasResult(w, err)
		}
	}).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/work/{id}/complete", func(w http.ResponseWriter, req *http.Request) {
		_, _, err := store.Complete(req.Context(), mux.Vars(req)["id"], 0)
		aliasResult(w, err)
	}).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/work/{id}/estimate", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			RemainingMinutes int    `json:"remaining_minutes"`
			Reason           string `json:"reason"`
		}
		if decodeAlias(w, req, &body) {
			_, err := store.SetEstimate(req.Context(), mux.Vars(req)["id"], body.RemainingMinutes, body.Reason, 0)
			aliasResult(w, err)
		}
	}).Methods(http.MethodPut)
}

func decodeAlias(w http.ResponseWriter, req *http.Request, target any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 16<<10)).Decode(target); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid work request")
		return false
	}
	return true
}

var aliasStatus = map[connect.Code]struct {
	status int
	code   string
}{
	connect.CodeInvalidArgument:    {http.StatusBadRequest, httpx.CodeInvalidRequest},
	connect.CodeNotFound:           {http.StatusNotFound, httpx.CodeNotFound},
	connect.CodeAborted:            {http.StatusConflict, httpx.CodeAborted},
	connect.CodeAlreadyExists:      {http.StatusConflict, httpx.CodeAlreadyExists},
	connect.CodeFailedPrecondition: {http.StatusConflict, httpx.CodeAborted},
}

func aliasResult(w http.ResponseWriter, err error) {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	mapped := internalwork.ToConnectError(err)
	if known, ok := aliasStatus[connect.CodeOf(mapped)]; ok {
		httpx.WriteError(w, known.status, known.code, err.Error())
		return
	}
	httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not change the task")
}

func Schema() string { return internalwork.Schema() }
