// Package bahmnilite owns isolated Bahmni Lite instances from the pinned
// Bahmni Docker Compose release. Compose project names, generated private
// environment files, and owner labels define each instance boundary.
package bahmnilite

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
)

var instancePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
var servicePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)

const (
	resourceLabel = "com.vrooli.resource"
	instanceLabel = "com.vrooli.bahmni-lite.instance-id"
)

type Runner interface {
	Run(context.Context, ...string) ([]byte, error)
}
type execRunner struct{}

func (execRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("docker %s: %w: %s", strings.Join(redactArgs(args), " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}
func redactArgs(args []string) []string {
	out := append([]string(nil), args...)
	for i, s := range out {
		if strings.Contains(strings.ToUpper(s), "PASSWORD=") {
			if n := strings.IndexByte(s, '='); n >= 0 {
				out[i] = s[:n+1] + "[redacted]"
			}
		}
	}
	return out
}

type Images struct {
	SchemaVersion    int     `json:"schemaVersion"`
	SourceRepository string  `json:"sourceRepository"`
	SourceTag        string  `json:"sourceTag"`
	SourceCommit     string  `json:"sourceCommit"`
	Profile          string  `json:"profile"`
	Images           []Image `json:"images"`
}
type Image struct {
	Service   string   `json:"service"`
	Reference string   `json:"reference"`
	Bytes     int64    `json:"bytes"`
	Profiles  []string `json:"profiles,omitempty"`
}

func (images Images) selectedImages() []Image {
	selected := make([]Image, 0, len(images.Images))
	for _, image := range images.Images {
		if len(image.Profiles) == 0 || contains(image.Profiles, images.Profile) {
			selected = append(selected, image)
		}
	}
	return selected
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

type Owner struct {
	Home, ResourceRoot, DataRoot string
	Images                       Images
	Runner                       Runner
	HTTPClient                   *http.Client
	PollEvery, ReadyTimeout      time.Duration
}
type Receipt struct {
	InstanceID string   `json:"instanceId"`
	Status     string   `json:"status"`
	Version    string   `json:"version,omitempty"`
	URL        string   `json:"url,omitempty"`
	Services   []string `json:"services,omitempty"`
	Health     string   `json:"health,omitempty"`
	Details    string   `json:"details,omitempty"`
}
type Credentials struct {
	InstanceID      string `json:"instanceId"`
	OpenMRSUser     string `json:"openmrsUser"`
	OpenMRSPassword string `json:"openmrsPassword"`
	CraterUser      string `json:"craterUser"`
	CraterPassword  string `json:"craterPassword"`
}
type inspectContainer struct {
	Name   string `json:"Name"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status string `json:"Status"`
		Health struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func NewOwner(home, resourceRoot string, images Images) *Owner {
	transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	return &Owner{Home: home, ResourceRoot: resourceRoot, DataRoot: filepath.Join(home, ".local", "share", "vrooli", "resources", "bahmni-lite"), Images: images, Runner: execRunner{}, HTTPClient: &http.Client{Timeout: 3 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, PollEvery: 2 * time.Second, ReadyTimeout: 10 * time.Minute}
}
func (o *Owner) runner() Runner {
	if o.Runner != nil {
		return o.Runner
	}
	return execRunner{}
}
func (o *Owner) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 3 * time.Second}
}
func (o *Owner) paths(id string) (string, string, error) {
	if !instancePattern.MatchString(id) {
		return "", "", errors.New("--instance-id must be a lowercase slug")
	}
	root := filepath.Join(o.DataRoot, "instances", id)
	secret := filepath.Join(root, "instance.env")
	return root, secret, nil
}
func project(id string) string { return "vrooli-bahmni-" + id }
func (o *Owner) compose(ctx context.Context, id string, args ...string) ([]byte, error) {
	_, env, err := o.paths(id)
	if err != nil {
		return nil, err
	}
	if st, e := os.Stat(env); e != nil || st.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("Bahmni Lite instance environment is absent or not private")
	}
	base := filepath.Join(o.ResourceRoot, "upstream", "docker-compose.yml")
	override := filepath.Join(o.ResourceRoot, "compose.override.yml")
	argv := []string{"compose", "--project-name", project(id), "--env-file", env, "-f", base, "-f", override, "--profile", "bahmni-lite"}
	argv = append(argv, args...)
	return o.runner().Run(ctx, argv...)
}
func (o *Owner) Acquire(ctx context.Context) (Receipt, error) {
	missing := false
	selected := o.Images.selectedImages()
	for _, image := range selected {
		if _, err := o.runner().Run(ctx, "image", "inspect", image.Reference); err != nil {
			missing = true
		}
	}
	pull := func() error {
		for _, image := range selected {
			if _, err := o.runner().Run(ctx, "image", "inspect", image.Reference); err == nil {
				continue
			}
			if _, err := o.runner().Run(ctx, "pull", image.Reference); err != nil {
				return fmt.Errorf("acquire pinned %s image: %w", image.Service, err)
			}
		}
		return nil
	}
	var err error
	if missing {
		err = o.withDiskAdmission(ctx, "install", []capacity.DiskJobPath{{Path: "/var/lib/docker", Role: "pinned Bahmni Lite images", PeakBytes: 18 << 30, DockerRootDir: true}, {Path: o.DataRoot, Role: "Bahmni Lite resource state", PeakBytes: 1 << 30}}, pull)
	} else {
		err = pull()
	}
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Status: "images-ready", Version: o.Images.SourceTag, Details: fmt.Sprintf("%d digest-pinned images available from %s@%s", len(selected), o.Images.SourceTag, o.Images.SourceCommit)}, nil
}

func (o *Owner) withDiskAdmission(ctx context.Context, operation string, paths []capacity.DiskJobPath, fn func() error) error {
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: o.Home})
	if err != nil {
		return err
	}
	defer store.Close()
	jobID := fmt.Sprintf("bahmni-lite-%s-%d", operation, time.Now().UTC().UnixNano())
	receipt, token, err := store.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: "resource:bahmni-lite", JobID: jobID, Paths: paths})
	if err != nil {
		return err
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	var heartbeatErr error
	var once sync.Once
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if e := store.HeartbeatDiskJob(ctx, receipt.ID, token, receipt.ProcessID, receipt.ProcessStart); e != nil {
					once.Do(func() { heartbeatErr = e })
					return
				}
			}
		}
	}()
	runErr := fn()
	close(stop)
	<-done
	_, completeErr := store.CompleteDiskJob(ctx, receipt.ID, token, receipt.ProcessID, receipt.ProcessStart)
	return errors.Join(runErr, heartbeatErr, completeErr)
}
func allContainersExited(failed []string) bool {
	if len(failed) == 0 {
		return false
	}
	for _, item := range failed {
		_, state, ok := strings.Cut(item, "=")
		if !ok || state != "exited" {
			return false
		}
	}
	return true
}

func (o *Owner) Stop(ctx context.Context, id string) (Receipt, error) {
	if _, _, err := o.paths(id); err != nil {
		return Receipt{}, err
	}
	if _, err := o.compose(ctx, id, "stop"); err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "stopped", Version: o.Images.SourceTag}, nil
}
func (o *Owner) Remove(ctx context.Context, id string) (Receipt, error) {
	root, env, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	if _, err = os.Stat(env); err != nil {
		return Receipt{}, errors.New("refusing remove: private instance environment is missing")
	}
	if _, err = o.compose(ctx, id, "down", "--volumes", "--remove-orphans"); err != nil {
		return Receipt{}, err
	}
	for _, kind := range []string{"ps", "volume", "network"} {
		args := []string{kind, "ls", "-q", "--filter", "label=" + resourceLabel + "=bahmni-lite", "--filter", "label=" + instanceLabel + "=" + id}
		if kind == "ps" {
			args = []string{"ps", "-aq", "--filter", "label=" + resourceLabel + "=bahmni-lite", "--filter", "label=" + instanceLabel + "=" + id}
		}
		out, e := o.runner().Run(ctx, args...)
		if e != nil {
			return Receipt{}, e
		}
		if strings.TrimSpace(string(out)) != "" {
			return Receipt{}, fmt.Errorf("refusing to delete instance files: owner-labeled %s remain", kind)
		}
	}
	if st, e := os.Lstat(root); e == nil && st.Mode()&os.ModeSymlink != 0 {
		return Receipt{}, errors.New("refusing to remove symlinked instance root")
	}
	if err = os.RemoveAll(root); err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "removed", Version: o.Images.SourceTag}, nil
}
func (o *Owner) Logs(ctx context.Context, id, service string, tail int) (string, error) {
	if service != "" && !servicePattern.MatchString(service) {
		return "", errors.New("--service must be a Compose service slug")
	}
	if tail < 1 || tail > 500 {
		return "", errors.New("--tail must be in 1..500")
	}
	args := []string{"logs", "--tail", fmt.Sprint(tail), "--no-color"}
	if service != "" {
		args = append(args, service)
	}
	out, err := o.compose(ctx, id, args...)
	if err != nil {
		return "", err
	}
	_, env, _ := o.paths(id)
	values, _ := readEnv(env)
	return redact(string(out), values), nil
}
func (o *Owner) Credentials(id string) (Credentials, error) {
	_, env, err := o.paths(id)
	if err != nil {
		return Credentials{}, err
	}
	m, err := readEnv(env)
	if err != nil {
		return Credentials{}, err
	}
	return Credentials{InstanceID: id, OpenMRSUser: "superman", OpenMRSPassword: "Admin123", CraterUser: m["CRATER_ADMIN_EMAIL"], CraterPassword: m["CRATER_ADMIN_PASSWORD"]}, nil
}
func redact(s string, values map[string]string) string {
	for k, v := range values {
		if strings.Contains(strings.ToUpper(k), "PASSWORD") || strings.Contains(strings.ToUpper(k), "TOKEN") {
			if v != "" {
				s = strings.ReplaceAll(s, v, "[redacted]")
			}
		}
	}
	return s
}
func DigestJSON(images Images) string {
	b, _ := json.Marshal(images)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
