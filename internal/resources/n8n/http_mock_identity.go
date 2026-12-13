package n8n

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

func verifyOrphanedHTTPMock(container containerInspect) error {
	if len(container.NetworkSettings.Networks) != 0 {
		return errors.New("orphaned HTTP mock still has a network attachment")
	}
	for _, bindings := range container.NetworkSettings.Ports {
		if len(bindings) > 0 {
			return errors.New("orphaned HTTP mock unexpectedly publishes a host port")
		}
	}
	return nil
}

const (
	labelHTTPMockConfigHash  = "com.vrooli.http-mock.config-sha256"
	labelHTTPMockAliases     = "com.vrooli.http-mock.aliases"
	httpMockKeepaliveProgram = `setInterval(()=>{},0x7fffffff)`
)

func (o *Owner) verifyHTTPMockNetworks(ctx context.Context, sandboxID string, container containerInspect, aliases []string) error {
	_, taskNetwork := objectNames(sandboxID)
	if err := verifyHTTPMockNetworksOnly(container, taskNetwork); err != nil {
		return err
	}
	if _, found, err := o.inspectNetwork(ctx, taskNetwork, sandboxID, runtimeIDFor(sandboxID)); err != nil || !found {
		if err == nil {
			err = errors.New("task-owned n8n network is missing")
		}
		return err
	}
	state, attached := container.NetworkSettings.Networks[taskNetwork]
	if !attached {
		return errors.New("HTTP mock is not attached to its task network")
	}
	if !validActualHTTPMockAliases(aliases, state.Aliases, httpMockContainerName(sandboxID)) {
		return errors.New("HTTP mock Docker aliases do not match its owner receipt")
	}
	for _, bindings := range container.NetworkSettings.Ports {
		if len(bindings) > 0 {
			return errors.New("HTTP mock unexpectedly publishes a host port")
		}
	}
	return nil
}

func verifyHTTPMockNetworksOnly(container containerInspect, taskNetwork string) error {
	for network := range container.NetworkSettings.Networks {
		if network != taskNetwork && network != "none" {
			return fmt.Errorf("%w: HTTP mock has egress-capable network %q", ErrCompanionDenied, network)
		}
	}
	return nil
}

func (o *Owner) probeHTTPMock(ctx context.Context, containerID string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	quiet, ok := o.runner().(quietCommandRunner)
	if !ok {
		return errors.New("Docker runner does not support bounded HTTP mock readiness output")
	}
	output, exceeded, err := quiet.RunStdoutLimitQuiet(probeCtx, 128, "exec", containerID, "node", "-e", syntheticHTTPMockProbeProgram)
	if err != nil || exceeded || strings.TrimSpace(string(output)) != "ready" {
		if err == nil {
			err = errors.New("fixed mock health probe failed or exceeded output limit")
		}
		return fmt.Errorf("HTTP mock server is not ready: %w", err)
	}
	return nil
}

func (o *Owner) cleanupHTTPMockByName(ctx context.Context, sandboxID, runtimeID, configHash, name string) error {
	container, found, err := o.inspectContainer(ctx, name)
	if err != nil || !found {
		return err
	}
	if err := verifyHTTPMockContainerIdentity(container, sandboxID, runtimeID); err != nil {
		return err
	}
	if container.Config.Labels[labelHTTPMockConfigHash] != configHash {
		return ErrForeignObject
	}
	if err := o.verifyHTTPMockNetworks(ctx, sandboxID, container, parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])); err != nil {
		return err
	}
	if container.State.Running {
		if _, err := o.runner().Run(ctx, "stop", "--time", "5", container.ID); err != nil {
			return err
		}
	}
	container, found, err = o.inspectContainer(ctx, name)
	if err != nil || !found {
		return err
	}
	if err := verifyHTTPMockContainerIdentity(container, sandboxID, runtimeID); err != nil {
		return err
	}
	if err := o.verifyHTTPMockNetworks(ctx, sandboxID, container, parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])); err != nil {
		return err
	}
	_, err = o.runner().Run(ctx, "rm", "--volumes", container.ID)
	return err
}

