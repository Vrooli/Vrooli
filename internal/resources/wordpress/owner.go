// Package wordpress owns local WordPress site containers, their database,
// bounded site snapshots, and recipe application. Callers identify a validated
// site slug; they cannot choose Docker objects, images, mounts or commands.
package wordpress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
)

const (
	ImagePeakBytes          int64 = 5 * 1024 * 1024 * 1024
	SnapshotMaxBytes              = 512 << 20
	ContainerStopSeconds          = 10
	readinessTimeout              = 90 * time.Second
	imageReservationOwner         = "resource:wordpress:images:v1"
	wordpressNetworkPrefix        = "vrooli-wp-"
	databaseVolumePrefix          = "vrooli-wp-dbdata-"
	siteVolumePrefix              = "vrooli-wp-sitedata-"
	databaseContainerPrefix       = "vrooli-wp-db-"
	siteContainerPrefix           = "vrooli-wp-site-"
	labelResource                 = "com.vrooli.resource"
	labelObjectKind               = "com.vrooli.object-kind"
	labelSiteID                   = "com.vrooli.wordpress.site-id"
	resourceLabelValue            = "wordpress"
)

var (
	ErrDockerUnavailable = errors.New("wordpress resource: Docker daemon unavailable")
	ErrImageMissing      = errors.New("wordpress resource: pinned images are not installed; run `vrooli resource wordpress acquire`")
	ErrForeignObject     = errors.New("wordpress resource: refusing to modify an object without matching owner labels")
	ErrInvalidSiteID     = errors.New("wordpress resource: site ID must be a lowercase slug")
	ErrRecipeMissing     = errors.New("wordpress resource: recipe package is not staged by Scenario Dependency Analyzer")
	siteIDPattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
)

// CommandRunner is the only Docker execution seam. Production uses the Docker
// CLI; tests use deterministic fake owners without starting containers.
type CommandRunner interface {
	Run(context.Context, ...string) ([]byte, error)
}

type outputRunner interface {
	RunOutput(context.Context, io.Writer, ...string) error
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return output, fmt.Errorf("docker %s failed: %w: %s", strings.Join(redactSecrets(args), " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func redactSecrets(args []string) []string {
	redacted := append([]string(nil), args...)
	for index, arg := range redacted {
		upper := strings.ToUpper(arg)
		if strings.Contains(upper, "PASSWORD=") || strings.HasPrefix(strings.ToLower(arg), "--admin_password=") {
			if separator := strings.IndexByte(arg, '='); separator >= 0 {
				redacted[index] = arg[:separator+1] + "[redacted]"
			}
		}
	}
	return redacted
}

func (execRunner) RunOutput(ctx context.Context, writer io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = writer
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s failed: %w", strings.Join(args, " "), err)
	}
	return nil
}

// DiskAdmission provides shared host capacity admission for image downloads:
// one disk job on Docker's data root, held to the host disk floor.
type DiskAdmission interface {
	Reserve(ctx context.Context, ownerID, dockerRoot string, peak int64) (DiskLease, error)
}

// DiskLease remains live for the duration of one image acquisition.
type DiskLease interface {
	Heartbeat(context.Context) error
	Release(context.Context) error
}

type (
	capacityAdmission struct{ home string }
	capacityLease     struct {
		store      *capacity.SQLiteStore
		receipt    capacity.DiskJobReceipt
		capability string
	}
)

func (a capacityAdmission) Reserve(ctx context.Context, ownerID, dockerRoot string, peak int64) (DiskLease, error) {
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: a.home})
	if err != nil {
		return nil, fmt.Errorf("open host capacity admission owner: %w", err)
	}
	job := fmt.Sprintf("images-%d", time.Now().UTC().UnixNano())
	receipt, capability, err := store.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: ownerID, JobID: job, Paths: []capacity.DiskJobPath{{Path: dockerRoot, Role: "pinned WordPress images", PeakBytes: peak, DockerRootDir: true}}})
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return &capacityLease{store: store, receipt: receipt, capability: capability}, nil
}

