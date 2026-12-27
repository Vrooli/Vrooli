// Package checkup says whether this computer is ready, and marks it as set up once
// what a person chose is here and works. "Ready" is said in one place only.
package checkup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

const releaseAuthorityReadinessCacheTTL = 15 * time.Second

type integrationRequirement struct {
	Connector string   `json:"connector"`
	Scopes    []string `json:"scopes,omitempty"`
	Purpose   string   `json:"purpose,omitempty"`
	Required  bool     `json:"required,omitempty"`
	Multi     bool     `json:"multi,omitempty"`
}

type releaseAuthorityReadinessCacheState struct {
	sync.Mutex
	root      string
	item      readinessdomain.Item
	status    releaseAuthorityStatus
	available bool
	running   bool
	checkedAt time.Time
}

var releaseAuthorityReadinessCache releaseAuthorityReadinessCacheState

type releaseAuthorityStatus struct {
	Configured       bool   `json:"configured"`
	TrustAnchorMatch bool   `json:"trust_anchor_match"`
	Provider         string `json:"provider"`
}

var ReleaseStatusCommand = func(ctx context.Context, root string) ([]byte, error) {
	command := exec.CommandContext(ctx, "vrooli", "release-authority", "status", "--format", "json")
	command.Dir = root
	return command.Output()
}

