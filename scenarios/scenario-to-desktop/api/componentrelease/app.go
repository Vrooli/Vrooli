package componentrelease

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/targetmodel"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	appListFile       = "app-list.bin"
	appListSignedFile = "app-list.signed.json"
)

// ErrPlanChanged means that something moved since a person agreed to a plan.
var ErrPlanChanged = errors.New("something changed since this was agreed to, so nothing was published")

// Plan is what publishing would do. Making one changes nothing.
type Plan struct {
	Digest    string
	Sentences []string
	// Blocked is why it cannot be done, in one sentence. Empty: it can.
	Blocked string
}

// seal names the plan by what it says and what it was decided from.
func (p *Plan) seal(from ...any) error {
	encoded, err := json.Marshal([]any{p.Sentences, p.Blocked, from})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(encoded)
	p.Digest = hex.EncodeToString(sum[:])
	return nil
}

// agreed holds a fresh plan against the one that a person said yes to.
func (p *Plan) agreed(digest string) error {
	if digest == "" || digest != p.Digest {
		return ErrPlanChanged
	}
	if p.Blocked != "" {
		return errors.New(p.Blocked)
	}
	return nil
}

// AppRequest publishes a whole app that `vrooli scenario package` staged.
type AppRequest struct {
	StageDir string
	// Site is the public address of the website, such as https://vrooli.com.
	Site          string
	TrustAnchor   string
	RemoteProfile string
}

// AppPlan is the plan for one package.
type AppPlan struct {
	Plan
	Entry component.Entry
}

// PlanApp reads a staged app and says what publishing it would do.
func PlanApp(req AppRequest) (*AppPlan, error) {
	raw, err := os.ReadFile(filepath.Join(req.StageDir, "entry.json"))
	if err != nil {
		return nil, fmt.Errorf("read staged app: %w", err)
	}
	plan := &AppPlan{}
	entry := &plan.Entry
	if err := json.Unmarshal(raw, entry); err != nil {
		return nil, fmt.Errorf("read staged app: %w", err)
	}
	if entry.Kind != component.KindApp {
		return nil, errors.New("the stage does not hold an app")
	}
	address := offers.FileURL(req.Site, entry.ID, entry.SHA256)
	if entry.ArtifactURL != "" && entry.ArtifactURL != address {
		return nil, fmt.Errorf("the staged app belongs to another site: %s", entry.ArtifactURL)
	}
	entry.ArtifactURL = address
	if _, err := offers.SiteOf(*entry); err != nil {
		return nil, err
	}
	if _, err := entry.CanonicalBytes(); err != nil {
		return nil, err
	}
	if err := matchesArchive(filepath.Join(req.StageDir, "component.tar.gz"), *entry); err != nil {
		return nil, err
	}
	if checked, err := entry.WithStartProof(req.StageDir); err != nil {
		plan.Blocked = err.Error()
	} else {
		// Bind the checked target and archive to the reviewed entry. A
		// changed or missing check invalidates the release before signing.
		*entry = checked
		plan.Sentences = []string{
			fmt.Sprintf("%s %s from %s is signed with the release key and uploaded to %s, for %s/%s (%.1f MB).", entry.ID, entry.Version, entry.Publisher, req.Site, entry.OS, entry.Arch, float64(entry.Size)/1e6),
			"Nobody sees it before the list of apps is published.",
		}
	}
	return plan, plan.seal(entry, req.RemoteProfile)
}

func matchesArchive(path string, entry component.Entry) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read staged app: %w", err)
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return fmt.Errorf("read staged app: %w", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != entry.SHA256 {
		return errors.New("the staged package is not the one its description names")
	}
	return nil
}

// PublishApp carries out the plan with this digest: it gives the staged app its
// address, has it signed and uploads it. People see it when the list of apps is
// published next.
func PublishApp(ctx context.Context, signer Signer, publisher Publisher, req AppRequest, digest string) (*Result, error) {
	if signer == nil || publisher == nil || strings.TrimSpace(req.RemoteProfile) == "" {
		return nil, errors.New("signer, publisher and remote profile are required")
	}
	plan, err := PlanApp(req)
	if err != nil {
		return nil, err
	}
	if err := plan.agreed(digest); err != nil {
		return nil, err
	}
	publicKey, err := os.ReadFile(req.TrustAnchor)
	if err != nil {
		return nil, fmt.Errorf("read release trust anchor: %w", err)
	}
	encoded, err := json.MarshalIndent(plan.Entry, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(req.StageDir, "entry.json"), append(encoded, '\n'), 0o600); err != nil {
		return nil, fmt.Errorf("write staged app: %w", err)
	}
	platform, err := desktopTarget(plan.Entry.OS, plan.Entry.Arch)
	if err != nil {
		return nil, err
	}
	return signAndPublish(ctx, signer, publisher, stagedPackage{dir: req.StageDir, entry: plan.Entry, publicKey: publicKey, remoteProfile: req.RemoteProfile, platform: platform})
}

// desktopTarget is the name that the artifact store has for a system.
func desktopTarget(osName, arch string) (string, error) {
	if arch == "amd64" {
		arch = "x64"
	}
	target := osName + "-" + arch
	if _, _, err := targetmodel.ProjectDesktopPlatform(target); err != nil {
		return "", err
	}
	return target, nil
}

// ListSigner has the release key's owner sign the list of apps in a stage.
type ListSigner interface {
	SignAppList(context.Context, string) error
}

func (s VrooliSigner) SignAppList(ctx context.Context, stage string) error {
	executable := strings.TrimSpace(s.Executable)
	if executable == "" {
		executable = "vrooli"
	}
	if output, err := exec.CommandContext(ctx, executable, "release-authority", "sign-app-list", "--stage", stage).CombinedOutput(); err != nil {
		return fmt.Errorf("signing the list of apps failed: %w (%s)", err, safeCommandSummary(output))
	}
	return nil
}

