package serviceprincipals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"scenario-authenticator/cli/internal/operatortoken"
	"scenario-authenticator/cli/internal/principalsync"
)

// handlers holds the host the sync runs against; tests replace it.
type handlers struct {
	store     principalsync.CredentialStore
	lifecycle principalsync.Lifecycle
	// issuer builds the issuer an apply uses, given the --access-token flag.
	issuer   func(accessToken string) principalsync.Issuer
	retained func(root, release string) principalsync.RetainedActivator
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	return &handlers{
		store:     authorityStore{},
		lifecycle: vrooliLifecycle{stderr: os.Stderr},
		retained: func(root, release string) principalsync.RetainedActivator {
			return retainedEnrollment{root: root, priorID: release, run: runVrooli, progress: os.Stderr}
		},
		issuer: func(accessToken string) principalsync.Issuer {
			httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
			return &rpcIssuer{client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL), accessToken: accessToken}
		},
	}
}

// syncCommand is the exact command the operator runs.
const syncCommand = "scenario-authenticator service-principals sync"

func (h *handlers) sync(ctx cliapp.RunContext) error {
	apply := ctx.BoolFlag("apply")
	if apply && operatortoken.InAgentRun() {
		return fmt.Errorf("--apply changes who may act as a service and restarts scenario-authenticator, which is the operator's decision, not an agent run's; run the dry run (%s), show the operator what it would add, and let them run %s --apply", syncCommand, syncCommand)
	}
	root := strings.TrimSpace(ctx.Flag("root"))
	if root == "" {
		root = cliutil.ResolveRepoRoot()
	}
	if root == "" {
		return errors.New("cannot find the repository root; pass --root")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve repository root: %w", err)
	}
	release := strings.TrimSpace(ctx.Flag("retain-runtime"))
	if release != "" {
		if !validReleaseID(release) {
			return errors.New("--retain-runtime requires a verified retained release ID")
		}
		if apply && strings.TrimSpace(ctx.Flag("expected-plan-digest")) == "" {
			return errors.New("--retain-runtime --apply requires the reviewed --expected-plan-digest")
		}
	}
	deps := principalsync.Deps{
		Root:       root,
		ConfigPath: filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json"),
		Issuers:    ctx.FlagValues("issuer"),
		Store:      h.store,
		Lifecycle:  h.lifecycle,
	}
	if apply {
		deps.Issuer = h.issuer(ctx.Flag("access-token"))
		if release != "" {
			deps.Retained = h.retained(root, release)
		}
	}
	report, err := principalsync.Run(context.Background(), deps, principalsync.Options{
		Apply: apply, Rotate: ctx.FlagValues("rotate"), Only: ctx.FlagValues("only"), ExpectedPlanDigest: ctx.Flag("expected-plan-digest"),
	})
	if len(report.Principals) == 0 && err != nil {
		return err
	}
	applyCommand := syncCommand + " --apply"
	if explicitRoot := strings.TrimSpace(ctx.Flag("root")); explicitRoot != "" {
		applyCommand += " --root " + shellQuote(explicitRoot)
	}
	if release != "" {
		applyCommand += " --retain-runtime " + shellQuote(release) + " --expected-plan-digest " + shellQuote(report.PlanDigest)
	}
	for _, flag := range []string{"only", "issuer", "rotate"} {
		for _, value := range ctx.FlagValues(flag) {
			applyCommand += " --" + flag + " " + shellQuote(value)
		}
	}
	rendered := renderReport(report, err, applyCommand)
	if renderErr := ctx.RenderMutation(rendered); renderErr != nil {
		return renderErr
	}
	return err
}
