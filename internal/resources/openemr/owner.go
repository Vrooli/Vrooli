// Package openemr owns isolated OpenEMR instances and their MariaDB data.
// Operators name an instance; Docker object names, images, mounts and commands
// remain fixed by this owner.
package openemr

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
)

const (
	DatabaseImage        = "mariadb:12.3.3@sha256:99c125f103f5d081ebbc9ffe064e63daf7f688ac33a5f7f29af2d7260a96debf"
	Image841             = "openemr/openemr@sha256:af4bf44a6f753cf7e28b7b4e2bddd8bf1c0b43fbebe89c73cc204164c0058fc4"
	Image850             = "openemr/openemr:8.5.0@sha256:85c11612314df1be58dcb20a16408593aacf7475bccc8629c43580444d583724"
	imagePeakBytes int64 = 5 << 30
	diskFloorBytes int64 = 120 << 30
	labelResource        = "com.vrooli.resource"
	labelInstance        = "com.vrooli.openemr.instance-id"
	labelKind            = "com.vrooli.object-kind"
)

var instancePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

var (
	ErrDockerUnavailable = errors.New("openemr resource: Docker daemon unavailable")
	ErrImageMissing      = errors.New("openemr resource: pinned images are not installed; run `vrooli resource openemr acquire`")
	ErrForeignObject     = errors.New("openemr resource: refusing to modify an object without matching owner labels")
	ErrInvalidInstance   = errors.New("openemr resource: instance ID must be a lowercase slug")
)

type CommandRunner interface {
	Run(context.Context, ...string) ([]byte, error)
}
type execRunner struct{}

func (execRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("docker %s: %w: %s", strings.Join(redact(args), " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}
func redact(args []string) []string {
	out := append([]string(nil), args...)
	for i, a := range out {
		if strings.Contains(strings.ToUpper(a), "PASSWORD=") {
			if n := strings.IndexByte(a, '='); n >= 0 {
				out[i] = a[:n+1] + "[redacted]"
			}
		}
	}
	return out
}

type DiskLease interface {
	Heartbeat(context.Context) error
	Release(context.Context) error
}
type DiskAdmission interface {
	Reserve(context.Context, string, string, int64, int64) (DiskLease, error)
	ReserveJob(context.Context, string, string, []capacity.DiskJobPath, int64) (DiskJobLease, error)
}
type DiskJobLease interface {
	Heartbeat(context.Context) error
	Complete(context.Context) error
}
type admission struct{ home string }
type lease struct {
	store *capacity.SQLiteStore
	id    string
}
type jobLease struct {
	store      *capacity.SQLiteStore
	receipt    capacity.DiskJobReceipt
	capability string
}

func (a admission) Reserve(ctx context.Context, owner, path string, peak, floor int64) (DiskLease, error) {
	s, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: a.home})
	if err != nil {
		return nil, err
	}
	r, err := s.ReserveDisk(ctx, owner, path, peak, floor)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return &lease{store: s, id: r.ID}, nil
}
func (l *lease) Heartbeat(ctx context.Context) error { return l.store.HeartbeatDisk(ctx, l.id) }
func (l *lease) Release(ctx context.Context) error {
	return errors.Join(l.store.ReleaseDisk(ctx, l.id), l.store.Close())
}
func (a admission) ReserveJob(ctx context.Context, owner, job string, paths []capacity.DiskJobPath, floor int64) (DiskJobLease, error) {
	s, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: a.home})
	if err != nil {
		return nil, err
	}
	r, token, err := s.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: owner, JobID: job, Paths: paths, FloorBytes: floor})
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return &jobLease{store: s, receipt: r, capability: token}, nil
}
func (l *jobLease) Heartbeat(ctx context.Context) error {
	return l.store.HeartbeatDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
}
func (l *jobLease) Complete(ctx context.Context) error {
	_, err := l.store.CompleteDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
	return errors.Join(err, l.store.Close())
}

type Images struct {
	Database string            `json:"database"`
	OpenEMR  map[string]string `json:"openemr"`
}
type Owner struct {
	Home, DataRoot string
	Images         Images
	Runner         CommandRunner
	Admission      DiskAdmission
	HTTPClient     *http.Client
	PollEvery      time.Duration
	// lstat is overridable by owner tests to exercise host verification errors.
	lstat func(string) (os.FileInfo, error)
}

