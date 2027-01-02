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
	"scenario-authenticator/cli/domains/auth"
	"scenario-authenticator/cli/internal/operatortoken"
	"scenario-authenticator/cli/internal/principalsync"
)

// handlers holds the host the sync runs against; tests replace it.
type handlers struct {
	store     principalsync.CredentialStore
	lifecycle principalsync.Lifecycle
	// issuer builds the issuer an apply uses, given the --access-token flag.
	issuer func(accessToken string) principalsync.Issuer
	// signIn asks the person at the terminal for the session issuing needs.
	signIn   func() (string, error)
	retained func(root, release string) principalsync.RetainedActivator
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	return &handlers{
		store:     authorityStore{},
		lifecycle: vrooliLifecycle{stderr: os.Stderr},
		retained: func(root, release string) principalsync.RetainedActivator {
			return retainedEnrollment{root: root, priorID: release, run: runVrooli, progress: os.Stderr}
		},
		signIn: func() (string, error) {
			httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
			return auth.SignIn(accountsconnect.NewAccountsServiceClient(httpClient, baseURL))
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
	// An identified agent run applies by default: reconciling declared service
	// identities is the operator's policy, not a per-run human gate. The operator
	// may turn delegation off (VROOLI_AGENT_SERVICE_PRINCIPAL_ADMIN=0), and only
	// then is an agent's --apply a preview that never enters the mutating path.
	verifyOnly := apply && operatortoken.InAgentRun() && !operatortoken.AgentAdminAllowed()
	apply = apply && !verifyOnly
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
		token := ctx.Flag("access-token")
		if ctx.BoolFlag("sign-in") {
			if token, err = h.signIn(); err != nil {
				return err
			}
		}
		deps.Issuer = h.issuer(token)
		if release != "" {
			deps.Retained = h.retained(root, release)
		}
	}
	report, err := principalsync.Run(context.Background(), deps, principalsync.Options{
		Apply: apply, Rotate: ctx.FlagValues("rotate"), Only: ctx.FlagValues("only"), ExpectedPlanDigest: ctx.Flag("expected-plan-digest"),
	})
	if verifyOnly {
		if err != nil {
			return err
		}
		if report.Plan.Changed() || anyAction(report) {
			return fmt.Errorf("service identity reconciliation needs changes or has unknown credential state and delegated administration is off (%s). Unset it, or preview with %s and apply with %s --apply", operatortoken.AgentAdminEnv, syncCommand, syncCommand)
		}
	}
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
