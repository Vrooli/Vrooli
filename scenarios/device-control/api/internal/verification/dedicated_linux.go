package verification

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// Dedicated constructs only the private checkout surface inside the isolated
// worker. No Studio, operator, device, storage router or interactive driver
// startup is involved. The host launcher owns the network and lease.
func Dedicated(
	ctx context.Context, db *sql.DB, activation environment.MapReader, verifier authn.TokenVerifier, origins []string,
	dial func(context.Context, string, string) (net.Conn, error), storageOK func() bool,
) (http.Handler, error) {
	policy := policyFor(activation, nil, time.Now())
	if policy.cutoff.IsZero() || verifier == nil || db == nil || dial == nil || storageOK == nil || !storageOK() {
		return nil, errors.New("dedicated launch requires a valid lease, issuer, broker and private storage")
	}
	if _, err := db.ExecContext(ctx, Schema()); err != nil {
		return nil, err
	}
	w := packagedWorker("/app", "dedicated")
	if !w.provisioned() {
		return nil, errors.New("dedicated verification assets unavailable")
	}
	// Never offer a slot based only on metadata. Exercise the same nested
	// sandbox, broker protocol, browser and observations used by real jobs.
	job := contract.Input{URL: "fixture://healthy", Profile: "standard", ExpectText: "Ready", Interaction: &contract.Interaction{Click: "Show details", ExpectText: "Details"}}
	probe := contract.Report{
		ID: uuid.NewString(), Key: "qualification", URL: job.URL, Profile: job.Profile,
		InputSHA256: job.Fingerprint(), StartedAt: time.Now().UTC(),
	}
	images := w.execute(ctx, job, &probe, openBroker)
	if probe.Status != contract.Passed || len(images) != 2 || policy.slots(time.Now()) == 0 {
		return nil, errors.New("dedicated browser qualification did not pass")
	}

	var unhealthy atomic.Bool
	s := service{
		dedicated: true, verifier: verifier, policy: policy, origins: origins,
		pool:        func(context.Context) (*sql.DB, error) { return db, nil },
		provisioned: func() bool { return !unhealthy.Load() && w.provisioned() && storageOK() },
		connect: func(ctx context.Context, in contract.Input) (*broker, error) {
			if in.Fixture() {
				return openBroker(ctx, in)
			}
			target, err := url.Parse(in.URL)
			if err != nil {
				return nil, err
			}
			if target.Path == "" {
				target.Path = "/"
			}
			return &broker{target: target, client: contract.BrokerClient(dial)}, nil
		},
		execute: func(ctx context.Context, in contract.Input, report *contract.Report, connect source) map[string][]byte {
			images := w.execute(ctx, in, report, connect)
			switch report.Reason {
			case "worker_unavailable", "worker_assets_unavailable", "worker_protocol_error", "browser_unavailable":
				// A broken sandbox must be requalified before new sales.
				unhealthy.Store(true)
			}
			return images
		},
	}
	router := mux.NewRouter().SkipClean(true)
	s.module().Mount(router)
	return router, nil
}