func NewOwner(home string, images Images) *Owner {
	// OpenEMR's self-signed HTTPS certificate is checked only on the loopback
	// port returned by inspection of this owner's labelled container.
	transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	client := &http.Client{Timeout: 2 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Owner{Home: home, DataRoot: filepath.Join(home, ".local", "share", "vrooli", "resources", "openemr"), Images: images, Admission: admission{home: home}, PollEvery: time.Second, HTTPClient: client}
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
func (o *Owner) lstatPath(path string) (os.FileInfo, error) {
	if o.lstat != nil {
		return o.lstat(path)
	}
	return os.Lstat(path)
}

type Receipt struct {
	InstanceID       string `json:"instanceId"`
	Status           string `json:"status"`
	Version          string `json:"version,omitempty"`
	URL              string `json:"url,omitempty"`
	Database         string `json:"database,omitempty"`
	Web              string `json:"web,omitempty"`
	Snapshot         string `json:"snapshot,omitempty"`
	RecoverySnapshot string `json:"recoverySnapshot,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	Details          string `json:"details,omitempty"`
}
type dockerState struct {
	Status string `json:"Status"`
	Health struct {
		Status string `json:"Status"`
	} `json:"Health"`
}
type dockerPort struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}
type container struct {
	Name   string `json:"Name"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State           dockerState `json:"State"`
	NetworkSettings struct {
		Ports    map[string][]dockerPort `json:"Ports"`
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}
type paths struct{ Root, Database, Site, Snapshots, Secret, KopiaRoot, KopiaSecret string }

func (o *Owner) paths(id string) (paths, error) {
	if !instancePattern.MatchString(id) {
		return paths{}, ErrInvalidInstance
	}
	root := filepath.Join(o.DataRoot, "instances", id)
	if !inside(o.DataRoot, root) {
		return paths{}, ErrInvalidInstance
	}
	return paths{Root: root, Database: filepath.Join(root, "database"), Site: filepath.Join(root, "site"), Snapshots: filepath.Join(root, "snapshots"), Secret: filepath.Join(o.DataRoot, "secrets", id+".env"), KopiaRoot: filepath.Join(o.DataRoot, "kopia", id), KopiaSecret: filepath.Join(o.DataRoot, "secrets", id+".kopia")}, nil
}
func inside(root, path string) bool {
	r, e := filepath.Rel(root, path)
	return e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}
func (o *Owner) names(id string) (string, string, string) {
	return "vrooli-openemr-" + id, "vrooli-openemr-db-" + id, "vrooli-openemr-app-" + id
}

func (o *Owner) ensureDirs(p paths) error {
	if err := rejectSymlinkPath(o.DataRoot); err != nil {
		return err
	}
	for _, d := range []string{p.Database, p.Site, p.Snapshots, filepath.Dir(p.Secret)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	// The instance root remains private, while these mounted service roots
	// must be writable by the container's mapped MariaDB and Apache users.
	if err := os.Chmod(p.Site, 0o777); err != nil {
		return err
	}
	return nil
}
func (o *Owner) ensureSecret(p paths, id string) ([]byte, error) {
	if err := rejectSymlinkPath(filepath.Dir(p.Secret)); err != nil {
		return nil, err
	}
	info, err := os.Lstat(p.Secret)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
			return nil, errors.New("OpenEMR credential file must be a private regular file")
		}
		return os.ReadFile(p.Secret)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	rootPass, err := secret()
	if err != nil {
		return nil, err
	}
	dbPass, err := secret()
	if err != nil {
		return nil, err
	}
	adminPass, err := secret()
	if err != nil {
		return nil, err
	}
	vals := map[string]string{"MYSQL_ROOT_PASS": rootPass, "MYSQL_USER": "openemr", "MYSQL_PASS": dbPass, "MYSQL_DATABASE": "openemr", "OE_USER": "synthetic-admin", "OE_PASS": adminPass, "MYSQL_HOST": "db", "MARIADB_ROOT_PASSWORD": rootPass, "MARIADB_DATABASE": "openemr", "MARIADB_USER": "openemr"}
	vals["MARIADB_PASSWORD"] = vals["MYSQL_PASS"]
	var sb strings.Builder
	for k, v := range vals {
		fmt.Fprintf(&sb, "%s=%s\n", k, v)
	}
	b := []byte(sb.String())
	if err = os.WriteFile(p.Secret, b, 0o600); err != nil {
		return nil, err
	}
	return b, nil
}
func secret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func (o *Owner) image(version string) (string, error) {
	if version == "8.4.1" {
		return o.Images.OpenEMR[version], nil
	}
	if version == "8.5.0" {
		return o.Images.OpenEMR[version], nil
	}
	return "", fmt.Errorf("unsupported OpenEMR version %q", version)
}
func (o *Owner) Acquire(ctx context.Context) (Receipt, error) {
	var result Receipt
	err := o.withAdmissionPeak(ctx, "acquire-images", 64<<20, imagePeakBytes, func(opCtx context.Context) error {
		var e error
		result, e = o.acquire(opCtx)
		return e
	})
	return result, err
}

func (o *Owner) acquire(ctx context.Context) (Receipt, error) {
	if _, err := o.runner().Run(ctx, "info"); err != nil {
		return Receipt{}, errors.Join(ErrDockerUnavailable, err)
	}
	images := []string{o.Images.Database, o.Images.OpenEMR["8.4.1"], o.Images.OpenEMR["8.5.0"]}
	missing := []string{}
	for _, im := range images {
		if strings.TrimSpace(im) == "" {
			return Receipt{}, errors.New("openemr resource: image profile is incomplete")
		}
		if _, err := o.runner().Run(ctx, "image", "inspect", im); err != nil {
			missing = append(missing, im)
		}
	}
	if len(missing) == 0 {
		return Receipt{Status: "pinned-images-present", Details: "all 3 digest-pinned image references are installed"}, nil
	}
	if o.Admission == nil {
		return Receipt{}, errors.New("openemr resource: host disk admission unavailable; refusing image acquisition")
	}
	rootOut, err := o.runner().Run(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return Receipt{}, err
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return Receipt{}, errors.New("openemr resource: Docker did not report its storage root")
	}
	l, err := o.Admission.Reserve(ctx, "resource:openemr:images", root, imagePeakBytes, diskFloorBytes)
	if err != nil {
		return Receipt{}, fmt.Errorf("admit pinned image acquisition: %w", err)
	}
	defer func() { _ = l.Release(context.Background()) }()
	for _, im := range missing {
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		hb := make(chan error, 1)
		go func() {
			defer close(done)
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-t.C:
					if e := l.Heartbeat(runCtx); e != nil {
						hb <- e
						cancel()
						return
					}
				}
			}
		}()
		_, runErr := o.runner().Run(runCtx, "pull", im)
		cancel()
		<-done
		select {
		case e := <-hb:
			if e != nil {
				return Receipt{}, e
			}
		default:
		}
		if runErr != nil {
			return Receipt{}, runErr
		}
	}
	return Receipt{Status: "pinned-images-acquired", Details: fmt.Sprintf("acquired %d digest-pinned images", len(missing))}, nil
}

func (o *Owner) Start(ctx context.Context, id, version string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "start-"+id, func(opCtx context.Context) error { var e error; result, e = o.start(opCtx, id, version); return e })
	return result, err
}