func (l *capacityLease) Heartbeat(ctx context.Context) error {
	return l.store.HeartbeatDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
}
func (l *capacityLease) Release(ctx context.Context) error {
	_, err := l.store.CompleteDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
	return errors.Join(err, l.store.Close())
}

// Owner owns exactly the three pinned images and containers labeled for a
// validated site ID. The caller does not select Docker names or paths.
type Owner struct {
	Home       string
	DataRoot   string
	Profile    ImageSet
	Runner     CommandRunner
	Admission  DiskAdmission
	HTTPClient *http.Client
	PollEvery  time.Duration
}

// NewOwner creates the standard resource owner for a home directory and a
// previously validated image profile.
func NewOwner(home string, profile ImageSet) *Owner {
	return &Owner{
		Home:      home,
		DataRoot:  filepath.Join(home, ".local", "share", "vrooli", "resources", "wordpress"),
		Profile:   profile,
		Admission: capacityAdmission{home: home},
		PollEvery: time.Second,
	}
}

func (o *Owner) runner() CommandRunner {
	if o.Runner != nil {
		return o.Runner
	}
	return execRunner{}
}

func (o *Owner) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 2 * time.Second}
}

// ImageReceipt contains bounded facts about the fixed image acquisition.
type ImageReceipt struct {
	References     []string `json:"references"`
	AlreadyPresent bool     `json:"alreadyPresent"`
	DiskPath       string   `json:"diskPath,omitempty"`
	PeakBytes      int64    `json:"peakBytesReserved,omitempty"`
}

// AcquireImages is the only image-pull path. It reserves capacity on Docker's
// actual data-root filesystem, heartbeats during downloads, and pulls only the
// exact references declared by the resource.
func (o *Owner) AcquireImages(ctx context.Context) (ImageReceipt, error) {
	entries := o.Profile.entries()
	receipt := ImageReceipt{References: make([]string, 0, len(entries))}
	for _, entry := range entries {
		if err := validateImageEntry("profile", entry); err != nil {
			return receipt, err
		}
		receipt.References = append(receipt.References, entry.Reference)
	}
	root, err := o.dockerRoot(ctx)
	if err != nil {
		return receipt, err
	}
	missing := make([]ImageEntry, 0, len(entries))
	for _, entry := range entries {
		present, err := o.imagePresent(ctx, entry.Reference)
		if err != nil {
			return receipt, err
		}
		if !present {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		receipt.AlreadyPresent = true
		return receipt, nil
	}
	if o.Admission == nil {
		return receipt, errors.New("wordpress resource: disk admission owner is unavailable; refusing image acquisition")
	}
	lease, err := o.Admission.Reserve(ctx, imageReservationOwner, root, ImagePeakBytes)
	if err != nil {
		return receipt, fmt.Errorf("admit WordPress image acquisition on %s: %w", root, err)
	}
	receipt.DiskPath, receipt.PeakBytes = root, ImagePeakBytes
	defer func() { _ = lease.Release(context.Background()) }()
	for _, entry := range missing {
		if err := runWithHeartbeat(ctx, lease, func(pullCtx context.Context) error {
			_, runErr := o.runner().Run(pullCtx, "pull", entry.Reference)
			return runErr
		}); err != nil {
			return receipt, fmt.Errorf("acquire pinned WordPress %s image: %w", entry.Version, err)
		}
		if present, err := o.imagePresent(ctx, entry.Reference); err != nil || !present {
			if err != nil {
				return receipt, err
			}
			return receipt, fmt.Errorf("Docker did not retain the acquired pinned WordPress image %q", entry.Reference)
		}
	}
	return receipt, nil
}

func runWithHeartbeat(ctx context.Context, lease DiskLease, operation func(context.Context) error) error {
	operationCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	interval := 30 * time.Second
	heartbeatErr := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-operationCtx.Done():
				return
			case <-ticker.C:
				if err := lease.Heartbeat(operationCtx); err != nil {
					select {
					case heartbeatErr <- err:
					default:
					}
					cancel()
					return
				}
			}
		}
	}()
	err := operation(operationCtx)
	cancel()
	<-done
	select {
	case err := <-heartbeatErr:
		return fmt.Errorf("maintain WordPress image capacity admission: %w", err)
	default:
	}
	return err
}