func verifyHTTPMockLabels(labels map[string]string, sandboxID, runtimeID string) error {
	if labels[labelResource] != "n8n" || labels[labelSandboxID] != sandboxID || labels[labelRuntimeID] != runtimeID || labels[labelObjectKind] != "http-mock" ||
		labels[labelCompanionResource] != "n8n-http-mock" || labels[labelSandboxOwner] != sandboxID || labels[labelSandboxRunID] != runtimeID || labels[labelSandboxDecl] != "true" {
		return ErrForeignObject
	}
	digest := labels[labelHTTPMockConfigHash]
	aliases := parseHTTPMockAliases(labels[labelHTTPMockAliases])
	if !validHTTPMockDigest(digest) || runtimeID != httpMockRuntimeIDFor(sandboxID, digest) || len(aliases) == 0 || !sameStrings(aliases, fixtureAliasesOnly(aliases)) {
		return ErrForeignObject
	}
	for _, alias := range aliases {
		if !httpMockHostPattern.MatchString(alias) {
			return ErrForeignObject
		}
	}
	return nil
}

func verifyHTTPMockContainerIdentity(container containerInspect, sandboxID, runtimeID string) error {
	if err := verifyHTTPMockLabels(container.Config.Labels, sandboxID, runtimeID); err != nil {
		return err
	}
	if container.Config.Image != ImageRef {
		return fmt.Errorf("%w: HTTP mock container does not use the pinned n8n image", ErrForeignObject)
	}
	return nil
}

func validHTTPMockDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func httpMockRuntimeIDFor(sandboxID, configHash string) string {
	return "n8n-httpmock:" + sandboxID + ":" + configHash
}

func httpMockRuntimePattern(sandboxID, value string) bool {
	prefix := "n8n-httpmock:" + sandboxID + ":"
	return strings.HasPrefix(value, prefix) && validHTTPMockDigest(strings.TrimPrefix(value, prefix))
}

func httpMockContainerName(sandboxID string) string {
	return "vrooli-n8n-httpmock-" + strings.ReplaceAll(sandboxID, "-", "")
}

func httpMockConfigPath(sandboxID, digest string) string {
	return "/tmp/.vrooli-http-mock-" + strings.ReplaceAll(sandboxID, "-", "")[:12] + "-" + digest[:12] + ".json"
}

func makeHTTPMockReceipt(sandboxID, runtimeID string, aliases []string, count int, digest string) HTTPMockReceipt {
	return HTTPMockReceipt{SandboxID: sandboxID, CompanionRuntimeID: runtimeID, NetworkAliases: append([]string(nil), aliases...), Port: syntheticHTTPMockPort, Status: "attached", NoEgressVerified: true, FixtureCount: count, ConfigSHA256: digest}
}

func fixtureHosts(fixtures []HTTPMockFixture) []string {
	seen := map[string]struct{}{}
	for _, fixture := range fixtures {
		seen[fixture.Host] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for host := range seen {
		result = append(result, host)
	}
	sort.Strings(result)
	return result
}

func parseHTTPMockAliases(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	sort.Strings(parts)
	return parts
}

func fixtureAliasesOnly(aliases []string) []string {
	copy := append([]string(nil), aliases...)
	sort.Strings(copy)
	unique := copy[:0]
	for _, alias := range copy {
		if len(unique) == 0 || unique[len(unique)-1] != alias {
			unique = append(unique, alias)
		}
	}
	return unique
}

func sameStrings(expected, actual []string) bool {
	if len(expected) != len(actual) {
		return false
	}
	for i := range expected {
		if expected[i] != actual[i] {
			return false
		}
	}
	return true
}

func validActualHTTPMockAliases(expected, actual []string, containerAlias string) bool {
	want := make(map[string]struct{}, len(expected))
	for _, alias := range expected {
		want[alias] = struct{}{}
	}
	got := map[string]struct{}{}
	for _, alias := range actual {
		if alias == containerAlias {
			continue
		}
		if _, allowed := want[alias]; !allowed {
			return false
		}
		got[alias] = struct{}{}
	}
	if len(got) != len(want) {
		return false
	}
	for alias := range want {
		if _, ok := got[alias]; !ok {
			return false
		}
	}
	return true
}

func HTTPMockOutputBound() int { return maxHTTPMockOutputBytes }

// HTTPMockHitsOutputBound is the CLI JSON bound for route-hit receipts.
func HTTPMockHitsOutputBound() int { return maxHTTPMockHitsOutputBytes }