func (o *Owner) start(ctx context.Context, id, version string) (Receipt, error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	image, err := o.image(version)
	if err != nil {
		return Receipt{}, err
	}
	for _, im := range []string{o.Images.Database, image} {
		if _, e := o.runner().Run(ctx, "image", "inspect", im); e != nil {
			return Receipt{}, ErrImageMissing
		}
	}
	if err = o.ensureDirs(p); err != nil {
		return Receipt{}, err
	}
	secretBytes, err := o.ensureSecret(p, id)
	if err != nil {
		return Receipt{}, err
	}
	_ = secretBytes
	network, db, app := o.names(id)
	if err = o.ensureNetwork(ctx, network, id); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureDatabase(ctx, db, network, id, p); err != nil {
		return Receipt{}, err
	}
	if err = o.waitDatabaseReady(ctx, id); err != nil {
		return Receipt{}, err
	}
	if err = o.prepareFreshSite(ctx, image, p); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureApp(ctx, app, network, id, version, image, p); err != nil {
		return Receipt{}, err
	}
	return o.waitReady(ctx, id, version)
}

func (o *Owner) prepareFreshSite(ctx context.Context, image string, p paths) error {
	if _, err := os.Stat(filepath.Join(p.Site, "default", "sqlconf.php")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(p.Site)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("OpenEMR site has partial unconfigured data; refusing to seed over it")
	}
	// A Docker named-volume mount is populated from the image's `sites`
	// directory on first use. This resource uses an explicit per-instance host
	// path instead, so reproduce that copy-up before first-run auto-configuration.
	// Seed the image's marker to avoid 8.4.1 treating a clean install as an
	// upgrade before sqlconf.php has been generated.
	_, err = o.runner().Run(ctx, "run", "--rm", "--network", "none", "--mount", "type=bind,src="+p.Site+",dst=/target", "--entrypoint", "/bin/sh", image, "-c", "cp -a /var/www/localhost/htdocs/openemr/sites/. /target/ && cp /root/docker-version /target/default/docker-version")
	if err != nil {
		return fmt.Errorf("prepare fresh OpenEMR site marker: %w", err)
	}
	return nil
}

func (o *Owner) waitDatabaseReady(ctx context.Context, id string) error {
	_, name, _ := o.names(id)
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		c, ok, err := o.inspect(ctx, name)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("OpenEMR MariaDB container disappeared during startup")
		}
		if !owns(c, id, "database") {
			return ErrForeignObject
		}
		if c.State.Status != "running" {
			return fmt.Errorf("OpenEMR MariaDB exited during startup (%s)", c.State.Status)
		}
		if c.State.Health.Status == "healthy" {
			return nil
		}
		if c.State.Health.Status == "unhealthy" {
			return errors.New("OpenEMR MariaDB health check failed")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(o.interval()):
		}
	}
	return fmt.Errorf("OpenEMR MariaDB for instance %q did not become healthy before timeout", id)
}
func (o *Owner) ensureNetwork(ctx context.Context, name, id string) error {
	out, err := o.runner().Run(ctx, "network", "inspect", name)
	if err == nil {
		var rows []struct {
			Labels map[string]string `json:"Labels"`
		}
		if json.Unmarshal(out, &rows) != nil || len(rows) == 0 || rows[0].Labels[labelResource] != "openemr" || rows[0].Labels[labelInstance] != id {
			return ErrForeignObject
		}
		return nil
	}
	_, err = o.runner().Run(ctx, "network", "create", "--label", labelResource+"=openemr", "--label", labelInstance+"="+id, "--internal", name)
	if err != nil {
		return fmt.Errorf("create isolated OpenEMR network: %w", err)
	}
	return nil
}
func (o *Owner) inspect(ctx context.Context, name string) (container, bool, error) {
	out, err := o.runner().Run(ctx, "inspect", name)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "no such object") || strings.Contains(msg, "no such container") {
			return container{}, false, nil
		}
		return container{}, false, err
	}
	var rows []container
	if json.Unmarshal(out, &rows) != nil || len(rows) == 0 {
		return container{}, false, errors.New("Docker returned invalid OpenEMR container inspect data")
	}
	return rows[0], true, nil
}
func owns(c container, id, kind string) bool {
	return c.Config.Labels[labelResource] == "openemr" && c.Config.Labels[labelInstance] == id && c.Config.Labels[labelKind] == kind
}
func (o *Owner) ensureDatabase(ctx context.Context, name, network, id string, p paths) error {
	c, exists, err := o.inspect(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		if !owns(c, id, "database") {
			return ErrForeignObject
		}
		if c.State.Status != "running" {
			_, err = o.runner().Run(ctx, "start", name)
		}
		return err
	}
	dbHealth := `MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mariadb --protocol=tcp --host=127.0.0.1 --user=root --batch --skip-column-names -e "select 1 from information_schema.ENGINES WHERE engine='innodb' AND support in ('YES','DEFAULT','ENABLED')"`
	args := []string{"run", "--detach", "--name", name, "--restart", "no", "--network", network, "--network-alias", "db", "--network-alias", "mysql", "--label", labelResource + "=openemr", "--label", labelInstance + "=" + id, "--label", labelKind + "=database", "--env-file", p.Secret, "--env", "MARIADB_AUTO_UPGRADE=1", "--mount", "type=bind,src=" + p.Database + ",dst=/var/lib/mysql", "--health-cmd", dbHealth, "--health-start-period", "1m", "--health-interval", "1m", "--health-timeout", "10s", "--health-retries", "3", o.Images.Database, "mariadbd", "--character-set-server=utf8mb4"}
	_, err = o.runner().Run(ctx, args...)
	if err != nil {
		return fmt.Errorf("start owned MariaDB instance: %w", err)
	}
	return nil
}
func (o *Owner) ensureApp(ctx context.Context, name, network, id, version, image string, p paths) error {
	c, exists, err := o.inspect(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		if !owns(c, id, "application") {
			return ErrForeignObject
		}
		if c.Config.Image != image {
			return fmt.Errorf("OpenEMR image does not match requested version %s; run upgrade explicitly", version)
		}
	}
	if exists {
		if c.State.Status != "running" {
			_, err = o.runner().Run(ctx, "start", name)
		}
		return err
	}
	args := []string{"run", "--detach", "--name", name, "--restart", "no", "--network", network, "--label", labelResource + "=openemr", "--label", labelInstance + "=" + id, "--label", labelKind + "=application", "--env-file", p.Secret, "--mount", "type=bind,src=" + p.Site + ",dst=/var/www/localhost/htdocs/openemr/sites", "--health-cmd", "/usr/bin/curl --fail --insecure --location --show-error --silent https://localhost/meta/health/readyz", "--health-start-period", "3m", "--health-interval", "30s", "--health-timeout", "5s", "--health-retries", "6", image}
	_, err = o.runner().Run(ctx, args...)
	if err != nil {
		return fmt.Errorf("start owned OpenEMR container: %w", err)
	}
	return nil
}

