// Package bahmnilite owns isolated Bahmni Lite instances from the pinned
// Bahmni Docker Compose release. Compose project names, generated private
// environment files, and owner labels define each instance boundary.
package bahmnilite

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
	"sort"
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
	Service   string `json:"service"`
	Reference string `json:"reference"`
	Bytes     int64  `json:"bytes"`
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
	for _, image := range o.Images.Images {
		if _, err := o.runner().Run(ctx, "image", "inspect", image.Reference); err != nil {
			missing = true
		}
	}
	pull := func() error {
		for _, image := range o.Images.Images {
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
	return Receipt{Status: "images-ready", Version: o.Images.SourceTag, Details: fmt.Sprintf("%d digest-pinned images available from %s@%s", len(o.Images.Images), o.Images.SourceTag, o.Images.SourceCommit)}, nil
}

func (o *Owner) withDiskAdmission(ctx context.Context, operation string, paths []capacity.DiskJobPath, fn func() error) error {
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: o.Home})
	if err != nil {
		return err
	}
	defer store.Close()
	jobID := fmt.Sprintf("bahmni-lite-%s-%d", operation, time.Now().UTC().UnixNano())
	receipt, token, err := store.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: "resource:bahmni-lite", JobID: jobID, Paths: paths, FloorBytes: 120 << 30})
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
func (o *Owner) createEnv(id string) (string, error) {
	root, env, err := o.paths(id)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if st, e := os.Lstat(env); e == nil {
		if st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0o077 != 0 {
			return "", errors.New("refusing unsafe instance env file")
		}
		return env, nil
	}
	// Prevent a re-created secret file from silently attaching to old named volumes.
	if out, e := o.runner().Run(context.Background(), "volume", "ls", "-q", "--filter", "label="+"com.docker.compose.project="+project(id)); e == nil && strings.TrimSpace(string(out)) != "" {
		return "", errors.New("Bahmni Lite volumes exist without their private environment file; refusing to guess credentials")
	}
	b, err := os.ReadFile(filepath.Join(o.ResourceRoot, "upstream", "env.template"))
	if err != nil {
		return "", err
	}
	values := map[string]string{"INSTANCE_ID": id, "COMPOSE_PROFILES": "bahmni-lite", "CRATER_ADMIN_EMAIL": "admin@bahmni.local", "CRATER_ADMIN_NAME": "Synthetic Admin", "CRATER_COMPANY_NAME": "Synthetic Clinic", "CRATER_COMPANY_SLUG": "synthetic-clinic"}
	for _, im := range o.Images.Images {
		name, tag := strings.SplitN(strings.SplitN(im.Reference, "@", 2)[0], ":", 2)[0], strings.SplitN(strings.SplitN(im.Reference, "@", 2)[0], ":", 2)[1]
		pinned := tag + "@" + strings.SplitN(im.Reference, "@", 2)[1]
		for k, v := range imageEnvNames {
			if v == name {
				values[k] = pinned
			}
		}
		if im.Service == "openmrsdb" {
			values["OPENMRS_DB_IMAGE_NAME"] = im.Reference
		}
	}
	values["MYSQL_IMAGE_PIN"] = findImage(o.Images, "craterdb")
	secretKeys := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		kv := strings.SplitN(line, "=", 2)
		if len(kv) == 2 && !strings.HasPrefix(strings.TrimSpace(kv[0]), "#") {
			k := strings.TrimSpace(kv[0])
			if strings.Contains(strings.ToUpper(k), "PASSWORD") || strings.Contains(strings.ToUpper(k), "TOKEN") {
				secretKeys[k] = true
			}
		}
	}
	for k := range secretKeys {
		if v, ok := values[k]; !ok || v == "" {
			values[k] = newSecret()
		}
	}
	var lines []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			lines = append(lines, line)
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			lines = append(lines, line)
			continue
		}
		k := strings.TrimSpace(kv[0])
		v, ok := values[k]
		if ok {
			lines = append(lines, k+"="+quoteEnv(v))
			seen[k] = true
		} else {
			lines = append(lines, line)
		}
	}
	for k, v := range values {
		if !seen[k] {
			lines = append(lines, k+"="+quoteEnv(v))
		}
	}
	content := strings.Join(lines, "\n")
	if err = os.WriteFile(env, []byte(content), 0600); err != nil {
		return "", err
	}
	if err = os.Chmod(env, 0600); err != nil {
		return "", err
	}
	return env, nil
}