func (o *Owner) dockerRoot(ctx context.Context) (string, error) {
	if _, err := o.runner().Run(ctx, "info"); err != nil {
		return "", errors.Join(ErrDockerUnavailable, err)
	}
	output, err := o.runner().Run(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return "", errors.Join(ErrDockerUnavailable, err)
	}
	root := strings.TrimSpace(string(output))
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("wordpress resource: Docker reported an invalid data root %q", root)
	}
	return root, nil
}

func (o *Owner) imagePresent(ctx context.Context, reference string) (bool, error) {
	output, err := o.runner().Run(ctx, "image", "inspect", "--format", "{{.Id}}", reference)
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(string(output)) != "", nil
}

// SiteStatus is a bounded state receipt; it contains no passwords or site
// content.
type SiteStatus struct {
	SiteID    string `json:"siteId"`
	Status    string `json:"status"`
	Database  string `json:"database"`
	WordPress string `json:"wordpress"`
	URL       string `json:"url,omitempty"`
	RecipeID  string `json:"recipeId,omitempty"`
}

// Start creates or starts one named site and returns its private-network URL.
func (o *Owner) Start(ctx context.Context, siteID string) (SiteStatus, error) {
	if err := validateSiteID(siteID); err != nil {
		return SiteStatus{}, err
	}
	if err := o.ensureImages(ctx); err != nil {
		return SiteStatus{}, err
	}
	paths, err := o.instancePaths(siteID, true)
	if err != nil {
		return SiteStatus{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return SiteStatus{}, err
	}
	networkName, databaseName, siteName := objectNames(siteID)
	if err := o.ensureNetwork(ctx, networkName, siteID); err != nil {
		return SiteStatus{}, err
	}
	if err := o.ensureVolume(ctx, databaseVolumePrefix+siteID, siteID, "database-data"); err != nil {
		return SiteStatus{}, err
	}
	if err := o.ensureVolume(ctx, siteVolumePrefix+siteID, siteID, "site-data"); err != nil {
		return SiteStatus{}, err
	}
	_, err = o.ensureContainer(ctx, databaseName, siteID, "database", func() []string {
		return []string{
			"run", "--detach", "--name", databaseName,
			"--network", networkName, "--network-alias", "database",
			"--label", labelResource + "=" + resourceLabelValue,
			"--label", labelObjectKind + "=database",
			"--label", labelSiteID + "=" + siteID,
			"--env", "MARIADB_ROOT_PASSWORD=" + secrets.RootPassword,
			"--env", "MARIADB_DATABASE=wordpress",
			"--env", "MARIADB_USER=wordpress",
			"--env", "MARIADB_PASSWORD=" + secrets.DatabasePassword,
			"--mount", "type=volume,src=" + databaseVolumePrefix + siteID + ",dst=/var/lib/mysql",
			"--memory", "1g", "--cpus", "1", "--pids-limit", "256",
			o.Profile.Database.Reference,
		}
	}())
	if err != nil {
		return SiteStatus{}, err
	}
	if err := o.waitDatabase(ctx, databaseName, secrets.RootPassword); err != nil {
		return SiteStatus{}, err
	}
	site, err := o.ensureContainer(ctx, siteName, siteID, "site", func() []string {
		return []string{
			"run", "--detach", "--name", siteName,
			"--network", networkName, "--network-alias", "wordpress",
			"--label", labelResource + "=" + resourceLabelValue,
			"--label", labelObjectKind + "=site",
			"--label", labelSiteID + "=" + siteID,
			"--mount", "type=volume,src=" + siteVolumePrefix + siteID + ",dst=/var/www/html",
			"--env", "WORDPRESS_DB_HOST=database:3306",
			"--env", "WORDPRESS_DB_USER=wordpress",
			"--env", "WORDPRESS_DB_PASSWORD=" + secrets.DatabasePassword,
			"--env", "WORDPRESS_DB_NAME=wordpress",
			"--env", "WP_ENVIRONMENT_TYPE=local",
			"--memory", "1g", "--cpus", "1", "--pids-limit", "256",
			o.Profile.Site.Reference,
		}
	}())
	if err != nil {
		return SiteStatus{}, err
	}
	url, err := o.siteURL(ctx, siteName, site)
	if err != nil {
		return SiteStatus{}, err
	}
	if err := o.waitHTTP(ctx, url+"/wp-login.php"); err != nil {
		return SiteStatus{}, err
	}
	if err := o.ensureWordPressInstalled(ctx, siteName, url, secrets); err != nil {
		return SiteStatus{}, err
	}
	return SiteStatus{SiteID: siteID, Status: "running", Database: "running", WordPress: "ready", URL: url}, nil
}

func (o *Owner) ensureWordPressInstalled(ctx context.Context, siteName, siteURL string, secrets instanceSecrets) error {
	baseArgs := o.wpCLIArgs(siteName, secrets.DatabasePassword, true)
	args := append(append([]string{}, baseArgs...), "wp", "core", "is-installed", "--allow-root")
	if _, err := o.runner().Run(ctx, args...); err == nil {
		return nil
	}
	install := append(append([]string{}, baseArgs...), "wp", "core", "install", "--url="+siteURL, "--title=K3 WordPress Ground", "--admin_user=site-admin", "--admin_password="+secrets.AdminPassword,
		"--admin_email=site-admin@example.invalid", "--skip-email", "--allow-root")
	if _, err := o.runner().Run(ctx, install...); err != nil {
		return fmt.Errorf("install the isolated local WordPress site through WP-CLI: %w", err)
	}
	if _, err := o.runner().Run(ctx, args...); err != nil {
		return fmt.Errorf("verify local WordPress installation through WP-CLI: %w", err)
	}
	return nil
}

func (o *Owner) wpCLIArgs(siteName, databasePassword string, joinNetwork bool) []string {
	args := []string{"run", "--rm"}
	if joinNetwork {
		args = append(args, "--network", wordpressNetworkPrefix+strings.TrimPrefix(siteName, siteContainerPrefix))
	}
	args = append(args, "--volumes-from", siteName+":ro",
		"--env", "WORDPRESS_DB_HOST=database:3306", "--env", "WORDPRESS_DB_USER=wordpress", "--env", "WORDPRESS_DB_NAME=wordpress", "--env", "WORDPRESS_DB_PASSWORD="+databasePassword,
		o.Profile.CLI.Reference)
	return args
}

func (o *Owner) ensureImages(ctx context.Context) error {
	for _, entry := range o.Profile.entries() {
		present, err := o.imagePresent(ctx, entry.Reference)
		if err != nil {
			return err
		}
		if !present {
			return ErrImageMissing
		}
	}
	return nil
}

func (o *Owner) ensureNetwork(ctx context.Context, networkName, siteID string) error {
	labels, exists, err := o.inspectNetwork(ctx, networkName)
	if err != nil {
		return err
	}
	if exists {
		if labels[labelResource] != resourceLabelValue || labels[labelSiteID] != siteID {
			return ErrForeignObject
		}
		return nil
	}
	_, err = o.runner().Run(ctx, "network", "create", "--internal", "--label", labelResource+"="+resourceLabelValue, "--label", labelSiteID+"="+siteID, networkName)
	if err != nil {
		return fmt.Errorf("create WordPress private site network: %w", err)
	}
	return nil
}

func (o *Owner) ensureVolume(ctx context.Context, name, siteID, kind string) error {
	labels, exists, err := o.inspectVolume(ctx, name)
	if err != nil {
		return err
	}
	if !exists {
		if _, err := o.runner().Run(ctx, "volume", "create", "--label", labelResource+"="+resourceLabelValue, "--label", labelObjectKind+"="+kind, "--label", labelSiteID+"="+siteID, name); err != nil {
			return fmt.Errorf("create owned WordPress %s volume: %w", kind, err)
		}
		labels, exists, err = o.inspectVolume(ctx, name)
		if err != nil {
			return err
		}
	}
	if !exists || labels[labelResource] != resourceLabelValue || labels[labelObjectKind] != kind || labels[labelSiteID] != siteID {
		return ErrForeignObject
	}
	return nil
}