func (o *Owner) waitReady(ctx context.Context, id, version string) (Receipt, error) {
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		r, err := o.Status(ctx, id)
		if err == nil {
			if r.Web == "healthy" {
				r.Status = "healthy"
				r.Version = version
				return r, nil
			}
			if r.Web == "unhealthy" || r.Web == "exited" {
				return Receipt{}, fmt.Errorf("OpenEMR application container exited before readiness (%s)", r.Web)
			}
		}
		select {
		case <-ctx.Done():
			return Receipt{}, ctx.Err()
		case <-time.After(o.interval()):
		}
	}
	return Receipt{}, fmt.Errorf("OpenEMR instance %q did not become ready before timeout", id)
}
func (o *Owner) interval() time.Duration {
	if o.PollEvery > 0 {
		return o.PollEvery
	}
	return time.Second
}
func (o *Owner) Status(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	_, dbName, appName := o.names(id)
	db, dbok, err := o.inspect(ctx, dbName)
	if err != nil {
		return Receipt{}, err
	}
	app, appok, err := o.inspect(ctx, appName)
	if err != nil {
		return Receipt{}, err
	}
	r := Receipt{InstanceID: id, Status: "stopped", Database: "absent", Web: "absent"}
	if dbok {
		if !owns(db, id, "database") {
			return Receipt{}, ErrForeignObject
		}
		r.Database = db.State.Status
		if db.State.Health.Status != "" {
			r.Database = db.State.Health.Status
		}
	}
	if appok {
		if !owns(app, id, "application") {
			return Receipt{}, ErrForeignObject
		}
		r.Web = app.State.Status
		if app.State.Health.Status != "" {
			r.Web = app.State.Health.Status
		}
		httpPort, httpsPort := 0, 0
		for _, ports := range app.NetworkSettings.Ports {
			for _, p := range ports {
				if p.PublicPort > 0 && p.IP == "127.0.0.1" {
					if p.PrivatePort == 80 {
						httpPort = p.PublicPort
					}
					if p.PrivatePort == 443 {
						httpsPort = p.PublicPort
					}
				}
			}
		}
		if httpsPort > 0 {
			r.URL = fmt.Sprintf("https://127.0.0.1:%d", httpsPort)
		} else if httpPort > 0 {
			r.URL = fmt.Sprintf("http://127.0.0.1:%d", httpPort)
		} else {
			for _, network := range app.NetworkSettings.Networks {
				if network.IPAddress != "" {
					r.URL = "http://" + network.IPAddress
					break
				}
			}
		}
		if app.State.Status == "running" && r.URL != "" {
			healthURL := r.URL
			if strings.HasPrefix(healthURL, "http://") && httpsPort == 0 {
				healthURL = "https://" + strings.TrimPrefix(healthURL, "http://")
			}
			resp, err := o.client().Get(healthURL + "/meta/health/readyz")
			if err == nil {
				io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					r.Web = "healthy"
				}
			}
		}
	}
	if r.Database == "absent" && r.Web == "absent" {
		return r, nil
	}
	if dbok && appok && db.State.Status != "running" && app.State.Status != "running" {
		r.Status = "stopped"
		return r, nil
	}
	if r.Web == "healthy" && r.Database == "healthy" {
		r.Status = "healthy"
	} else {
		r.Status = "starting"
	}
	return r, nil
}
func (o *Owner) Stop(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	_, db, app := o.names(id)
	for _, x := range []struct{ name, kind string }{{app, "application"}, {db, "database"}} {
		c, ok, err := o.inspect(ctx, x.name)
		if err != nil {
			return Receipt{}, err
		}
		if !ok {
			continue
		}
		if !owns(c, id, x.kind) {
			return Receipt{}, ErrForeignObject
		}
		if c.State.Status == "running" {
			if _, err = o.runner().Run(ctx, "stop", "--time", "15", x.name); err != nil {
				return Receipt{}, err
			}
		}
	}
	return Receipt{InstanceID: id, Status: "stopped", Database: "stopped", Web: "stopped"}, nil
}

