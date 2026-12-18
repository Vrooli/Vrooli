package n8n

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errCompanionMissing = errors.New("n8n runtime: declared companion runtime not found")

func (o *Owner) findCompanion(ctx context.Context, sandboxID, runtimeID string) (string, map[string]string, error) {
	filters := []string{"ps", "--quiet", "--no-trunc", "--filter", "label=" + labelSandboxOwner + "=" + sandboxID, "--filter", "label=" + labelSandboxRunID + "=" + runtimeID}
	output, err := o.runner().Run(ctx, filters...)
	if err != nil {
		return "", nil, fmt.Errorf("find Sandbox-owned companion runtime: %w", err)
	}
	ids := strings.Fields(string(output))
	if len(ids) == 0 {
		return "", nil, errCompanionMissing
	}
	if len(ids) != 1 {
		return "", nil, fmt.Errorf("companion runtime ID is ambiguous for sandbox")
	}
	container, err := o.inspectContainerByID(ctx, ids[0])
	if err != nil {
		return "", nil, err
	}
	labels := container.Config.Labels
	if labels[labelSandboxOwner] != sandboxID || labels[labelSandboxRunID] != runtimeID {
		return "", nil, ErrForeignObject
	}
	return container.ID, labels, nil
}

type containerInspect struct {
	ID     string `json:"Id"`
	Mounts []struct {
		Type        string `json:"Type"`
		Destination string `json:"Destination"`
	} `json:"Mounts"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Running   bool   `json:"Running"`
		Status    string `json:"Status"`
		OOMKilled bool   `json:"OOMKilled"`
		ExitCode  int    `json:"ExitCode"`
	} `json:"State"`
	NetworkSettings struct {
		Ports map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"Ports"`
		Networks map[string]struct {
			Aliases []string `json:"Aliases"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
	HostConfig struct {
		PortBindings map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
}

type networkInspect struct {
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Internal   bool              `json:"Internal"`
	Labels     map[string]string `json:"Labels"`
	Containers map[string]struct {
		Name string `json:"Name"`
	} `json:"Containers"`
}

func (o *Owner) inspectContainer(ctx context.Context, name string) (containerInspect, bool, error) {
	output, err := o.runner().Run(ctx, "container", "inspect", name)
	if err != nil {
		if isNotFound(err) {
			return containerInspect{}, false, nil
		}
		return containerInspect{}, false, fmt.Errorf("inspect Docker container %s: %w", name, err)
	}
	return parseContainerInspect(output)
}

func (o *Owner) inspectContainerByID(ctx context.Context, id string) (containerInspect, error) {
	if !companionRuntimePattern.MatchString(id) {
		return containerInspect{}, fmt.Errorf("invalid Docker container ID returned by daemon")
	}
	output, err := o.runner().Run(ctx, "container", "inspect", id)
	if err != nil {
		return containerInspect{}, fmt.Errorf("inspect Docker container: %w", err)
	}
	container, found, err := parseContainerInspect(output)
	if err != nil {
		return containerInspect{}, err
	}
	if !found {
		return containerInspect{}, errCompanionMissing
	}
	return container, nil
}

func parseContainerInspect(output []byte) (containerInspect, bool, error) {
	var items []containerInspect
	if err := json.Unmarshal(output, &items); err != nil {
		return containerInspect{}, false, fmt.Errorf("decode Docker container inspection: %w", err)
	}
	if len(items) == 0 {
		return containerInspect{}, false, nil
	}
	if len(items) != 1 {
		return containerInspect{}, false, fmt.Errorf("Docker container inspection returned an ambiguous result")
	}
	return items[0], true, nil
}

func (o *Owner) inspectNetwork(ctx context.Context, name, sandboxID, runtimeID string) (networkInspect, bool, error) {
	output, err := o.runner().Run(ctx, "network", "inspect", name)
	if err != nil {
		if isNotFound(err) {
			return networkInspect{}, false, nil
		}
		return networkInspect{}, false, fmt.Errorf("inspect Docker network %s: %w", name, err)
	}
	var items []networkInspect
	if err := json.Unmarshal(output, &items); err != nil {
		return networkInspect{}, false, fmt.Errorf("decode Docker network inspection: %w", err)
	}
	if len(items) == 0 {
		return networkInspect{}, false, nil
	}
	if len(items) != 1 {
		return networkInspect{}, false, fmt.Errorf("Docker network inspection returned an ambiguous result")
	}
	item := items[0]
	labels := item.Labels
	if labels[labelResource] != "n8n" || labels[labelSandboxID] != sandboxID || labels[labelRuntimeID] != runtimeID || labels[labelObjectKind] != "network" || !item.Internal {
		return networkInspect{}, false, ErrForeignObject
	}
	return item, true, nil
}

func (o *Owner) runtimeFromContainer(ctx context.Context, sandboxID, runtimeID string, container containerInspect) (Runtime, error) {
	if err := verifyN8nLabels(container.Config.Labels, sandboxID, runtimeID, "container"); err != nil {
		return Runtime{}, err
	}
	_, networkName := objectNames(sandboxID)
	network, attached := container.NetworkSettings.Networks[networkName]
	if !attached || len(container.NetworkSettings.Networks) != 1 {
		return Runtime{}, fmt.Errorf("n8n runtime has an unexpected network attachment")
	}
	alias := n8nAlias(sandboxID)
	if !slices.Contains(network.Aliases, alias) {
		return Runtime{}, fmt.Errorf("n8n private network alias is missing")
	}
	if bindings := container.NetworkSettings.Ports["5678/tcp"]; len(bindings) > 0 {
		for _, binding := range bindings {
			if binding.HostIP != "127.0.0.1" {
				return Runtime{}, fmt.Errorf("n8n host port is not bound to loopback")
			}
			port, err := strconv.Atoi(binding.HostPort)
			if err != nil || port < 1 || port > 65535 {
				return Runtime{}, fmt.Errorf("n8n host port is invalid")
			}
		}
		endpoint := "http://127.0.0.1:" + bindings[0].HostPort
		return Runtime{SandboxID: sandboxID, RuntimeID: runtimeID, Endpoint: endpoint, AccessMode: "host-loopback", Alias: alias, Status: "running"}, nil
	}
	// Internal bridge networks can preserve Docker's requested loopback port in
	// HostConfig while omitting an active mapping from NetworkSettings. Keep the
	// runtime private and let this owner use `docker exec` for health and work.
	for _, binding := range container.HostConfig.PortBindings["5678/tcp"] {
		if binding.HostIP != "127.0.0.1" {
			return Runtime{}, fmt.Errorf("n8n configured host port is not bound to loopback")
		}
		port, err := strconv.Atoi(binding.HostPort)
		if err != nil || port < 1 || port > 65535 {
			return Runtime{}, fmt.Errorf("n8n configured host port is invalid")
		}
	}
	return Runtime{SandboxID: sandboxID, RuntimeID: runtimeID, AccessMode: "owner-cli", Alias: alias, Status: "running"}, nil
}

func (o *Owner) waitReady(ctx context.Context, endpoint string) error {
	deadlineCtx, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()
	interval := o.PollEvery
	if interval <= 0 {
		interval = 2 * time.Second
	}
	var lastProbeErr error
	for {
		if err := o.probeReady(deadlineCtx, endpoint); err == nil {
			return nil
		} else {
			lastProbeErr = err
		}
		timer := time.NewTimer(interval)
		select {
		case <-deadlineCtx.Done():
			timer.Stop()
			if lastProbeErr != nil {
				return fmt.Errorf("n8n runtime failed readiness at %s%s: %w (last probe: %v)", strings.TrimRight(endpoint, "/"), n8nReadinessPath, deadlineCtx.Err(), lastProbeErr)
			}
			return fmt.Errorf("n8n runtime failed readiness at %s%s: %w", strings.TrimRight(endpoint, "/"), n8nReadinessPath, deadlineCtx.Err())
		case <-timer.C:
		}
	}
}

func (o *Owner) waitRuntimeReady(ctx context.Context, containerName string, runtime Runtime) error {
	deadlineCtx, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()
	interval := o.PollEvery
	if interval <= 0 {
		interval = 2 * time.Second
	}
	var lastProbeErr error
	for {
		if err := o.probeRuntimeReady(deadlineCtx, containerName, runtime); err == nil {
			return nil
		} else {
			lastProbeErr = err
		}
		timer := time.NewTimer(interval)
		select {
		case <-deadlineCtx.Done():
			timer.Stop()
			if lastProbeErr != nil {
				return fmt.Errorf("n8n runtime failed readiness in %s mode: %w (last probe: %v)", runtime.AccessMode, deadlineCtx.Err(), lastProbeErr)
			}
			return fmt.Errorf("n8n runtime failed readiness in %s mode: %w", runtime.AccessMode, deadlineCtx.Err())
		case <-timer.C:
		}
	}
}

func (o *Owner) probeRuntimeReady(ctx context.Context, containerName string, runtime Runtime) error {
	if runtime.AccessMode == "owner-cli" {
		_, err := o.runner().Run(ctx, "exec", "--user", "node", containerName, "node", "-e", n8nHealthProbeProgram)
		if err != nil {
			return fmt.Errorf("probe n8n health inside task container: %w", err)
		}
		return nil
	}
	if strings.TrimSpace(runtime.Endpoint) == "" {
		return fmt.Errorf("n8n runtime has no health endpoint")
	}
	return o.probeReady(ctx, runtime.Endpoint)
}

func (o *Owner) probeReady(ctx context.Context, endpoint string) error {
	// n8n's liveness endpoint answers while its REST routes still serve a
	// startup page. Wait for database migrations and route initialization.
	url := strings.TrimRight(endpoint, "/") + n8nReadinessPath
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := o.client().Do(request)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("n8n readiness returned HTTP %d", response.StatusCode)
	}
	return nil
}

func (o *Owner) removeOwnedNetwork(ctx context.Context, name, sandboxID, runtimeID string) error {
	if _, found, err := o.inspectNetwork(ctx, name, sandboxID, runtimeID); err != nil || !found {
		return err
	}
	if _, err := o.runner().Run(ctx, "network", "rm", name); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove owned n8n network: %w", err)
	}
	return nil
}

func (o *Owner) cleanupAfterStartFailure(ctx context.Context, containerName, networkName, sandboxID, runtimeID string) error {
	container, found, err := o.inspectContainer(ctx, containerName)
	if err != nil {
		return fmt.Errorf("reconcile partial n8n container creation: %w", err)
	}
	if found {
		if err := verifyN8nLabels(container.Config.Labels, sandboxID, runtimeID, "container"); err != nil {
			return err
		}
		if container.State.Running {
			if _, err := o.runner().Run(ctx, "stop", "--time", strconv.Itoa(containerStopWait), containerName); err != nil {
				stopped, stillFound, inspectErr := o.inspectContainer(ctx, containerName)
				if inspectErr != nil || (stillFound && stopped.State.Running) {
					return errors.Join(fmt.Errorf("stop partial n8n container: %w", err), inspectErr)
				}
			}
		}
		if _, err := o.runner().Run(ctx, "rm", containerName); err != nil && !isNotFound(err) {
			return fmt.Errorf("remove partial n8n container: %w", err)
		}
	}
	return o.removeOwnedNetwork(ctx, networkName, sandboxID, runtimeID)
}

func chooseLoopbackPort() (string, string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", fmt.Errorf("allocate n8n loopback port: %w", err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		return "", "", fmt.Errorf("release n8n loopback port reservation: %w", err)
	}
	return "http://127.0.0.1:" + port, port, nil
}

func normalizeSandboxID(value string) (string, error) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil || id == uuid.Nil {
		return "", fmt.Errorf("sandbox ID must be a nonzero UUID")
	}
	return id.String(), nil
}

func runtimeIDFor(sandboxID string) string { return "n8n:" + sandboxID }

func postgresRuntimeIDFor(sandboxID string) string { return "sandbox.postgres:" + sandboxID }

func postgresContainerName(sandboxID string) string {
	return "vrooli-n8n-pg-" + strings.ReplaceAll(sandboxID, "-", "")
}

func verifyPostgresLabels(labels map[string]string, sandboxID, runtimeID string) error {
	if labels[labelCompanionResource] != "n8n-postgres" || labels[labelSandboxOwner] != sandboxID || labels[labelSandboxRunID] != runtimeID || labels[labelSandboxDecl] != "true" {
		return ErrForeignObject
	}
	return nil
}

func verifyNoEgressExceptTask(container containerInspect, taskNetwork string) error {
	for network := range container.NetworkSettings.Networks {
		if network != "none" && (taskNetwork == "none" || network != taskNetwork) {
			return fmt.Errorf("%w: companion has egress-capable network attachment %q", ErrCompanionDenied, network)
		}
	}
	if taskNetwork != "none" {
		if _, attached := container.NetworkSettings.Networks[taskNetwork]; !attached {
			return fmt.Errorf("synthetic Postgres is not attached to the expected task network")
		}
	}
	return nil
}

func verifySyntheticPostgresTmpfs(container containerInspect) error {
	want := map[string]bool{
		"/var/lib/postgresql/data": false,
		"/var/run/postgresql":      false,
		"/tmp":                     false,
	}
	for _, mount := range container.Mounts {
		if _, expected := want[mount.Destination]; !expected {
			continue
		}
		if mount.Type != "tmpfs" {
			return fmt.Errorf("synthetic Postgres writable path %s is not tmpfs", mount.Destination)
		}
		want[mount.Destination] = true
	}
	for destination, found := range want {
		if !found {
			return fmt.Errorf("synthetic Postgres tmpfs mount %s is unverified", destination)
		}
	}
	return nil
}

func objectNames(sandboxID string) (containerName, networkName string) {
	compact := strings.ReplaceAll(sandboxID, "-", "")
	return "vrooli-n8n-" + compact, "vrooli-n8n-net-" + compact
}

func n8nAlias(sandboxID string) string {
	return "n8n-" + strings.ReplaceAll(sandboxID, "-", "")
}

func companionAlias(sandboxID, runtimeID string) string {
	// Hash the complete runtime ID so long IDs with a shared prefix cannot
	// collide after truncation, while keeping the alias within DNS limits.
	digest := sha256.Sum256([]byte(runtimeID))
	return "companion-" + strings.ReplaceAll(sandboxID, "-", "")[:8] + "-" + hex.EncodeToString(digest[:6])
}

func verifyN8nLabels(labels map[string]string, sandboxID, runtimeID, kind string) error {
	if labels[labelResource] != "n8n" || labels[labelSandboxID] != sandboxID || labels[labelRuntimeID] != runtimeID || labels[labelObjectKind] != kind {
		return ErrForeignObject
	}
	return nil
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no such image") || strings.Contains(text, "no such object") || strings.Contains(text, "no such container") || strings.Contains(text, "no such network") || strings.Contains(text, "not found")
}

func (o *Owner) image() string {
	if strings.TrimSpace(o.Image) == "" {
		return ImageRef
	}
	return o.Image
}

func retainedImagePolicy() (reuse, eviction string) {
	return "reuse the digest-pinned 2.48.0 image for future n8n task runtimes", "retain while this manifest references the digest; remove only through the n8n owner after no n8n runtimes use it and a newer digest replaces it or the resource is retired"
}

func (o *Owner) imagePresent(ctx context.Context) (bool, error) {
	_, err := o.runner().Run(ctx, "image", "inspect", o.image())
	if err == nil {
		return true, nil
	}
	if isNotFound(err) {
		return false, nil
	}
	return false, fmt.Errorf("inspect pinned n8n image: %w", err)
}

func (o *Owner) dockerRoot(ctx context.Context) (string, error) {
	output, err := o.runner().Run(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
	}
	root := strings.TrimSpace(string(output))
	if root == "" {
		return "", fmt.Errorf("%w: DockerRootDir is empty", ErrDockerUnavailable)
	}
	return root, nil
}
