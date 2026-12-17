package verification

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/principalrole"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
)

const commerce = "landing-page-business-suite"

var Endpoints = []module.EndpointDescriptor{
	{ID: "verification_execute", Method: "POST", Path: contract.Path, Category: "verification", Summary: "Run one bounded Chromium verification", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "verification_erase", Method: "DELETE", Path: contract.Path, Category: "verification", Summary: "Erase or revoke one buyer-bound checkout copy by order key", RESTException: &module.RESTException{
		Reason: module.RESTReasonThirdPartyShape, Note: "Buyer-scoped checkout revocation by header. Success has no body.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request: module.RESTPayload{Transport: "none", Conformance: "none"}, Response: module.RESTPayload{Transport: "none", Conformance: "none"},
			Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}},
	{ID: "verification_list", Method: "GET", Path: contract.Path, Category: "verification", Summary: "List the caller's latest verification reports", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "verification_capacity", Method: "GET", Path: contract.CapacityPath, Category: "verification", Summary: "Read current verification admission slots for service orders", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "verification_preflight", Method: "POST", Path: contract.PreflightPath, Category: "verification", Summary: "Confirm an approved website authorizes a scoped service check", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "verification_report", Method: "GET", Path: contract.Path + "/{id}", Category: "verification", Summary: "Read a verification report and evidence hashes", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "verification_compare", Method: "GET", Path: contract.Path + "/{id}/compare/{previous}", Category: "verification", Summary: "Compare two checks with identical inputs", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "verification_evidence", Method: "GET", Path: contract.Path + "/{id}/evidence/{viewport}", Category: "verification", Summary: "Read a scoped verification screenshot", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface, Note: "Bounded JPEG of the requested viewport.",
	}},
}

type service struct {
	dedicated   bool
	pool        func(context.Context) (*sql.DB, error)
	verifier    authn.TokenVerifier
	origins     []string
	provisioned func() bool
	connect     source
	admission   *siteAdmission
	policy      *workerPolicy
	execute     func(context.Context, contract.Input, *contract.Report, source) map[string][]byte
}

func Module(db *database.RoutedDB) module.Module {
	env := environment.OSReader{}
	worker := newWorker(env)
	return service{
		pool: db.PoolForContext, verifier: checkoutauth.Role.NewVerifier(), policy: loadPolicy(env),
		origins: strings.Split(environment.Value(env, "DEVICE_CONTROL_VERIFICATION_ORIGINS"), ","),
		execute: worker.execute, provisioned: worker.provisioned,
	}.module()
}

func (s service) module() module.Module {
	if s.connect == nil {
		s.connect = openBroker
	}
	s.admission = &siteAdmission{limit: s.policy.limit, origins: make(map[string]siteWindow)}
	routes := Endpoints
	if s.dedicated {
		routes = nil
		for _, e := range Endpoints {
			switch e.ID {
			case "verification_execute", "verification_erase", "verification_capacity", "verification_preflight", "verification_report", "verification_evidence":
				routes = append(routes, e)
			}
		}
	}
	return module.Module{Name: "verification", Endpoints: routes, Mount: func(router *mux.Router) {
		for _, e := range routes {
			router.HandleFunc(e.Path, s.serve).Methods(e.Method)
		}
	}}
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, code, message string) {
	respond(w, status, map[string]string{"code": code, "message": message})
}