func releaseAuthorityReadinessWithStatus(root string) (readinessdomain.Item, releaseAuthorityStatus, bool) {
	if item, status, ok := cachedReleaseAuthorityReadiness(root); ok {
		return item, status, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	item, status, available := readReleaseAuthorityReadiness(ctx, root)
	if available {
		cacheReleaseAuthorityReadiness(root, item, status)
	}
	return item, status, available
}

func releaseAuthorityReadinessWithStatusContext(ctx context.Context, root string) (readinessdomain.Item, releaseAuthorityStatus, bool) {
	if item, status, ok := cachedReleaseAuthorityReadiness(root); ok {
		return item, status, true
	}
	releaseAuthorityReadinessCache.Lock()
	if releaseAuthorityReadinessCache.root == root && releaseAuthorityReadinessCache.running {
		releaseAuthorityReadinessCache.Unlock()
		return releaseAuthorityReadinessPending(), releaseAuthorityStatus{}, false
	}
	releaseAuthorityReadinessCache.root = root
	releaseAuthorityReadinessCache.running = true
	releaseAuthorityReadinessCache.Unlock()
	go func() {
		refreshContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		item, status, available := readReleaseAuthorityReadiness(refreshContext, root)
		releaseAuthorityReadinessCache.Lock()
		releaseAuthorityReadinessCache.running = false
		releaseAuthorityReadinessCache.Unlock()
		if available {
			cacheReleaseAuthorityReadiness(root, item, status)
		}
	}()
	return releaseAuthorityReadinessPending(), releaseAuthorityStatus{}, false
}

func releaseAuthorityReadinessPending() readinessdomain.Item {
	return readinessdomain.Item{
		Name:        "release-authority",
		Category:    "system",
		Status:      "deferred",
		Detail:      "release authority status is being refreshed",
		Remediation: "Retry readiness in a moment to refresh release authority status.",
	}
}

func cachedReleaseAuthorityReadiness(root string) (readinessdomain.Item, releaseAuthorityStatus, bool) {
	now := time.Now()
	releaseAuthorityReadinessCache.Lock()
	if releaseAuthorityReadinessCache.root == root &&
		releaseAuthorityReadinessCache.available &&
		now.Sub(releaseAuthorityReadinessCache.checkedAt) < releaseAuthorityReadinessCacheTTL {
		item := releaseAuthorityReadinessCache.item
		status := releaseAuthorityReadinessCache.status
		releaseAuthorityReadinessCache.Unlock()
		return item, status, true
	}
	releaseAuthorityReadinessCache.Unlock()
	return readinessdomain.Item{}, releaseAuthorityStatus{}, false
}

func cacheReleaseAuthorityReadiness(root string, item readinessdomain.Item, status releaseAuthorityStatus) {
	releaseAuthorityReadinessCache.Lock()
	releaseAuthorityReadinessCache.root = root
	releaseAuthorityReadinessCache.item = item
	releaseAuthorityReadinessCache.status = status
	releaseAuthorityReadinessCache.available = true
	releaseAuthorityReadinessCache.running = false
	releaseAuthorityReadinessCache.checkedAt = time.Now()
	releaseAuthorityReadinessCache.Unlock()
}

func readReleaseAuthorityReadiness(ctx context.Context, root string) (readinessdomain.Item, releaseAuthorityStatus, bool) {
	item := readinessdomain.Item{
		Name:        "release-authority",
		Category:    "system",
		Status:      "unsupported",
		Detail:      "release authority status is unavailable",
		Remediation: "Run `vrooli release-authority init` after the native secure store is available.",
	}
	output, err := ReleaseStatusCommand(ctx, root)
	if err != nil {
		return item, releaseAuthorityStatus{}, false
	}
	var status releaseAuthorityStatus
	if err := json.Unmarshal(output, &status); err != nil {
		item.Detail = "release authority returned an invalid status response"
		return item, releaseAuthorityStatus{}, false
	}
	if !status.Configured {
		item.Status = "missing"
		item.Detail = "no managed release key is configured"
	} else if !status.TrustAnchorMatch {
		item.Status = "degraded"
		item.Detail = "managed release key exists but the repository trust anchor is not synchronized"
		item.Remediation = "Run `vrooli release-authority init --replace-trust-anchor` after reviewing the trust-root change."
	} else {
		item.Status = "ready"
		item.Detail = "managed release key and repository trust anchor are synchronized"
		item.Remediation = ""
	}
	return item, status, true
}

func loadIntegrationReadiness(path, owner string) ([]readinessdomain.Item, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var manifest struct {
		Integrations []integrationRequirement `json:"integrations"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode %s integration declarations: %w", owner, err)
	}
	items := make([]readinessdomain.Item, 0, len(manifest.Integrations))
	for _, integration := range manifest.Integrations {
		connector := strings.TrimSpace(integration.Connector)
		if connector == "" {
			return nil, fmt.Errorf("%s declares an integration without a connector", owner)
		}
		name := owner + "/" + connector
		detail := "Onboarding does not bind this declaration to an Integration Hub connection."
		if integration.Purpose != "" {
			detail = integration.Purpose + " Onboarding does not bind this declaration to an Integration Hub connection."
		}
		if len(integration.Scopes) > 0 {
			detail += " Requested scopes: " + strings.Join(integration.Scopes, ", ") + "."
		}
		if integration.Multi {
			detail += " Multiple connections may be bound."
		}
		items = append(items, readinessdomain.Item{
			Name:        name,
			Category:    "integration",
			Status:      "deferred",
			Detail:      detail,
			Remediation: "Check the integration contract for current Hub support; Onboarding does not bind declared connections.",
			Required:    integration.Required,
		})
	}
	return items, nil
}

// Readiness computes the whole readiness verdict.
//
// It is a function rather than handler-local code because the completion gate
// needs the same verdict the operator sees. Computed on two
// ways, the screen and the mark would disagree.
func Readiness(ctx context.Context, target string) (readinessdomain.Response, error) {
	// One probe per request, before any credential status is read, so a store
	// unlocked after this process started is observed on this request rather
	// than after a restart.
	keystore.Recheck()
	models, err := installation.ChosenApps()
	if err != nil {
		return readinessdomain.Response{}, err
	}
	root, err := installation.Catalog()
	if err != nil {
		return readinessdomain.Response{}, err
	}
	closure, err := installation.ClosureOfChosen(root, models)
	if err != nil {
		return readinessdomain.Response{}, err
	}
	// These checks are independent of the descriptor projection and each other.
	// Start them before the credential probes so a slow native store or doctor
	// cannot add its timeout after the credential inventory has finished.
	probeCtx, probeCancel := context.WithCancel(ctx)
	defer probeCancel()
	releaseCh := make(chan struct {
		item               readinessdomain.Item
		authority          releaseAuthorityStatus
		authorityAvailable bool
	}, 1)
	go func() {
		releaseCtx, cancel := context.WithTimeout(probeCtx, 2*time.Second)
		defer cancel()
		item, authority, available := releaseAuthorityReadinessWithStatusContext(releaseCtx, root)
		releaseCh <- struct {
			item               readinessdomain.Item
			authority          releaseAuthorityStatus
			authorityAvailable bool
		}{item: item, authority: authority, authorityAvailable: available}
	}()
	type credentialResult struct {
		items []readinessdomain.Credential
		err   error
	}
	credentialCh := make(chan credentialResult, 1)
	go func() {
		items, credentialErr := keystore.CheckAll(probeCtx, closure)
		credentialCh <- credentialResult{items: items, err: credentialErr}
	}()
	response := readinessdomain.Response{Target: strings.TrimSpace(target), Scenarios: make([]string, 0, len(models)), Credentials: []readinessdomain.Credential{}, Hosts: []readinessdomain.Host{}, Integrations: []readinessdomain.Item{}, Recovery: readinessdomain.Recovery{Uncovered: []string{}, RequiredAbsent: []string{}, RequiredAbsentDetails: []readinessdomain.RecoveryGap{}, RootCopyIssues: []string{}}, Blockers: []readinessdomain.CompletionBlocker{}, Degraded: []readinessdomain.CompletionBlocker{}, CheckedAt: installation.Now().UTC().Format(time.RFC3339), ExpiresAt: installation.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339)}
	for _, model := range models {
		response.Scenarios = append(response.Scenarios, model.Name)
		integrationItems, integrationErr := loadIntegrationReadiness(filepath.Join(root, "scenarios", model.Name, ".vrooli", "service.json"), model.Name)
		if integrationErr != nil {
			return readinessdomain.Response{}, integrationErr
		}
		response.Integrations = append(response.Integrations, integrationItems...)
	}
	for _, member := range closure.Resources {
		resource := member.Name
		response.Resources = append(response.Resources, resource)
		integrationItems, integrationErr := loadIntegrationReadiness(filepath.Join(root, "resources", resource, "resource.json"), resource)
		if integrationErr != nil {
			return readinessdomain.Response{}, integrationErr
		}
		response.Integrations = append(response.Integrations, integrationItems...)
	}
	sort.Strings(response.Scenarios)
	sort.Strings(response.Resources)
	sort.Slice(response.Integrations, func(i, j int) bool {
		return response.Integrations[i].Name < response.Integrations[j].Name
	})
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return readinessdomain.Response{}, err
	}
	response.ConfigurationRevision = strings.TrimSpace(state.UpdatedAt)
	if response.ConfigurationRevision == "" {
		response.ConfigurationRevision = strings.TrimSpace(state.Version)
	}
	allModels, err := installation.Apps()
	if err != nil {
		return readinessdomain.Response{}, err
	}
	hostModels, err := installation.AppsThatStart(root, allModels, state)
	if err != nil {
		return readinessdomain.Response{}, err
	}
	hosts, err := hostcheck.For(root, state, hostModels)
	if err != nil {
		return readinessdomain.Response{}, err
	}
	response.Hosts = append(response.Hosts, hostcheck.Inspect(root, hosts)...)
	// Credential delivery is only finishable when the node's own authority can
	// accept a value. Keep this as a named host fact so a locked login
	// collection is actionable rather than being misreported as a generic
	// credential question.
	storeFact := keystore.CheckStore(probeCtx)
	response.Hosts = append(response.Hosts, storeFact)
	credentials := <-credentialCh
	if credentials.err != nil {
		return readinessdomain.Response{}, credentials.err
	}
	response.Credentials = credentials.items
	keystore.Sort(response.Credentials)
	sort.Slice(response.Hosts, func(i, j int) bool {
		return response.Hosts[i].Kind+response.Hosts[i].Name < response.Hosts[j].Kind+response.Hosts[j].Name
	})
	doctorOutput, doctorPending, doctorErr := keystore.Diagnosis(probeCtx, root)
	response.StillChecking = doctorPending
	if doctorPending {
		response.Blockers = append(response.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "recovery",
			Name:        "credential-diagnosis",
			Reason:      "credential recovery coverage is still being verified",
			Remediation: "Retry readiness in a moment to refresh recovery coverage.",
			NotKnown:    true,
		})
	} else if doctorErr != nil {
		response.Blockers = append(response.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "recovery",
			Name:        "credential-diagnosis",
			Reason:      "credential recovery coverage could not be verified",
			Remediation: "Retry readiness; if the condition persists, run `vrooli credentials doctor` and resolve the reported provider condition.",
			NotKnown:    true,
		})
	} else if !json.Valid(doctorOutput) {
		response.Blockers = append(response.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "recovery",
			Name:        "credential-diagnosis",
			Reason:      "credential recovery returned an invalid diagnosis",
			Remediation: "Retry readiness; if the condition persists, run `vrooli credentials doctor` and resolve the reported provider condition.",
			NotKnown:    true,
		})
	} else {
		response.CredentialDiagnosis = append(response.CredentialDiagnosis[:0], doctorOutput...)
		var diagnosis keystore.DiagnosisAnswer
		if json.Unmarshal(doctorOutput, &diagnosis) == nil {
			response.Recovery = diagnosis.Recovery
			if response.Recovery.Uncovered == nil {
				response.Recovery.Uncovered = []string{}
			}
			if response.Recovery.RequiredAbsent == nil {
				response.Recovery.RequiredAbsent = []string{}
			}
			if response.Recovery.RequiredAbsentDetails == nil {
				response.Recovery.RequiredAbsentDetails = []readinessdomain.RecoveryGap{}
			}
			if response.Recovery.RootCopyIssues == nil {
				response.Recovery.RootCopyIssues = []string{}
			}
		}
	}
	release := <-releaseCh
	if release.authorityAvailable {
		response.ManagedKeyConfigured = release.authority.Configured
		response.TrustAnchorMatch = release.authority.TrustAnchorMatch
	}
	response.Integrations = append(response.Integrations, release.item)
	assessment := Assess(response)
	response.Status = verdict(response, assessment)
	response.Blockers = assessment.Blockers
	response.Degraded = assessment.Degraded
	return response, nil
}
