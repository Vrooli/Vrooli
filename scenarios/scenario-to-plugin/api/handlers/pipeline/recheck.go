package pipeline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	conf "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// MonthlyRecheckInterval is the fixed interval used by the Runbook's monthly
// published-version maintenance task.
const MonthlyRecheckInterval = 30 * 24 * time.Hour

// MonthlyRechecker runs the published-package check on a cancellable schedule.
// It is started and joined by API main's lifecycle cleanup.
type MonthlyRechecker struct {
	handler *handler
	clock   schedule.Clock
	logger  *log.Logger
}

func (w *MonthlyRechecker) Run(ctx context.Context) {
	if w.clock == nil {
		w.clock = schedule.System()
	}
	if w.logger == nil {
		w.logger = log.Default()
	}
	for {
		timer := w.clock.NewTimer(MonthlyRecheckInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C():
			if ctx.Err() != nil {
				return
			}
			if err := w.handler.recheckPublished(ctx); err != nil && ctx.Err() == nil {
				w.logger.Printf("monthly published-package recheck incomplete: %v", err)
			}
		}
	}
}

func (h *handler) recheckPublished(ctx context.Context) error {
	if h.db == nil {
		return errors.New("published-package recheck requires durable database")
	}
	rows, err := h.db.QueryContext(ctx, `SELECT DISTINCT p.id, p.scenario, p.source_revision, p.digest, p.artifact_root, p.state, p.mcp_authentication
		FROM plugin_publications pub JOIN plugin_packages p ON p.id = pub.package_id ORDER BY p.id`)
	if err != nil {
		return fmt.Errorf("list published packages: %w", err)
	}
	packages := make([]packageRecord, 0)
	for rows.Next() {
		p := &comp.Package{}
		if err := rows.Scan(&p.Id, &p.Scenario, &p.SourceRevision, &p.Digest, &p.ArtifactRoot, &p.State, &p.McpAuthentication); err != nil {
			rows.Close()
			return fmt.Errorf("read published package: %w", err)
		}
		packages = append(packages, packageRecord{Package: p, Root: p.ArtifactRoot, ScenarioRoot: h.scenarioRoot(p.Scenario)})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate published packages: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close published package list: %w", err)
	}
	var failures []error
	for _, p := range packages {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		h.mu.Lock()
		h.packages[p.Package.Id] = p
		h.mu.Unlock()
		_, checkErr := h.Check(ctx, connect.NewRequest(&conf.CheckRequest{PackageId: p.Package.Id}))
		if checkErr != nil {
			if ctx.Err() != nil {
				return errors.Join(append(failures, ctx.Err())...)
			}
			if persistErr := h.persistUnavailableRun(ctx, p, "checker_error"); persistErr != nil {
				failures = append(failures, fmt.Errorf("record unavailable check for %s: %w", p.Package.Id, persistErr))
			}
		}
	}
	return errors.Join(failures...)
}

func (h *handler) persistUnavailableRun(ctx context.Context, p packageRecord, reason string) error {
	if h.db == nil {
		return errors.New("unavailable result requires durable database")
	}
	_, err := h.db.ExecContext(ctx, `INSERT INTO conformance_runs (package_id, artifact_digest, passed, availability, unavailable_reason) VALUES (?, ?, NULL, 'unavailable', ?)`, p.Package.Id, p.Package.Digest, reason)
	return err
}

func isUnavailableManifestResult(result *conf.CheckResponse) bool {
	if result.ManifestRevision == "missing" {
		return true
	}
	for _, finding := range result.Findings {
		if finding.GetMessage() == "pinned cli-manifest.json is missing or invalid" {
			return true
		}
	}
	return false
}

// GetHistory is a bounded, read-only projection. Package bytes and credentials
// are never selected; finding messages pass through the scenario redactor.
func (h *handler) GetHistory(ctx context.Context, req *connect.Request[conf.GetHistoryRequest]) (*connect.Response[conf.GetHistoryResponse], error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("verified operator identity required"))
	}
	if h.db == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
	}
	packageID := req.Msg.PackageId
	var exists int
	if err := h.db.QueryRowContext(ctx, `SELECT 1 FROM plugin_packages WHERE id = ?`, packageID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("package not found"))
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
	}
	rows, err := h.db.QueryContext(ctx, `SELECT r.id, r.artifact_digest, COALESCE(p.revision, ''), r.availability, r.passed, r.unavailable_reason, r.created_at
		FROM conformance_runs r LEFT JOIN manifest_pins p ON p.run_id = r.id
		WHERE r.package_id = ? ORDER BY r.id DESC LIMIT 50`, packageID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
	}
	result := &conf.GetHistoryResponse{PackageId: packageID, Runs: make([]*conf.ConformanceRun, 0)}
	for rows.Next() {
		var run conf.ConformanceRun
		var passed sql.NullInt64
		if err := rows.Scan(&run.Id, &run.ArtifactDigest, &run.ManifestRevision, &run.Availability, &passed, &run.UnavailableReason, &run.CreatedAt); err != nil {
			_ = rows.Close()
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
		}
		if passed.Valid {
			run.Passed = wrapperspb.Bool(passed.Int64 != 0)
		}
		run.Findings = make([]*conf.Finding, 0)
		result.Runs = append(result.Runs, &run)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
	}
	if err := rows.Close(); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
	}
	for i := range result.Runs {
		findings, err := h.db.QueryContext(ctx, `SELECT code, message, path FROM findings WHERE run_id = ? ORDER BY id`, result.Runs[i].Id)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
		}
		for findings.Next() {
			var finding conf.Finding
			if err := findings.Scan(&finding.Code, &finding.Message, &finding.Path); err != nil {
				_ = findings.Close()
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
			}
			finding.Message = redact(finding.Message)
			finding.Path = redact(finding.Path)
			result.Runs[i].Findings = append(result.Runs[i].Findings, &finding)
		}
		if err := findings.Err(); err != nil {
			_ = findings.Close()
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
		}
		if err := findings.Close(); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("conformance history unavailable"))
		}
	}
	return connect.NewResponse(result), nil
}
