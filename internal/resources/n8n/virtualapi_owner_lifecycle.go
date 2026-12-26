package n8n

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/resources/n8n/virtualapi"
)

func (o *Owner) StopVirtualAPI(ctx context.Context, sandboxID, runtimeID string) (VirtualAPIReceipt, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return VirtualAPIReceipt{}, err
	}
	name := virtualAPIContainerName(canonical)
	container, found, err := o.inspectContainer(ctx, name)
	if err != nil || !found {
		return VirtualAPIReceipt{SandboxID: canonical, CompanionRuntimeID: runtimeID, Status: "stopped"}, err
	}
	profileFingerprint := container.Config.Labels[labelHTTPMockConfigHash]
	if !validSHA256(profileFingerprint) || runtimeID != virtualAPIRuntimeIDFor(canonical, profileFingerprint) {
		return VirtualAPIReceipt{}, ErrForeignObject
	}
	if err := verifyVirtualAPIIdentity(container, canonical, runtimeID, profileFingerprint, parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])); err != nil {
		return VirtualAPIReceipt{}, err
	}
	if err := o.verifyVirtualAPINetworks(ctx, canonical, container, parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])); err != nil {
		if orphanErr := verifyOrphanedHTTPMock(container); orphanErr != nil {
			return VirtualAPIReceipt{}, err
		}
	}
	if container.State.Running {
		if _, err := o.runner().Run(ctx, "stop", "--time", "5", container.ID); err != nil {
			return VirtualAPIReceipt{}, fmt.Errorf("stop task virtual API companion: %w", err)
		}
	}
	if _, err := o.runner().Run(ctx, "rm", "--volumes", container.ID); err != nil && !isNotFound(err) {
		return VirtualAPIReceipt{}, fmt.Errorf("remove task virtual API companion: %w", err)
	}
	return VirtualAPIReceipt{SandboxID: canonical, CompanionRuntimeID: runtimeID, Status: "stopped"}, nil
}

// ReadVirtualAPIHits returns the private companion's content-free counters.
// It never reads or exposes request headers or bodies.
func (o *Owner) ReadVirtualAPIHits(ctx context.Context, sandboxID, runtimeID string) (VirtualAPIHitsReceipt, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return VirtualAPIHitsReceipt{}, err
	}
	container, found, err := o.inspectContainer(ctx, virtualAPIContainerName(canonical))
	if err != nil {
		return VirtualAPIHitsReceipt{}, err
	}
	if !found || !container.State.Running {
		return VirtualAPIHitsReceipt{}, errors.New("owned virtual API companion is not running")
	}
	profileFingerprint := container.Config.Labels[labelHTTPMockConfigHash]
	aliases := parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])
	if !validSHA256(profileFingerprint) || runtimeID != virtualAPIRuntimeIDFor(canonical, profileFingerprint) {
		return VirtualAPIHitsReceipt{}, ErrForeignObject
	}
	if err := verifyVirtualAPIIdentity(container, canonical, runtimeID, profileFingerprint, aliases); err != nil {
		return VirtualAPIHitsReceipt{}, err
	}
	if err := o.verifyVirtualAPINetworks(ctx, canonical, container, aliases); err != nil {
		return VirtualAPIHitsReceipt{}, err
	}
	quiet, ok := o.runner().(quietCommandRunner)
	if !ok {
		return VirtualAPIHitsReceipt{}, errors.New("Docker runner cannot guarantee bounded virtual API receipt output")
	}
	output, exceeded, err := quiet.RunStdoutLimitQuiet(ctx, maxVirtualAPIHitsBytes, "exec", "--user", "node", container.ID, "node", "-e", virtualAPIHitsReaderProgram)
	if err != nil || exceeded {
		return VirtualAPIHitsReceipt{}, errors.New("read virtual API route counters failed or exceeded the receipt bound")
	}
	var stored struct {
		Version int                  `json:"version"`
		Total   uint64               `json:"total"`
		Routes  []VirtualAPIRouteHit `json:"routes"`
	}
	uniqueDecoder := json.NewDecoder(strings.NewReader(string(output)))
	if err := checkUniqueJSONValue(uniqueDecoder); err != nil {
		return VirtualAPIHitsReceipt{}, errors.New("virtual API route-counter receipt is invalid")
	}
	if _, err := uniqueDecoder.Token(); err != io.EOF {
		return VirtualAPIHitsReceipt{}, errors.New("virtual API route-counter receipt contains trailing data")
	}
	decoder := json.NewDecoder(strings.NewReader(string(output)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&stored); err != nil || stored.Version != 1 || len(stored.Routes) == 0 || len(stored.Routes) > virtualapi.MaxRoutes {
		return VirtualAPIHitsReceipt{}, errors.New("virtual API route-counter receipt is invalid")
	}
	allowedHosts := map[string]bool{}
	for _, host := range aliases {
		allowedHosts[host] = true
	}
	seen := map[string]bool{}
	var total uint64
	for _, route := range stored.Routes {
		key := route.Method + " " + route.Host + route.Path + "?" + route.QuerySHA256
		if !allowedHosts[route.Host] || !validVirtualAPIMethod(route.Method) || route.Path == "" || route.Path[0] != '/' || !validSHA256(route.QuerySHA256) || seen[key] || ^uint64(0)-total < route.Count {
			return VirtualAPIHitsReceipt{}, errors.New("virtual API route-counter identity or total is invalid")
		}
		seen[key] = true
		total += route.Count
	}
	if total != stored.Total {
		return VirtualAPIHitsReceipt{}, errors.New("virtual API route-counter total does not match its route counts")
	}
	sort.Slice(stored.Routes, func(i, j int) bool {
		a, b := stored.Routes[i], stored.Routes[j]
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.QuerySHA256 < b.QuerySHA256
	})
	return VirtualAPIHitsReceipt{SandboxID: canonical, CompanionRuntimeID: runtimeID, Status: "running", TotalHits: total, Routes: stored.Routes}, nil
}