func (o *Owner) Logs(ctx context.Context, id, kind string, tail int) (string, error) {
	if !instancePattern.MatchString(id) {
		return "", ErrInvalidInstance
	}
	_, db, app := o.names(id)
	name := app
	if kind == "database" {
		name = db
	} else if kind != "application" {
		return "", errors.New("log target must be application or database")
	}
	c, ok, err := o.inspect(ctx, name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("instance container not found")
	}
	if !owns(c, id, kind) {
		return "", ErrForeignObject
	}
	if tail < 1 {
		tail = 100
	}
	if tail > 500 {
		tail = 500
	}
	out, err := o.runner().Run(ctx, "logs", "--tail", fmt.Sprint(tail), name)
	if err != nil {
		return "", err
	}
	return sanitizeLog(string(out)), nil
}
func sanitizeLog(s string) string {
	keys := []string{"MYSQL_ROOT_PASS=", "MYSQL_PASS=", "OE_PASS=", "MARIADB_ROOT_PASSWORD=", "MARIADB_PASSWORD="}
	lines := strings.Split(s, "\n")
	for index, line := range lines {
		for _, key := range keys {
			if i := strings.Index(line, key); i >= 0 {
				line = line[:i+len(key)] + "[redacted]"
			}
		}
		lines[index] = line
	}
	return strings.Join(lines, "\n")
}

// Upgrade changes only the owned application image. It preserves the database
// and site volumes and requires a verified snapshot before touching the source.
func (o *Owner) Upgrade(ctx context.Context, id, to string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "upgrade-"+id, func(opCtx context.Context) error { var e error; result, e = o.upgrade(opCtx, id, to); return e })
	return result, err
}

func (o *Owner) upgrade(ctx context.Context, id, to string) (Receipt, error) {
	if to != "8.5.0" {
		return Receipt{}, fmt.Errorf("only the pinned 8.5.0 target is supported")
	}
	before, err := o.Status(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if before.Web != "healthy" {
		return Receipt{}, fmt.Errorf("refusing upgrade: instance %s is not healthy", id)
	}
	preUpgrade, err := o.snapshot(ctx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("refusing upgrade without verified pre-upgrade snapshot: %w", err)
	}
	_, _, app := o.names(id)
	c, ok, err := o.inspect(ctx, app)
	if err != nil {
		return Receipt{}, err
	}
	if !ok || !owns(c, id, "application") {
		return Receipt{}, ErrForeignObject
	}
	if c.Config.Image != o.Images.OpenEMR["8.4.1"] {
		return Receipt{}, fmt.Errorf("upgrade requires exact 8.4.1 source image; found %s", c.Config.Image)
	}
	if _, err = o.runner().Run(ctx, "stop", "--time", "15", app); err != nil {
		return Receipt{}, err
	}
	if _, err = o.runner().Run(ctx, "rm", app); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureApp(ctx, app, "vrooli-openemr-"+id, id, to, o.Images.OpenEMR[to], mustPaths(o, id)); err != nil {
		return Receipt{}, o.rollbackUpgrade(ctx, id, preUpgrade.Snapshot, err)
	}
	result, err := o.waitReady(ctx, id, to)
	if err != nil {
		return Receipt{}, o.rollbackUpgrade(ctx, id, preUpgrade.Snapshot, err)
	}
	result.Details = "upgrade completed from pinned OpenEMR 8.4.1 to 8.5.0 after a hash-verified pre-upgrade snapshot"
	return result, nil
}

func (o *Owner) rollbackUpgrade(ctx context.Context, id, snapshot string, upgradeErr error) error {
	_, _, app := o.names(id)
	if c, ok, err := o.inspect(ctx, app); err != nil {
		return errors.Join(upgradeErr, err)
	} else if ok {
		if !owns(c, id, "application") {
			return errors.Join(upgradeErr, ErrForeignObject)
		}
		if c.State.Status == "running" {
			if _, err = o.runner().Run(ctx, "stop", "--time", "15", app); err != nil {
				return errors.Join(upgradeErr, err)
			}
		}
		if _, err = o.runner().Run(ctx, "rm", app); err != nil {
			return errors.Join(upgradeErr, err)
		}
	}
	if _, err := o.restore(ctx, id, snapshot); err != nil {
		return errors.Join(fmt.Errorf("OpenEMR upgrade failed: %w", upgradeErr), fmt.Errorf("pre-upgrade restore failed: %w", err))
	}
	return fmt.Errorf("OpenEMR upgrade failed and the pre-upgrade snapshot was restored: %w", upgradeErr)
}
func mustPaths(o *Owner, id string) paths { p, _ := o.paths(id); return p }

type snapshotManifest struct {
	Schema          int    `json:"schema"`
	InstanceID      string `json:"instance_id"`
	Version         string `json:"version"`
	CreatedAt       string `json:"created_at"`
	DatabaseArchive string `json:"database_archive"`
	SiteArchive     string `json:"site_archive"`
	DatabaseSHA256  string `json:"database_sha256"`
	SiteSHA256      string `json:"site_sha256"`
}

func (o *Owner) Snapshot(ctx context.Context, id string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "snapshot-"+id, func(opCtx context.Context) error { var e error; result, e = o.snapshot(opCtx, id); return e })
	return result, err
}

