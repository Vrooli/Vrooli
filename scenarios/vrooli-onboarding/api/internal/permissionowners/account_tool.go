package permissionowners

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/internal/accounttool"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
)

// AccountToolOperator is the narrow seam over the shared account-tool owner.
// It exists so focused tests can inject a private fixture without touching the
// host or performing a real install.
type AccountToolOperator interface {
	Review(ctx context.Context, home, name string) (accounttool.Plan, error)
	Apply(ctx context.Context, home, name, reviewSHA256 string) (accounttool.Plan, error)
}

type hostAccountToolOwner struct{}

func (hostAccountToolOwner) Review(ctx context.Context, home, name string) (accounttool.Plan, error) {
	return accounttool.Review(ctx, home, name)
}

func (hostAccountToolOwner) Apply(ctx context.Context, home, name, reviewSHA256 string) (accounttool.Plan, error) {
	return accounttool.Apply(ctx, home, name, reviewSHA256)
}

// Test seams for the account-tool owner and account root.
var (
	AccountToolOwner AccountToolOperator = hostAccountToolOwner{}
	AccountToolHome                      = func() (string, error) { return config.HomeDir() }
)

func requireLocalAccountToolTarget(target string) error {
	if strings.TrimSpace(target) != "local" {
		return errors.New("optional account tools are available only on the local host control plane")
	}
	return nil
}

func requireAccountToolOwner(ctx context.Context) error {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || !principal.IsVerified() || principal.Subject == "" {
		return errors.New("a verified person at this computer has to approve optional account tools")
	}
	if err := authz.RequireMutation(ctx); err != nil {
		return errors.New("a verified person at this computer has to approve optional account tools")
	}
	return nil
}

func validAccountToolName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func validAccountToolDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func accountToolReview(ctx context.Context, target, name string) (hostdomain.AccountToolPlan, error) {
	if err := requireLocalAccountToolTarget(target); err != nil {
		return hostdomain.AccountToolPlan{}, err
	}
	if err := requireAccountToolOwner(ctx); err != nil {
		return hostdomain.AccountToolPlan{}, err
	}
	name = strings.TrimSpace(name)
	if !validAccountToolName(name) {
		return hostdomain.AccountToolPlan{}, errors.New("choose an optional account tool by name")
	}
	home, err := AccountToolHome()
	if err != nil {
		return hostdomain.AccountToolPlan{}, errors.New("Vrooli could not find your account folder.")
	}
	plan, err := AccountToolOwner.Review(ctx, home, name)
	if err != nil {
		return hostdomain.AccountToolPlan{}, accountToolReviewError(err)
	}
	return mapAccountToolPlan(plan), nil
}

func accountToolApply(ctx context.Context, target, name, review string, approve bool) (hostdomain.AccountToolPlan, error) {
	if !approve {
		return hostdomain.AccountToolPlan{}, errors.New("confirm the reviewed account tool change before applying")
	}
	if err := requireLocalAccountToolTarget(target); err != nil {
		return hostdomain.AccountToolPlan{}, err
	}
	if err := requireAccountToolOwner(ctx); err != nil {
		return hostdomain.AccountToolPlan{}, err
	}
	name = strings.TrimSpace(name)
	if !validAccountToolName(name) {
		return hostdomain.AccountToolPlan{}, errors.New("choose an optional account tool by name")
	}
	review = strings.ToLower(strings.TrimSpace(review))
	if !validAccountToolDigest(review) {
		return hostdomain.AccountToolPlan{}, errors.New("the reviewed account tool plan digest is required")
	}
	home, err := AccountToolHome()
	if err != nil {
		return hostdomain.AccountToolPlan{}, errors.New("Vrooli could not find your account folder.")
	}
	fresh, err := AccountToolOwner.Review(ctx, home, name)
	if err != nil {
		return hostdomain.AccountToolPlan{}, accountToolReviewError(err)
	}
	if !strings.EqualFold(fresh.ReviewSHA256, review) {
		return hostdomain.AccountToolPlan{}, errors.New("The reviewed account tool plan is no longer current. Review it again before applying.")
	}
	if fresh.Action == "blocked" {
		return hostdomain.AccountToolPlan{}, errors.New("This optional account tool cannot be changed on this computer.")
	}
	current, err := AccountToolOwner.Apply(ctx, home, name, review)
	if err != nil {
		return hostdomain.AccountToolPlan{}, accountToolApplyError(err)
	}
	if current.Action != "keep" {
		return hostdomain.AccountToolPlan{}, errors.New("This optional account tool change did not produce a verified installation. Review it again before retrying.")
	}
	return mapAccountToolPlan(current), nil
}

func mapAccountToolPlan(plan accounttool.Plan) hostdomain.AccountToolPlan {
	return hostdomain.AccountToolPlan{
		Name: plan.Name, Version: plan.Version, Action: plan.Action,
		SHA256: plan.SHA256, ReviewSHA256: plan.ReviewSHA256, Reason: plan.Reason,
		DownloadBytes: plan.DownloadBytes, InstalledBytes: plan.InstalledBytes,
		RequiredBytes: plan.RequiredBytes,
	}
}

func accountToolReviewError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("The optional account tool review was canceled.")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("The optional account tool review took too long. Try again.")
	default:
		return errors.New("Vrooli could not review this optional account tool. Try again.")
	}
}

func accountToolApplyError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("The optional account tool change was canceled.")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("The optional account tool change took too long. Review it again before retrying.")
	default:
		return errors.New("This optional account tool could not be changed. Review it again before retrying.")
	}
}