func validVirtualAPIMethod(method string) bool {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return true
	default:
		return false
	}
}

func (o *Owner) cleanupVirtualAPIByName(ctx context.Context, sandboxID, runtimeID, configHash, name string) error {
	container, found, err := o.inspectContainer(ctx, name)
	if err != nil || !found {
		return err
	}
	if err := verifyVirtualAPIIdentity(container, sandboxID, runtimeID, configHash, parseHTTPMockAliases(container.Config.Labels[labelHTTPMockAliases])); err != nil {
		return err
	}
	if container.State.Running {
		if _, err := o.runner().Run(ctx, "stop", "--time", "3", container.ID); err != nil {
			return err
		}
	}
	_, err = o.runner().Run(ctx, "rm", "--volumes", container.ID)
	if err != nil && !isNotFound(err) {
		return err
	}
	return nil
}

func verifyVirtualAPIIdentity(container containerInspect, sandboxID, runtimeID, configHash string, aliases []string) error {
	labels := container.Config.Labels
	if labels[labelSandboxID] != sandboxID || labels[labelRuntimeID] != runtimeID || labels[labelSandboxOwner] != sandboxID || labels[labelSandboxRunID] != runtimeID || labels[labelSandboxDecl] != "true" || labels[labelCompanionResource] != virtualAPIContainerResource || labels[labelObjectKind] != virtualAPIContainerKind || labels[labelHTTPMockConfigHash] != configHash || !sameStrings(aliases, sortedUniqueHosts(aliases)) {
		return ErrForeignObject
	}
	return nil
}

func makeVirtualAPIReceipt(sandboxID, runtimeID string, gatewayReceipt virtualapi.Receipt, routeCount int) VirtualAPIReceipt {
	return VirtualAPIReceipt{SandboxID: sandboxID, CompanionRuntimeID: runtimeID, Aliases: append([]string(nil), gatewayReceipt.Aliases...), Port: gatewayReceipt.Port, ProfileFingerprint: gatewayReceipt.ProfileFingerprint, CAFingerprint: gatewayReceipt.CAFingerprint, RouteCount: routeCount, NoEgressVerified: true, Status: "attached"}
}

func virtualAPIRuntimeIDFor(sandboxID, profileFingerprint string) string {
	digest := sha256.Sum256([]byte("vrooli-n8n-virtualapi-v1\x00" + sandboxID + "\x00" + profileFingerprint))
	return "virtualapi:" + hex.EncodeToString(digest[:12])
}

func virtualAPIContainerName(sandboxID string) string {
	return "vrooli-n8n-virtualapi-" + strings.ReplaceAll(sandboxID, "-", "")
}

func sortedUniqueHosts(hosts []string) []string {
	out := append([]string(nil), hosts...)
	sort.Strings(out)
	unique := out[:0]
	for _, host := range out {
		if net.ParseIP(host) != nil || strings.ContainsAny(host, "/:@*%\\") || host == "" || strings.TrimSpace(host) != host {
			return nil
		}
		if len(unique) == 0 || unique[len(unique)-1] != host {
			unique = append(unique, host)
		}
	}
	return unique
}

func validSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func objectNamesValue(sandboxID string) string {
	containerName, _ := objectNames(sandboxID)
	return containerName
}