// ListPublisher is the website's side of publishing the list.
type ListPublisher interface {
	PrepareAppList(ctx context.Context, remoteProfile string) (*listv1.PrepareAppListResponse, error)
	PublishAppList(ctx context.Context, remoteProfile string, signed *listv1.SignedAppList) (*listv1.PublishAppListResponse, error)
}

// ListPlan is the plan for the next list of apps.
type ListPlan struct {
	Plan
	// Changed is false when people already see this list.
	Changed bool
	Apps    int
	LeftOut []*listv1.LeftOutApp

	encoded        []byte
	previous, next *listv1.AppList
}

// PlanList says how the list that the website's records describe differs from
// the one people see.
func PlanList(ctx context.Context, publisher ListPublisher, remoteProfile string) (*ListPlan, error) {
	prepared, err := publisher.PrepareAppList(ctx, remoteProfile)
	if err != nil {
		return nil, fmt.Errorf("prepare the list of apps: %w", err)
	}
	list, err := offers.Decode(prepared.GetList())
	if err != nil {
		return nil, err
	}
	seen := &listv1.AppList{}
	if len(prepared.GetPublished()) > 0 {
		if seen, err = offers.Decode(prepared.GetPublished()); err != nil {
			return nil, fmt.Errorf("the list people see now: %w", err)
		}
	}
	plan := &ListPlan{previous: seen, next: list, Changed: prepared.GetChanged(), Apps: len(list.GetApps()), LeftOut: prepared.GetLeftOut(), encoded: prepared.GetList()}
	if plan.Changed {
		plan.Sentences = differences(seen, list)
	} else {
		plan.Blocked = "People already see this list."
	}
	for _, app := range plan.LeftOut {
		plan.Sentences = append(plan.Sentences, fmt.Sprintf("%s is not on it: %s.", app.GetId(), app.GetReason()))
	}
	// The website says a new time with every answer.
	agreed := proto.CloneOf(list)
	agreed.PublishedAt = nil
	content, err := proto.MarshalOptions{Deterministic: true}.Marshal(agreed)
	if err != nil {
		return nil, err
	}
	return plan, plan.seal(content, remoteProfile)
}

// differences says what people will notice.
func differences(seen, next *listv1.AppList) []string {
	before := map[string]*listv1.ListedApp{}
	for _, app := range seen.GetApps() {
		before[app.GetId()] = app
	}
	gone := map[string]string{}
	for _, app := range next.GetWithdrawn() {
		gone[app.GetId()] = app.GetReason()
	}
	var said []string
	for _, app := range next.GetApps() {
		old := before[app.GetId()]
		delete(before, app.GetId())
		switch {
		case old == nil:
			said = append(said, fmt.Sprintf("%s is new, for %s.", app.GetId(), systemsOf(app)))
		case !proto.Equal(old, app):
			said = append(said, fmt.Sprintf("%s changes, and is there for %s.", app.GetId(), systemsOf(app)))
		}
	}
	for _, app := range seen.GetApps() {
		if _, missing := before[app.GetId()]; !missing {
			continue
		}
		if reason, withdrawn := gone[app.GetId()]; withdrawn {
			said = append(said, fmt.Sprintf("%s is no longer offered: %s", app.GetId(), reason))
		} else {
			said = append(said, app.GetId()+" is no longer on the list.")
		}
	}
	return append(said, fmt.Sprintf("People see %d apps after this.", len(next.GetApps())))
}

func systemsOf(app *listv1.ListedApp) string {
	names := make([]string, 0, len(app.GetPackages()))
	for _, item := range app.GetPackages() {
		names = append(names, fmt.Sprintf("%s/%s (%s)", item.GetOs(), item.GetArch(), item.GetVersion()))
	}
	return strings.Join(names, ", ")
}

// ListResult says what people can see now.
type ListResult struct {
	Sequence uint64
	Apps     int
	LeftOut  []*listv1.LeftOutApp
}

// PublishList signs the list with this plan's digest and publishes it. The
// website prepares it, the key's owner signs it, and the website serves those
// bytes. Nobody else can change it on the way.
func PublishList(ctx context.Context, signer ListSigner, publisher ListPublisher, trustAnchor, remoteProfile, digest string) (*ListResult, error) {
	publicKey, err := os.ReadFile(trustAnchor)
	if err != nil {
		return nil, fmt.Errorf("read release trust anchor: %w", err)
	}
	plan, err := PlanList(ctx, publisher, remoteProfile)
	if err != nil {
		return nil, err
	}
	if err := plan.agreed(digest); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp("", "vrooli-app-list-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err := os.WriteFile(filepath.Join(stage, appListFile), plan.encoded, 0o600); err != nil {
		return nil, err
	}
	if err := signer.SignAppList(ctx, stage); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(stage, appListSignedFile))
	if err != nil {
		return nil, fmt.Errorf("read the signed list: %w", err)
	}
	signed := &listv1.SignedAppList{}
	if err := protojson.Unmarshal(raw, signed); err != nil {
		return nil, fmt.Errorf("read the signed list: %w", err)
	}
	if _, err := offers.Verify(signed, publicKey); err != nil {
		return nil, err
	}
	if !bytes.Equal(signed.GetList(), plan.encoded) {
		return nil, errors.New("another list was signed than the one the website prepared")
	}
	published, err := publisher.PublishAppList(ctx, remoteProfile, signed)
	if err != nil {
		return nil, fmt.Errorf("publish the list of apps: %w", err)
	}
	return &ListResult{Sequence: published.GetSequence(), Apps: int(published.GetApps()), LeftOut: plan.LeftOut}, nil
}