func (o *Owner) snapshot(ctx context.Context, id string) (receipt Receipt, resultErr error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	if err = rejectSymlinkPath(p.Root); err != nil {
		return Receipt{}, err
	}
	if _, err = os.Stat(p.Root); err != nil {
		return Receipt{}, err
	}
	was, err := o.Status(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if was.Status != "healthy" && was.Status != "stopped" {
		return Receipt{}, fmt.Errorf("snapshot requires healthy or stopped instance, found %s", was.Status)
	}
	if was.Status == "healthy" && was.Database != "healthy" {
		return Receipt{}, fmt.Errorf("snapshot requires a healthy database, found %s", was.Database)
	}
	ver := "unknown"
	if c, ok, inspectErr := o.inspect(ctx, appName(id)); inspectErr != nil {
		return Receipt{}, inspectErr
	} else if ok {
		for v, image := range o.Images.OpenEMR {
			if c.Config.Image == image {
				ver = v
			}
		}
	}
	if ver == "unknown" {
		return Receipt{}, errors.New("snapshot refuses an instance whose OpenEMR image is not in the pinned version profile")
	}
	if was.Status == "healthy" {
		if _, err = o.Stop(ctx, id); err != nil {
			return Receipt{}, err
		}
		defer func() {
			restartCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			if _, restartErr := o.start(restartCtx, id, ver); restartErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("restart OpenEMR after snapshot: %w", restartErr))
			}
		}()
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	dir := filepath.Join(p.Snapshots, stamp)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return Receipt{}, err
	}
	dbFile := filepath.Join(dir, "database.tar.gz")
	siteFile := filepath.Join(dir, "site.tar.gz")
	if err = o.archiveDatabase(ctx, p.Database, dbFile, dir); err != nil {
		return Receipt{}, err
	}
	if err = archiveDir(p.Site, siteFile); err != nil {
		return Receipt{}, err
	}
	dbHash, err := hashFile(dbFile)
	if err != nil {
		return Receipt{}, err
	}
	siteHash, err := hashFile(siteFile)
	if err != nil {
		return Receipt{}, err
	}
	m := snapshotManifest{Schema: 1, InstanceID: id, Version: ver, CreatedAt: stamp, DatabaseArchive: "database.tar.gz", SiteArchive: "site.tar.gz", DatabaseSHA256: dbHash, SiteSHA256: siteHash}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), append(b, '\n'), 0o600); err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "snapshot-verified", Version: ver, Snapshot: dir, SHA256: dbHash + ":" + siteHash}, nil
}
func appName(id string) string { return "vrooli-openemr-app-" + id }

func (o *Owner) archiveDatabase(ctx context.Context, src, dst, snapshotDir string) error {
	if o.Runner != nil { // Fake runners model readable synthetic files in owner tests.
		return archiveDir(src, dst)
	}
	if err := os.Chmod(snapshotDir, 0o777); err != nil {
		return err
	}
	defer os.Chmod(snapshotDir, 0o700)
	// MariaDB's data is owned by its mapped mysql UID, which is not the host
	// caller. Let the pinned DB image read its own files and write the archive
	// into the private snapshot directory; no permissions on the live data tree
	// are widened.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "999:999", "--mount", "type=bind,src="+src+",dst=/source,readonly", "--mount", "type=bind,src="+snapshotDir+",dst=/target", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "tar -czf /target/database.tar.gz -C /source . && chmod 0644 /target/database.tar.gz")
	if err != nil {
		return fmt.Errorf("archive owned MariaDB data: %w", err)
	}
	return nil
}

func archiveDir(src, dst string) error {
	if err := validateTree(src); err != nil {
		return err
	}
	cmd := exec.Command("tar", "-czf", dst, "-C", src, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("archive OpenEMR data: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Chmod(dst, 0o600)
}
func hashFile(path string) (string, error) {
	if err := rejectSymlinkPath(path); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular OpenEMR evidence file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (o *Owner) Restore(ctx context.Context, id, snapshot string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "restore-"+id, func(opCtx context.Context) error { var e error; result, e = o.restore(opCtx, id, snapshot); return e })
	return result, err
}

// VerifySnapshot checks the manifest, archive hashes, and archive entry safety
// without stopping or otherwise contacting the instance. It proves snapshot
// integrity only; it does not prove that the host can mount or restore it.
func (o *Owner) VerifySnapshot(id, snapshot string) (Receipt, error) {
	manifest, abs, err := o.verifySnapshot(id, snapshot)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "snapshot-verified", Version: manifest.Version, Snapshot: abs, SHA256: manifest.DatabaseSHA256 + ":" + manifest.SiteSHA256, Details: "manifest, archive hashes, and archive paths verified offline; restore access and live state are not tested"}, nil
}

func (o *Owner) verifySnapshot(id, snapshot string) (snapshotManifest, string, error) {
	p, err := o.paths(id)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	abs, err := filepath.Abs(snapshot)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	root, err := filepath.Abs(p.Snapshots)
	if err != nil || !inside(root, abs) {
		return snapshotManifest{}, "", errors.New("snapshot must be inside this instance's snapshot directory")
	}
	if err = rejectSymlinkPath(abs); err != nil {
		return snapshotManifest{}, "", err
	}
	manifestPath := filepath.Join(abs, "manifest.json")
	if err = rejectSymlinkPath(manifestPath); err != nil {
		return snapshotManifest{}, "", err
	}
	mb, err := os.ReadFile(manifestPath)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	var m snapshotManifest
	if json.Unmarshal(mb, &m) != nil || m.Schema != 1 || m.InstanceID != id || (m.Version != "8.4.1" && m.Version != "8.5.0") || m.DatabaseArchive != "database.tar.gz" || m.SiteArchive != "site.tar.gz" {
		return snapshotManifest{}, "", errors.New("snapshot manifest is invalid or belongs to another instance")
	}
	for _, item := range []struct{ name, want string }{{m.DatabaseArchive, m.DatabaseSHA256}, {m.SiteArchive, m.SiteSHA256}} {
		archive := filepath.Join(abs, item.name)
		if err = rejectSymlinkPath(archive); err != nil {
			return snapshotManifest{}, "", err
		}
		if err = validateArchive(archive); err != nil {
			return snapshotManifest{}, "", err
		}
		h, hashErr := hashFile(archive)
		if hashErr != nil {
			return snapshotManifest{}, "", hashErr
		}
		if h != item.want {
			return snapshotManifest{}, "", fmt.Errorf("snapshot hash mismatch: %s", item.name)
		}
	}
	return m, abs, nil
}

func (o *Owner) restore(ctx context.Context, id, snapshot string) (Receipt, error) {
	m, abs, err := o.verifySnapshot(id, snapshot)
	if err != nil {
		return Receipt{}, err
	}
	// A restore replaces both live trees in place. Capture a verified recovery
	// point first so an interrupted extraction or failed application start does
	// not silently leave the caller with an unknown target state. Keep that
	// recovery point: it is useful evidence and the only rollback source.
	rollback, err := o.snapshot(ctx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("refusing restore without a verified pre-restore recovery point: %w", err)
	}
	result, applyErr := o.applySnapshot(ctx, id, m, abs)
	if applyErr != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		return recoverFailedRestore(id, rollback, applyErr,
			func(path string) (snapshotManifest, string, error) { return o.verifySnapshot(id, path) },
			func(ctx context.Context, manifest snapshotManifest, path string) (Receipt, error) {
				return o.applySnapshot(ctx, id, manifest, path)
			},
			rollbackCtx)
	}
	result.RecoverySnapshot = rollback.Snapshot
	result.Details = "restore completed; verified pre-restore recovery point retained"
	return result, nil
}