var imageEnvNames = map[string]string{
	"PROXY_IMAGE_TAG": "bahmni/proxy", "CONFIG_IMAGE_TAG": "bahmni/clinic-config", "BAHMNI_LAB_IMAGE_TAG": "bahmni/bahmni-lab", "OPENMRS_IMAGE_TAG": "bahmni/openmrs", "CRATER_PHP_IMAGE_TAG": "bahmni/crater-php", "CRATER_NGINX_IMAGE_TAG": "bahmni/crater-nginx", "BAHMNI_WEB_IMAGE_TAG": "bahmni/bahmni-web", "IMPLEMENTER_INTERFACE_IMAGE_TAG": "bahmni/implementer-interface", "REPORTS_IMAGE_TAG": "bahmni/reports", "PATIENT_DOCUMENTS_TAG": "bahmni/patient-documents", "APPOINTMENTS_IMAGE_TAG": "bahmni/appointments", "CRATER_ATOMFEED_IMAGE_TAG": "bahmni/crater-atomfeed",
}

func findImage(images Images, service string) string {
	for _, im := range images.Images {
		if im.Service == service {
			return im.Reference
		}
	}
	return ""
}
func quoteEnv(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
func newSecret() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
func readEnv(path string) (map[string]string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m, nil
}
func (o *Owner) Start(ctx context.Context, id string) (Receipt, error) {
	if _, err := o.Acquire(ctx); err != nil {
		return Receipt{}, err
	}
	var result Receipt
	err := o.withDiskAdmission(ctx, "start-"+id, []capacity.DiskJobPath{{Path: "/var/lib/docker", Role: "Bahmni Lite containers and writable layers", PeakBytes: 2 << 30, DockerRootDir: true}, {Path: o.DataRoot, Role: "Bahmni Lite persistent instance state", PeakBytes: 2 << 30}}, func() error {
		_, e := o.createEnv(id)
		if e != nil {
			return e
		}
		if _, e = o.compose(ctx, id, "up", "-d"); e != nil {
			_, _ = o.compose(ctx, id, "stop")
			return e
		}
		deadline := time.Now().Add(o.ReadyTimeout)
		if o.ReadyTimeout <= 0 {
			deadline = time.Now().Add(10 * time.Minute)
		}
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				_, _ = o.compose(context.Background(), id, "stop")
				return ctx.Err()
			default:
			}
			url, e := o.URL(ctx, id)
			if e == nil {
				if healthy, e := o.httpHealthy(ctx, url); e == nil && healthy {
					services, failed, _ := o.serviceStates(ctx, id)
					status, health := "healthy", "all-services-and-web-ready"
					if len(failed) > 0 {
						status = "degraded"
						health = "web-ready"
					}
					result = Receipt{InstanceID: id, Status: status, Version: o.Images.SourceTag, URL: url, Services: services, Health: health, Details: strings.Join(failed, ",")}
					return nil
				}
			}
			wait := o.PollEvery
			if wait <= 0 {
				wait = 2 * time.Second
			}
			time.Sleep(wait)
		}
		logs, _ := o.compose(ctx, id, "logs", "--tail", "80", "--no-color")
		_, env, _ := o.paths(id)
		values, _ := readEnv(env)
		_, _ = o.compose(context.Background(), id, "stop")
		result = Receipt{InstanceID: id, Status: "starting", Version: o.Images.SourceTag, Details: redact(string(logs), values)}
		return errors.New("Bahmni Lite did not become ready before timeout")
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
func (o *Owner) runningServices(ctx context.Context, id string) ([]string, error) {
	out, e := o.compose(ctx, id, "ps", "--services", "--status", "running")
	if e != nil {
		return nil, e
	}
	var xs []string
	for _, s := range strings.Fields(string(out)) {
		xs = append(xs, s)
	}
	sort.Strings(xs)
	return xs, nil
}
func (o *Owner) serviceStates(ctx context.Context, id string) ([]string, []string, error) {
	idsOut, err := o.runner().Run(ctx, "ps", "-aq", "--filter", "label="+resourceLabel+"=bahmni-lite", "--filter", "label="+instanceLabel+"="+id)
	if err != nil {
		return nil, nil, err
	}
	ids := strings.Fields(string(idsOut))
	if len(ids) == 0 {
		return nil, nil, nil
	}
	b, err := o.runner().Run(ctx, append([]string{"inspect"}, ids...)...)
	if err != nil {
		return nil, nil, err
	}
	var rows []inspectContainer
	if err = json.Unmarshal(b, &rows); err != nil {
		return nil, nil, err
	}
	var running, failed []string
	for _, row := range rows {
		service := row.Config.Labels["com.docker.compose.service"]
		if service == "" {
			service = strings.TrimPrefix(row.Name, "/")
		}
		state := row.State.Status
		if state == "running" && row.State.Health.Status != "unhealthy" {
			running = append(running, service)
		} else {
			failed = append(failed, service+"="+state)
		}
	}
	sort.Strings(running)
	sort.Strings(failed)
	return running, failed, nil
}
func (o *Owner) URL(ctx context.Context, id string) (string, error) {
	out, err := o.compose(ctx, id, "ps", "-q", "proxy")
	if err != nil {
		return "", err
	}
	ids := strings.Fields(string(out))
	if len(ids) != 1 {
		return "", errors.New("expected exactly one owner proxy container")
	}
	b, err := o.runner().Run(ctx, "inspect", ids[0])
	if err != nil {
		return "", err
	}
	var rows []inspectContainer
	if err = json.Unmarshal(b, &rows); err != nil || len(rows) != 1 {
		return "", errors.New("could not inspect owner proxy network")
	}
	for name, n := range rows[0].NetworkSettings.Networks {
		_ = name
		if n.IPAddress != "" {
			return "https://" + n.IPAddress, nil
		}
	}
	return "", errors.New("owner proxy has no network IP")
}
func (o *Owner) httpHealthy(ctx context.Context, url string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/bahmni/home/index.html", nil)
	if err != nil {
		return false, err
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode >= 200 && resp.StatusCode < 400, nil
}
func (o *Owner) Status(ctx context.Context, id string) (Receipt, error) {
	services, failed, err := o.serviceStates(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if len(services) == 0 && allContainersExited(failed) {
		return Receipt{InstanceID: id, Status: "stopped", Version: o.Images.SourceTag, Services: []string{}, Health: "stopped", Details: strings.Join(failed, ",")}, nil
	}
	if len(services)+len(failed) == 0 {
		return Receipt{InstanceID: id, Status: "stopped", Version: o.Images.SourceTag}, nil
	}
	url, err := o.URL(ctx, id)
	if err != nil {
		return Receipt{InstanceID: id, Status: "running", Version: o.Images.SourceTag, Services: services, Details: err.Error()}, nil
	}
	ok, e := o.httpHealthy(ctx, url)
	if e != nil || !ok {
		return Receipt{InstanceID: id, Status: "degraded", Version: o.Images.SourceTag, URL: url, Services: services, Health: "not-ready", Details: strings.Join(failed, ",")}, nil
	}
	if len(failed) > 0 {
		return Receipt{InstanceID: id, Status: "degraded", Version: o.Images.SourceTag, URL: url, Services: services, Health: "web-ready", Details: strings.Join(failed, ",")}, nil
	}
	return Receipt{InstanceID: id, Status: "healthy", Version: o.Images.SourceTag, URL: url, Services: services, Health: "all-services-and-web-ready"}, nil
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