func (s service) serve(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	isolation := req.Header.Values(contract.IsolationHeader)
	if (s.dedicated && (len(isolation) != 1 || isolation[0] != contract.DedicatedIsolation)) ||
		(!s.dedicated && len(isolation) != 0) || len(req.Header.Values(contract.LeaseCutoffHeader)) != 0 {
		refuse(w, http.StatusPreconditionFailed, "isolation_required", "The requested worker isolation is unavailable.")
		return
	}
	capacity := req.URL.Path == contract.CapacityPath
	preflight := req.URL.Path == contract.PreflightPath
	var owner string
	var operatorOK bool
	if !s.dedicated {
		owner, operatorOK = operator.Authorize(req)
	}
	owners := req.Header.Values(contract.OwnerHeader)
	if operatorOK {
		// Opening Device Control grants the local workspace only. Checkout
		// controls and buyer bindings always require the LPBS principal.
		if capacity || preflight || req.Method == http.MethodDelete || len(owners) != 0 || len(req.Header.Values(contract.SiteBindingHeader)) != 0 {
			refuse(w, http.StatusForbidden, "verification_forbidden", "Checkout operations require the verification service identity.")
			return
		}
	} else {
		// LPBS calls directly from its backend. A browser rejected by the
		// operator policy cannot retry the same request as that service.
		if len(req.Header.Values("Origin")) != 0 || len(req.Header.Values("Sec-Fetch-Site")) != 0 {
			refuse(w, http.StatusForbidden, "verification_forbidden", "Checkout requires a direct service request.")
			return
		}
		source, err := checkoutauth.Role.VerifiedSource(ctx, s.verifier, req.Header)
		if errors.Is(err, principalrole.ErrRefused) || (err == nil && source != commerce) {
			refuse(w, 403, "verification_forbidden", "The verified identity cannot request website checks.")
			return
		}
		if err != nil || len(req.Header.Values("Authorization")) != 1 {
			refuse(w, 401, "verification_identity_required", "This request is not authorized to access verification reports.")
			return
		}
		if (capacity && len(owners) != 0) || (!capacity && (len(owners) != 1 || !contract.ValidOwner(owners[0]))) {
			refuse(w, 403, "verification_forbidden", "Use the original checkout buyer binding for this operation.")
			return
		}
		if !capacity {
			owner = buyerPrefix + owners[0]
		}
		if s.dedicated {
			w.Header().Set(contract.IsolationHeader, contract.DedicatedIsolation)
			w.Header().Set(contract.LeaseCutoffHeader, s.policy.cutoff.UTC().Format(time.RFC3339Nano))
		}
	}
	db, err := s.pool(ctx)
	if capacity {
		current := contract.Capacity{Status: contract.Unavailable}
		if err == nil {
			current = s.capacity(ctx, db)
		}
		respond(w, http.StatusOK, current)
		return
	}
	st := store{db, owner}
	if err != nil || db == nil || (!preflight && Prune(ctx, db, time.Now().UTC()) != nil) {
		refuse(w, 503, "storage_unavailable", "Verification storage is unavailable.")
		return
	}
	switch req.Method {
	case http.MethodDelete:
		erase(w, req, st)
		return
	case http.MethodPost:
		s.submit(w, req, st, !operatorOK, preflight)
		return
	}
	id, view := mux.Vars(req)["id"], mux.Vars(req)["viewport"]
	switch {
	case view != "":
		var data []byte
		data, err = st.image(ctx, id, view)
		if err == nil {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("X-Content-SHA256", contract.Digest(data))
			_, _ = w.Write(data)
			return
		}
	case id != "":
		var result contract.Report
		result, err = st.get(ctx, id)
		if previous := mux.Vars(req)["previous"]; previous != "" && err == nil {
			var prior contract.Report
			prior, err = st.get(ctx, previous)
			if err == nil {
				diff, compareErr := contract.Compare(prior, result)
				if compareErr != nil {
					refuse(w, 409, "incompatible_reports", compareErr.Error())
					return
				}
				respond(w, 200, diff)
				return
			}
		}
		if err == nil {
			writeReport(w, result)
			return
		}
	default:
		cursor := req.URL.Query().Get("cursor")
		if cursor != "" && !contract.ValidID(cursor) {
			refuse(w, 400, "invalid_cursor", "Use the previous page's next_cursor.")
			return
		}
		var page contract.History
		page, err = st.list(ctx, cursor)
		if err == nil {
			respond(w, 200, page)
			return
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		refuse(w, 404, "not_found", "No such verification or retained evidence.")
		return
	}
	refuse(w, 503, "storage_unavailable", "Verification storage is unavailable.")
}

func writeReport(w http.ResponseWriter, r contract.Report) {
	status := http.StatusOK
	if r.Status == contract.Running {
		status = http.StatusAccepted
		w.Header().Set("Retry-After", "2")
	}
	w.Header().Set("Location", contract.Path+"/"+r.ID)
	respond(w, status, r)
}

func (s service) approved(input contract.Input) bool {
	if input.Fixture() {
		return true
	}
	u, err := url.Parse(input.URL)
	if err != nil {
		return false
	}
	for _, origin := range s.origins {
		if strings.TrimSpace(origin) == "https://"+u.Host {
			return true
		}
	}
	return false
}

func orderKey(key string) bool {
	order, job, ok := strings.Cut(key, ":job:")
	order, prefix := strings.CutPrefix(order, "service-order:")
	return ok && prefix && contract.ValidID(order) && contract.ValidID(job)
}

func erase(w http.ResponseWriter, req *http.Request, st store) {
	keys := req.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !orderKey(keys[0]) || req.ContentLength != 0 || len(req.TransferEncoding) != 0 ||
		req.URL.RawQuery != "" || len(req.Header.Values(contract.SiteBindingHeader)) != 0 {
		refuse(w, 400, "order_key_required", "Use one checkout order and job key without a body or site binding.")
		return
	}
	switch err := st.erase(req.Context(), keys[0]); {
	case errors.Is(err, errBusy):
		w.Header().Set("Retry-After", "2")
		refuse(w, 409, "verification_running", "Retry this erasure when the current job ends.")
	case err != nil:
		refuse(w, 503, "storage_unavailable", "Unable to confirm erasure.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s service) submit(w http.ResponseWriter, req *http.Request, st store, hosted, preflight bool) {
	key := req.Header.Get("Idempotency-Key")
	if !preflight && (len(req.Header.Values("Idempotency-Key")) != 1 || !contract.ValidKey(key)) {
		refuse(w, 400, "key_required", "Use one stable Idempotency-Key of 1 to 160 letters, digits, dots, underscores, colons or hyphens.")
		return
	}
	if s.dedicated && !preflight && !orderKey(key) {
		refuse(w, 400, "order_key_required", "Use the original order and job identifiers from checkout.")
		return
	}
	typ, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if typ != "application/json" || len(req.Header.Values("Content-Type")) != 1 || req.URL.RawQuery != "" {
		refuse(w, 415, "json_required", "Send application/json.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, contract.MaxInputBytes))
	if err != nil {
		refuse(w, 400, "invalid_input", "Supply one bounded verification request.")
		return
	}
	input, err := contract.ParseInput(body)
	if err != nil {
		refuse(w, 400, "invalid_input", err.Error())
		return
	}
	needsSite := preflight || (hosted && !input.Fixture())
	binding := req.Header.Get(contract.SiteBindingHeader)
	if needsSite {
		expected, err := contract.BindingForOwner(req.Header.Get(contract.OwnerHeader), input)
		if err != nil || len(req.Header.Values(contract.SiteBindingHeader)) != 1 || binding != expected {
			refuse(w, 403, "site_grant_required", "Supply the site binding for this buyer and HTTPS check.")
			return
		}
	} else if len(req.Header.Values(contract.SiteBindingHeader)) != 0 || !s.approved(input) {
		refuse(w, 403, "target_not_approved", "This website is outside the configured verification origins.")
		return
	}
	// A retry of an accepted job returns its receipt, even after grant
	// revocation or rental drain. It never re-contacts the website.
	if !preflight && (hosted || !s.policy.cutoff.IsZero() || s.policy.limit == 0) {
		prior, err := st.prior(req.Context(), key, input, binding)
		if !errors.Is(err, sql.ErrNoRows) {
			switch {
			case errors.Is(err, errConflict):
				refuse(w, 409, "key_conflict", errConflict.Error())
			case err != nil:
				refuse(w, 503, "storage_unavailable", "Unable to read verification.")
			default:
				writeReport(w, prior)
			}
			return
		}
	}
	if s.dedicated && !preflight && !s.provisioned() {
		refuse(w, 503, "worker_unavailable", "The isolated worker requires requalification.")
		return
	}
	connect := s.connect
	var grant *contract.SiteGrant
	if needsSite {
		site, status := s.authorizeSite(req.Context(), st.db, input, binding, preflight)
		if site != nil {
			defer site.close()
		}
		if preflight {
			respond(w, http.StatusOK, status)
			return
		}
		if site == nil {
			refuseSite(w, status)
			return
		}
		grant = &site.grant
		connect = func(context.Context, contract.Input) (*broker, error) { return site.broker, nil }
	}
	start := time.Now()
	if grant != nil && !grant.ValidFor(grant.Binding, input, start) {
		refuse(w, 403, "site_grant_required", "Refresh the expiring site grant before starting this check.")
		return
	}
	release, err := s.policy.acquire(start)
	if err != nil {
		if errors.Is(err, errBusy) {
			w.Header().Set("Retry-After", "5")
			refuse(w, 429, "at_capacity", errBusy.Error())
		} else {
			refuse(w, 503, "worker_unavailable", errDraining.Error())
		}
		return
	}
	defer release()
	claim := req.Context()
	if !s.policy.cutoff.IsZero() {
		var cancel context.CancelFunc
		claim, cancel = context.WithDeadline(claim, s.policy.cutoff)
		defer cancel()
	}
	r, fresh, err := st.claim(claim, key, input, start.UTC(), grant, s.policy.slots(start))
	switch {
	case err != nil && s.policy.slots(time.Now()) == 0:
		refuse(w, 503, "worker_unavailable", errDraining.Error())
		return
	case errors.Is(err, errConflict):
		refuse(w, 409, "key_conflict", errConflict.Error())
		return
	case errors.Is(err, errBusy):
		w.Header().Set("Retry-After", "5")
		refuse(w, 429, "at_capacity", errBusy.Error())
		return
	case err != nil:
		refuse(w, 503, "storage_unavailable", "Unable to claim verification.")
		return
	case !fresh:
		writeReport(w, r)
		return
	}
	// Completion belongs to the accepted job even when its caller disconnects.
	// The chosen pool stays bound through publication, including leased tests.
	ctx, cancel := context.WithDeadline(context.WithoutCancel(req.Context()), start.Add(contract.MaxExecution))
	defer cancel()
	var images map[string][]byte
	if s.policy.slots(time.Now()) == 0 {
		r.Status, r.Reason = contract.Unavailable, "worker_unavailable"
	} else {
		images = s.execute(ctx, input, &r, connect)
	}
	r.DurationMS = time.Since(start).Milliseconds()
	if ctx.Err() != nil || r.Status == contract.Running {
		r.Status, r.Reason = contract.Unavailable, "execution_timeout"
	}
	publish, stop := context.WithTimeout(context.WithoutCancel(req.Context()), 5*time.Second)
	defer stop()
	if st.publish(publish, r, images) != nil {
		refuse(w, 503, "receipt_unavailable", "Retry with the same key to recover the accepted job.")
		return
	}
	writeReport(w, r)
}
