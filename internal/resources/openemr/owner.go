// Package openemr owns isolated OpenEMR instances and their MariaDB data.
// Operators name an instance; Docker object names, images, mounts and commands
// remain fixed by this owner.
package openemr

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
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

// DiskAdmission reserves one disk job across the paths an operation writes.
// The capacity ledger holds it to the host disk floor.
type DiskAdmission interface {
	ReserveJob(context.Context, string, string, []capacity.DiskJobPath) (DiskJobLease, error)
}
type DiskJobLease interface {
	Heartbeat(context.Context) error
	Complete(context.Context) error
}
type admission struct{ home string }
type jobLease struct {
	store      *capacity.SQLiteStore
	receipt    capacity.DiskJobReceipt
	capability string
}

func (a admission) ReserveJob(ctx context.Context, owner, job string, paths []capacity.DiskJobPath) (DiskJobLease, error) {
	s, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: a.home})
	if err != nil {
		return nil, err
	}
	r, token, err := s.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: owner, JobID: job, Paths: paths})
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
	Home, DataRoot, CredentialRoot string
	Images                         Images
	Runner                         CommandRunner
	Admission                      DiskAdmission
	HTTPClient                     *http.Client
	PollEvery                      time.Duration
	// lstat is overridable by owner tests to exercise host verification errors.
	lstat func(string) (os.FileInfo, error)
}

func NewOwner(home, dataRoot, credentialRoot string, images Images) *Owner {
	// OpenEMR's self-signed HTTPS certificate is checked only on the loopback
	// port returned by inspection of this owner's labelled container.
	transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	client := &http.Client{Timeout: 2 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Owner{Home: home, DataRoot: dataRoot, CredentialRoot: credentialRoot, Images: images, Admission: admission{home: home}, PollEvery: time.Second, HTTPClient: client}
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

// Credentials returns the synthetic instance credentials only when the owner
// command explicitly requests them. It reads from the declared credential
// root and copies a private legacy file forward before reading, while keeping
// the legacy source intact.
func (o *Owner) Credentials(id string) (map[string]string, error) {
	p, err := o.paths(id)
	if err != nil {
		return nil, err
	}
	if err := rejectSymlinkPath(filepath.Dir(p.Secret)); err != nil {
		return nil, err
	}
	if err := ensurePrivateDirectoryTree(o.pathsRootCredential(), filepath.Dir(p.Secret)); err != nil {
		return nil, err
	}
	info, err := os.Lstat(p.Secret)
	if errors.Is(err, os.ErrNotExist) {
		if _, copyErr := copyPrivateFileIfPresent(p.LegacySecret, p.Secret); copyErr != nil {
			return nil, fmt.Errorf("migrate legacy OpenEMR credential: %w", copyErr)
		}
		info, err = os.Lstat(p.Secret)
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("OpenEMR credential file must be a private regular file")
	}
	b, err := os.ReadFile(p.Secret)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string)
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[key] = value
		}
	}
	return values, nil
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
type paths struct{ Root, Database, Site, Snapshots, Secret, LegacySecret, KopiaRoot, LegacyKopiaRoot, KopiaSecret, LegacyKopiaSecret string }

func (o *Owner) paths(id string) (paths, error) {
	if !instancePattern.MatchString(id) {
		return paths{}, ErrInvalidInstance
	}
	if !filepath.IsAbs(o.DataRoot) || !filepath.IsAbs(o.CredentialRoot) {
		return paths{}, errors.New("OpenEMR storage roots must be resolved absolute paths")
	}
	root := filepath.Join(o.DataRoot, "instances", id)
	if !inside(o.DataRoot, root) {
		return paths{}, ErrInvalidInstance
	}
	credentialRoot := o.pathsRootCredential()
	return paths{Root: root, Database: filepath.Join(root, "database"), Site: filepath.Join(root, "site"), Snapshots: filepath.Join(root, "snapshots"), Secret: filepath.Join(credentialRoot, "secrets", id+".env"), LegacySecret: filepath.Join(o.DataRoot, "secrets", id+".env"), KopiaRoot: filepath.Join(credentialRoot, "kopia", id), LegacyKopiaRoot: filepath.Join(o.DataRoot, "kopia", id), KopiaSecret: filepath.Join(credentialRoot, "secrets", id+".kopia"), LegacyKopiaSecret: filepath.Join(o.DataRoot, "secrets", id+".kopia")}, nil
}
func (o *Owner) pathsRootCredential() string {
	return o.CredentialRoot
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
	credentialRoot := o.pathsRootCredential()
	for _, d := range []string{p.Database, p.Site, p.Snapshots} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	for _, d := range []string{filepath.Dir(p.Secret), p.KopiaRoot} {
		if err := ensurePrivateDirectoryTree(credentialRoot, d); err != nil {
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
	if err := ensurePrivateDirectoryTree(o.pathsRootCredential(), filepath.Dir(p.Secret)); err != nil {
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
	if copied, copyErr := copyPrivateFileIfPresent(p.LegacySecret, p.Secret); copyErr != nil {
		return nil, fmt.Errorf("migrate legacy OpenEMR credential: %w", copyErr)
	} else if copied {
		return os.ReadFile(p.Secret)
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
	job := fmt.Sprintf("images-%d", time.Now().UTC().UnixNano())
	l, err := o.Admission.ReserveJob(ctx, "resource:openemr:images", job, []capacity.DiskJobPath{{Path: root, Role: "pinned OpenEMR images", PeakBytes: imagePeakBytes, DockerRootDir: true}})
	if err != nil {
		return Receipt{}, fmt.Errorf("admit pinned image acquisition: %w", err)
	}
	defer func() { _ = l.Complete(context.Background()) }()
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