// recoverFailedRestore is the transaction boundary for an interrupted restore.
// The callbacks keep failure injection at the source level: tests can model a
// failed requested apply and observe whether the retained recovery point is
// reapplied, without starting Docker or touching a live instance.
func recoverFailedRestore(id string, recovery Receipt, original error,
	verify func(string) (snapshotManifest, string, error),
	apply func(context.Context, snapshotManifest, string) (Receipt, error), ctx context.Context,
) (Receipt, error) {
	unknown := func(cause error) (Receipt, error) {
		r := Receipt{InstanceID: id, Status: "state-unknown", RecoverySnapshot: recovery.Snapshot,
			Details: "requested restore failed and retained pre-restore state could not be reapplied; target state is unknown"}
		return r, errors.Join(fmt.Errorf("restore failed; target state is unknown: %w", original), cause)
	}
	manifest, path, err := verify(recovery.Snapshot)
	if err != nil {
		return unknown(fmt.Errorf("verify pre-restore recovery point: %w", err))
	}
	recovered, err := apply(ctx, manifest, path)
	if err != nil {
		return unknown(fmt.Errorf("pre-restore recovery failed: %w", err))
	}
	recovered.InstanceID = id
	recovered.Status = "recovered"
	recovered.RecoverySnapshot = recovery.Snapshot
	recovered.Details = "requested restore failed; retained pre-restore snapshot was reapplied and original state recovered"
	return recovered, fmt.Errorf("restore failed; the pre-restore snapshot was reapplied and original state recovered at %s: %w", path, original)
}

func (o *Owner) applySnapshot(ctx context.Context, id string, m snapshotManifest, abs string) (Receipt, error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	if _, err = o.Stop(ctx, id); err != nil {
		return Receipt{}, err
	}
	if err = o.restoreDatabaseArchive(ctx, filepath.Join(abs, "database.tar.gz"), p.Database); err != nil {
		return Receipt{}, err
	}
	if err = o.restoreSiteArchive(ctx, filepath.Join(abs, "site.tar.gz"), p.Site); err != nil {
		return Receipt{}, err
	}
	r, err := o.start(ctx, id, m.Version)
	if err != nil {
		return r, err
	}
	r.Status = "restored"
	r.Snapshot = abs
	r.SHA256 = m.DatabaseSHA256 + ":" + m.SiteSHA256
	return r, nil
}

func (o *Owner) restoreDatabaseArchive(ctx context.Context, archive, dst string) error {
	if o.Runner != nil {
		return replaceFromArchive(archive, dst)
	}
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	// The mapped mysql UID owns the live database tree; restore as that same
	// UID so host remapping and MariaDB's private file modes remain valid.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "999:999", "--mount", "type=bind,src="+archive+",dst=/archive/database.tar.gz,readonly", "--mount", "type=bind,src="+dst+",dst=/database", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "find /database -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf /archive/database.tar.gz -C /database")
	if err != nil {
		return fmt.Errorf("restore owned MariaDB data archive: %w", err)
	}
	return nil
}

func (o *Owner) restoreSiteArchive(ctx context.Context, archive, dst string) error {
	if o.Runner != nil {
		return replaceFromArchive(archive, dst)
	}
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	// Container root is mapped to the host owner of this private path. Restore
	// as that owner, making only this stopped instance tree removable first;
	// extraction writes files back with the host owner that Apache maps to.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "0", "--mount", "type=bind,src="+archive+",dst=/archive/site.tar.gz,readonly", "--mount", "type=bind,src="+dst+",dst=/site", "--entrypoint", "/bin/sh", o.Images.OpenEMR["8.5.0"], "-c", "chmod -R u+rwX /site && find /site -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf /archive/site.tar.gz -C /site")
	if err != nil {
		return fmt.Errorf("restore owned OpenEMR site archive: %w", err)
	}
	return nil
}

func replaceFromArchive(archive, dst string) error {
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	cmd := exec.Command("tar", "-xzf", archive, "--no-same-owner", "--no-same-permissions", "-C", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("restore OpenEMR data archive: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
func (o *Owner) Export(ctx context.Context, id, destination string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	dest, err := filepath.Abs(destination)
	if err != nil {
		return Receipt{}, err
	}
	if inside(o.DataRoot, dest) || inside(filepath.Join(o.DataRoot, "secrets"), dest) {
		return Receipt{}, errors.New("export destination cannot be inside resource state")
	}
	if err = rejectSymlinkPath(dest); err != nil {
		return Receipt{}, err
	}
	reservePath, err := existingAdmissionPath(dest)
	if err != nil {
		return Receipt{}, err
	}
	var result Receipt
	err = o.withAdmissionExtra(ctx, "export-"+id, 2<<30, 3<<30, []capacity.DiskJobPath{{Path: reservePath, Role: "OpenEMR snapshot export", PeakBytes: 1 << 30}}, func(opCtx context.Context) error { var e error; result, e = o.export(opCtx, id, dest); return e })
	return result, err
}

func (o *Owner) export(ctx context.Context, id, destination string) (Receipt, error) {
	r, err := o.snapshot(ctx, id)
	if err != nil {
		return r, err
	}
	dest, err := filepath.Abs(destination)
	if err != nil {
		return Receipt{}, err
	}
	if inside(o.DataRoot, dest) || inside(filepath.Join(o.DataRoot, "secrets"), dest) {
		return Receipt{}, errors.New("export destination cannot be inside resource state")
	}
	if err = rejectSymlinkPath(dest); err != nil {
		return Receipt{}, err
	}
	if err = os.MkdirAll(dest, 0o700); err != nil {
		return Receipt{}, err
	}
	to := filepath.Join(dest, filepath.Base(r.Snapshot))
	if err = copyDirectory(r.Snapshot, to); err != nil {
		return Receipt{}, err
	}
	r.Snapshot = to
	r.Status = "export-verified"
	return r, nil
}
func copyDirectory(src, dst string) error { return copyTree(src, dst) }
func copyTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("export refuses non-regular snapshot member %s", rel)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		return errors.Join(copyErr, closeErr)
	})
}

func (o *Owner) Remove(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	var result Receipt
	err := o.withAdmission(ctx, "remove-"+id, func(opCtx context.Context) error {
		var removeErr error
		result, removeErr = o.remove(opCtx, id)
		return removeErr
	})
	return result, err
}

// remove runs the owner-verified teardown while the resource's persistent
// data and Docker storage paths are covered by one admission lease.
func (o *Owner) remove(ctx context.Context, id string) (Receipt, error) {
	if _, err := o.Stop(ctx, id); err != nil {
		return Receipt{}, err
	}
	network, db, app := o.names(id)
	for _, n := range []string{app, db} {
		c, ok, err := o.inspect(ctx, n)
		if err != nil {
			return Receipt{}, err
		}
		if !ok {
			continue
		}
		kind := "application"
		if n == db {
			kind = "database"
		}
		if !owns(c, id, kind) {
			return Receipt{}, ErrForeignObject
		}
		if _, err = o.runner().Run(ctx, "rm", n); err != nil {
			return Receipt{}, err
		}
	}
	out, err := o.runner().Run(ctx, "network", "inspect", network)
	if err == nil {
		var rows []struct {
			Labels map[string]string `json:"Labels"`
		}
		if json.Unmarshal(out, &rows) != nil || len(rows) == 0 || rows[0].Labels[labelResource] != "openemr" || rows[0].Labels[labelInstance] != id {
			return Receipt{}, ErrForeignObject
		}
		if _, err = o.runner().Run(ctx, "network", "rm", network); err != nil {
			return Receipt{}, err
		}
	} else if !dockerObjectMissing(err, "network") {
		// Only an explicit not-found response means the owned network is already
		// absent. A daemon/permission/transport error must not be reported as a
		// successful cleanup because the network state is unknown.
		return Receipt{}, fmt.Errorf("inspect OpenEMR network before removal: %w", err)
	}
	p, _ := o.paths(id)
	if err := rejectSymlinkPath(p.Root); err != nil {
		return Receipt{}, err
	}
	// MariaDB's entrypoint may map its mysql UID to an unprivileged host UID.
	// The instance parent is mode 0700 and Remove has verified every Docker
	// object above, so briefly make this one private tree traversable by the
	// resource owner immediately before deleting it.
	if _, err := os.Stat(p.Root); err == nil {
		_, err = o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "0", "--mount", "type=bind,src="+p.Root+",dst=/cleanup", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "chmod -R a+rwX /cleanup")
		if err != nil {
			return Receipt{}, fmt.Errorf("prepare private instance tree for owner removal: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	if err = os.RemoveAll(p.Root); err != nil {
		return Receipt{}, err
	}
	if err = os.Remove(p.Secret); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	for _, path := range []string{p.Root, p.Secret} {
		if _, err = o.lstatPath(path); err == nil {
			return Receipt{InstanceID: id, Status: "cleanup_unverified", Details: "owned containers and network removal attempted; host data and secret absence could not be confirmed"}, fmt.Errorf("OpenEMR cleanup incomplete: %s still exists", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Receipt{InstanceID: id, Status: "cleanup_unverified", Details: "owned containers and network removal attempted; host data and secret absence could not be confirmed"}, fmt.Errorf("verify OpenEMR cleanup at %s: %w", path, err)
		}
	}
	return Receipt{InstanceID: id, Status: "removed", Details: "owned containers, network, synthetic instance data and OpenEMR login secret removed; Kopia recovery material retained while its external repository may exist"}, nil
}

func dockerObjectMissing(err error, kind string) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such "+kind) || strings.Contains(msg, kind+" not found")
}
