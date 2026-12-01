package n8n

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func syntheticCredentialTypeForNode(nodeType string, parameters map[string]any) string {
	switch nodeType {
	case "n8n-nodes-base.gmail":
		return "gmailOAuth2"
	case "n8n-nodes-base.googleSheets":
		return "googleSheetsOAuth2Api"
	case "n8n-nodes-base.googleSheetsTrigger":
		return "googleSheetsTriggerOAuth2Api"
	case "n8n-nodes-base.gitlab":
		if authentication, _ := parameters["authentication"].(string); authentication == "oAuth2" {
			return "gitlabOAuth2Api"
		}
		return "gitlabApi"
	case "n8n-nodes-base.n8n":
		return "n8nApi"
	case "n8n-nodes-base.notion":
		return "notionApi"
	case "n8n-nodes-base.slack":
		return "slackApi"
	case "n8n-nodes-base.telegram":
		return "telegramApi"
	case "n8n-nodes-base.discord":
		if authentication, _ := parameters["authentication"].(string); authentication == "webhook" {
			return "discordWebhookApi"
		}
		return ""
	case "@n8n/n8n-nodes-langchain.lmChatOpenAi", "@n8n/n8n-nodes-langchain.embeddingsOpenAi":
		return "openAiApi"
	case "@n8n/n8n-nodes-langchain.vectorStorePinecone":
		return "pineconeApi"
	default:
		return ""
	}
}

func syntheticGoogleOAuthProfile(inertValue, scope string) map[string]any {
	return syntheticGenericOAuthProfile(inertValue, "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", scope)
}

func syntheticGenericOAuthProfile(inertValue, authURL, tokenURL, scope string) map[string]any {
	return map[string]any{
		"grantType": "authorizationCode", "authUrl": authURL, "accessTokenUrl": tokenURL,
		"clientId": inertValue, "clientSecret": inertValue, "scope": scope, "authentication": "body",
		"oauthTokenData": map[string]any{"access_token": inertValue, "refresh_token": inertValue, "token_type": "Bearer", "expires_in": 3600},
	}
}

func syntheticCredentialID(sandboxID, runtimeID, credentialType, sourceID, sourceName string) string {
	identity := sourceID
	if identity == "" {
		identity = "name:" + sourceName
	}
	digest := sha256.Sum256([]byte("vrooli-n8n-credential-v1\x00" + sandboxID + "\x00" + runtimeID + "\x00" + credentialType + "\x00" + identity))
	return hex.EncodeToString(digest[:10])
}

func rejectSensitiveWorkflowFields(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			normalized := strings.ToLower(strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, key))
			for _, sensitive := range []string{"credential", "authorization", "password", "secret", "token", "apikey", "cookie", "privatekey"} {
				if strings.Contains(normalized, sensitive) {
					return fmt.Errorf("synthetic workflow contains sensitive field %q", key)
				}
			}
			if err := rejectSensitiveWorkflowFields(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range typed {
			if err := rejectSensitiveWorkflowFields(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func (o *Owner) AttachCompanion(ctx context.Context, sandboxID, runtimeID, companionRuntimeID string) (CompanionLink, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return CompanionLink{}, err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return CompanionLink{}, ErrForeignObject
	}
	if !companionRuntimePattern.MatchString(companionRuntimeID) {
		return CompanionLink{}, fmt.Errorf("invalid companion runtime ID")
	}
	_, networkName := objectNames(canonical)
	if _, found, err := o.inspectNetwork(ctx, networkName, canonical, runtimeID); err != nil {
		return CompanionLink{}, err
	} else if !found {
		return CompanionLink{}, fmt.Errorf("n8n task runtime is not running")
	}
	containerName, _ := objectNames(canonical)
	n8nContainer, found, err := o.inspectContainer(ctx, containerName)
	if err != nil || !found || !n8nContainer.State.Running {
		if err != nil {
			return CompanionLink{}, err
		}
		return CompanionLink{}, fmt.Errorf("n8n task runtime is not running")
	}
	if err := verifyN8nLabels(n8nContainer.Config.Labels, canonical, runtimeID, "container"); err != nil {
		return CompanionLink{}, err
	}
	if _, err := o.runtimeFromContainer(ctx, canonical, runtimeID, n8nContainer); err != nil {
		return CompanionLink{}, err
	}
	containerID, labels, err := o.findCompanion(ctx, canonical, companionRuntimeID)
	if err != nil {
		return CompanionLink{}, err
	}
	if labels[labelSandboxDecl] != "true" {
		return CompanionLink{}, ErrCompanionDenied
	}
	companion, err := o.inspectContainerByID(ctx, containerID)
	if err != nil {
		return CompanionLink{}, err
	}
	for attachedNetwork := range companion.NetworkSettings.Networks {
		if attachedNetwork != networkName && attachedNetwork != "none" {
			return CompanionLink{}, fmt.Errorf("%w: companion %s has additional network attachment %q; isolate it before attach", ErrCompanionDenied, companionRuntimeID, attachedNetwork)
		}
	}
	alias := companionAlias(canonical, companionRuntimeID)
	if _, err := o.runner().Run(ctx, "network", "connect", "--alias", alias, networkName, containerID); err != nil {
		// Docker reports already-connected as an error. Treat it as idempotent
		// only after an inspect confirms the expected endpoint alias.
		companion, inspectErr := o.inspectContainerByID(ctx, containerID)
		networkState := companion.NetworkSettings.Networks[networkName]
		if inspectErr != nil || !slices.Contains(networkState.Aliases, alias) {
			return CompanionLink{}, fmt.Errorf("attach declared companion to private n8n network: %w", err)
		}
	}
	return CompanionLink{SandboxID: canonical, RuntimeID: runtimeID, CompanionRuntimeID: companionRuntimeID, NetworkAlias: alias, Status: "attached"}, nil
}

func (o *Owner) DetachCompanion(ctx context.Context, sandboxID, runtimeID, companionRuntimeID string) (CompanionLink, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return CompanionLink{}, err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return CompanionLink{}, ErrForeignObject
	}
	if !companionRuntimePattern.MatchString(companionRuntimeID) {
		return CompanionLink{}, fmt.Errorf("invalid companion runtime ID")
	}
	_, networkName := objectNames(canonical)
	if _, found, err := o.inspectNetwork(ctx, networkName, canonical, runtimeID); err != nil {
		return CompanionLink{}, err
	} else if !found {
		return CompanionLink{SandboxID: canonical, RuntimeID: runtimeID, CompanionRuntimeID: companionRuntimeID, Status: "detached"}, nil
	}
	containerID, labels, err := o.findCompanion(ctx, canonical, companionRuntimeID)
	if err != nil {
		if errors.Is(err, errCompanionMissing) {
			return CompanionLink{SandboxID: canonical, RuntimeID: runtimeID, CompanionRuntimeID: companionRuntimeID, Status: "detached"}, nil
		}
		return CompanionLink{}, err
	}
	if labels[labelSandboxDecl] != "true" {
		return CompanionLink{}, ErrCompanionDenied
	}
	container, err := o.inspectContainerByID(ctx, containerID)
	if err != nil {
		return CompanionLink{}, err
	}
	if container.Config.Labels[labelSandboxOwner] != canonical || container.Config.Labels[labelSandboxRunID] != companionRuntimeID || container.Config.Labels[labelSandboxDecl] != "true" {
		return CompanionLink{}, ErrForeignObject
	}
	if _, attached := container.NetworkSettings.Networks[networkName]; !attached {
		return CompanionLink{SandboxID: canonical, RuntimeID: runtimeID, CompanionRuntimeID: companionRuntimeID, Status: "detached"}, nil
	}
	if _, err := o.runner().Run(ctx, "network", "disconnect", networkName, containerID); err != nil && !isNotFound(err) {
		return CompanionLink{}, fmt.Errorf("detach companion from private n8n network: %w", err)
	}
	return CompanionLink{SandboxID: canonical, RuntimeID: runtimeID, CompanionRuntimeID: companionRuntimeID, NetworkAlias: companionAlias(canonical, companionRuntimeID), Status: "detached"}, nil
}

// StartSyntheticPostgres creates the one supported synthetic DB companion for
// a Sandbox. It never pulls: the exact digest must already be present. The
// caller may echo the fixed profile metadata, but cannot select an image,
// command, network, mount, password, or runtime identity.
func (o *Owner) StartSyntheticPostgres(ctx context.Context, sandboxID, name, version, database string) (SyntheticPostgresReceipt, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	if name != SyntheticPostgresName || version != SyntheticPostgresVersion || database != SyntheticPostgresDB {
		return SyntheticPostgresReceipt{}, fmt.Errorf("unsupported synthetic Postgres profile")
	}
	runtimeID := postgresRuntimeIDFor(canonical)
	containerName := postgresContainerName(canonical)
	if _, err := o.dockerRoot(ctx); err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	if _, err := o.runner().Run(ctx, "image", "inspect", SyntheticPostgresImage); err != nil {
		if isNotFound(err) {
			return SyntheticPostgresReceipt{}, fmt.Errorf("synthetic Postgres image is not installed; owner never pulls companion images")
		}
		return SyntheticPostgresReceipt{}, fmt.Errorf("inspect pinned synthetic Postgres image: %w", err)
	}
	container, found, err := o.inspectContainer(ctx, containerName)
	if err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	_, taskNetwork := objectNames(canonical)
	if found {
		if err := verifyPostgresLabels(container.Config.Labels, canonical, runtimeID); err != nil {
			return SyntheticPostgresReceipt{}, err
		}
		if err := o.verifySyntheticPostgresNetworks(ctx, canonical, container); err != nil {
			return SyntheticPostgresReceipt{}, err
		}
		if !container.State.Running {
			if _, err := o.runner().Run(ctx, "start", containerName); err != nil {
				return SyntheticPostgresReceipt{}, fmt.Errorf("start owned synthetic Postgres companion: %w", err)
			}
			container, err = o.inspectContainerByID(ctx, container.ID)
			if err != nil {
				return SyntheticPostgresReceipt{}, err
			}
		}
	} else {
		args := []string{"run", "--detach", "--name", containerName, "--network", "none", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--pids-limit", "128", "--memory", "512m", "--memory-swap", "512m", "--cpus", "1", "--tmpfs", "/var/lib/postgresql/data:rw,noexec,nosuid,nodev,size=256m,uid=70,gid=70,mode=0700", "--tmpfs", "/var/run/postgresql:rw,noexec,nosuid,nodev,size=16m,uid=70,gid=70,mode=0700", "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=16m,uid=70,gid=70,mode=0700", "--label", labelCompanionResource + "=n8n-postgres", "--label", labelSandboxOwner + "=" + canonical, "--label", labelSandboxRunID + "=" + runtimeID, "--label", labelSandboxDecl + "=true", "--env", "POSTGRES_USER=synthetic", "--env", "POSTGRES_PASSWORD=vrooli-workflow-rehearsal-only", "--env", "POSTGRES_DB=" + SyntheticPostgresDB, SyntheticPostgresImage}
		if _, err := o.runner().Run(ctx, args...); err != nil {
			cleanupErr := o.removePartialPostgres(context.Background(), canonical, runtimeID, containerName)
			return SyntheticPostgresReceipt{}, errors.Join(fmt.Errorf("create isolated synthetic Postgres companion: %w", err), cleanupErr)
		}
		container, found, err = o.inspectContainer(ctx, containerName)
		if err != nil || !found {
			cleanupErr := o.removePartialPostgres(context.Background(), canonical, runtimeID, containerName)
			if err == nil {
				err = fmt.Errorf("created synthetic Postgres companion cannot be inspected")
			}
			return SyntheticPostgresReceipt{}, errors.Join(err, cleanupErr)
		}
		if err := verifyPostgresLabels(container.Config.Labels, canonical, runtimeID); err != nil {
			return SyntheticPostgresReceipt{}, err
		}
	}
	if !container.State.Running {
		return SyntheticPostgresReceipt{}, fmt.Errorf("synthetic Postgres companion is not running")
	}
	if err := verifySyntheticPostgresTmpfs(container); err != nil {
		cleanupErr := o.removePartialPostgres(context.Background(), canonical, runtimeID, containerName)
		return SyntheticPostgresReceipt{}, errors.Join(err, cleanupErr)
	}
	if err := o.verifySyntheticPostgresNetworks(ctx, canonical, container); err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	if _, err := o.runner().Run(ctx, "exec", container.ID, "pg_isready", "-U", "synthetic", "-d", SyntheticPostgresDB); err != nil {
		cleanupErr := o.removePartialPostgres(context.Background(), canonical, runtimeID, containerName)
		return SyntheticPostgresReceipt{}, errors.Join(fmt.Errorf("synthetic Postgres is not ready: %w", err), cleanupErr)
	}
	link, err := o.AttachCompanion(ctx, canonical, runtimeIDFor(canonical), runtimeID)
	if err != nil {
		cleanupErr := o.removePartialPostgres(context.Background(), canonical, runtimeID, containerName)
		return SyntheticPostgresReceipt{}, errors.Join(err, cleanupErr)
	}
	container, err = o.inspectContainerByID(ctx, container.ID)
	if err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	if err := verifyPostgresLabels(container.Config.Labels, canonical, runtimeID); err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	if err := verifyNoEgressExceptTask(container, taskNetwork); err != nil {
		return SyntheticPostgresReceipt{}, err
	}
	return SyntheticPostgresReceipt{SandboxID: canonical, CompanionRuntimeID: runtimeID, NetworkAlias: link.NetworkAlias, Status: "attached", NoEgressVerified: true}, nil
}

type SyntheticPostgresReceipt struct {
	SandboxID          string `json:"sandboxId"`
	CompanionRuntimeID string `json:"companionRuntimeId"`
	NetworkAlias       string `json:"networkAlias"`
	Status             string `json:"status"`
	NoEgressVerified   bool   `json:"noEgressVerified"`
}

// StopSyntheticPostgres detaches and removes only the deterministic container
// whose labels attest the requested Sandbox. The owner never removes volumes
// or networks for this companion.
func (o *Owner) StopSyntheticPostgres(ctx context.Context, sandboxID, companionRuntimeID string) error {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return err
	}
	if companionRuntimeID != postgresRuntimeIDFor(canonical) {
		return ErrForeignObject
	}
	containerName := postgresContainerName(canonical)
	container, found, err := o.inspectContainer(ctx, containerName)
	if err != nil || !found {
		return err
	}
	if err := verifyPostgresLabels(container.Config.Labels, canonical, companionRuntimeID); err != nil {
		return err
	}
	if err := o.verifySyntheticPostgresNetworks(ctx, canonical, container); err != nil {
		return err
	}
	if _, err := o.DetachCompanion(ctx, canonical, runtimeIDFor(canonical), companionRuntimeID); err != nil {
		return err
	}
	container, found, err = o.inspectContainer(ctx, containerName)
	if err != nil || !found {
		return err
	}
	if err := verifyPostgresLabels(container.Config.Labels, canonical, companionRuntimeID); err != nil {
		return err
	}
	if err := verifyNoEgressExceptTask(container, "none"); err != nil {
		return err
	}
	if container.State.Running {
		if _, err := o.runner().Run(ctx, "stop", "--time", "5", container.ID); err != nil {
			return fmt.Errorf("stop owned synthetic Postgres companion: %w", err)
		}
	}
	container, found, err = o.inspectContainer(ctx, containerName)
	if err != nil || !found {
		return err
	}
	if err := verifyPostgresLabels(container.Config.Labels, canonical, companionRuntimeID); err != nil {
		return err
	}
	if _, err := o.runner().Run(ctx, "rm", "--volumes", container.ID); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove owned synthetic Postgres companion: %w", err)
	}
	return nil
}

func (o *Owner) removePartialPostgres(ctx context.Context, sandboxID, runtimeID, name string) error {
	container, found, err := o.inspectContainer(ctx, name)
	if err != nil || !found {
		return err
	}
	if err := verifyPostgresLabels(container.Config.Labels, sandboxID, runtimeID); err != nil {
		return err
	}
	_, taskNetwork := objectNames(sandboxID)
	if err := verifyNoEgressExceptTask(container, taskNetwork); err != nil {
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
	if err := verifyPostgresLabels(container.Config.Labels, sandboxID, runtimeID); err != nil {
		return err
	}
	_, err = o.runner().Run(ctx, "rm", "--volumes", container.ID)
	return err
}

func (o *Owner) verifySyntheticPostgresNetworks(ctx context.Context, sandboxID string, container containerInspect) error {
	_, taskNetwork := objectNames(sandboxID)
	for network := range container.NetworkSettings.Networks {
		if network != "none" && network != taskNetwork {
			return fmt.Errorf("%w: synthetic Postgres has egress-capable network attachment %q", ErrCompanionDenied, network)
		}
		if network == taskNetwork {
			if _, found, err := o.inspectNetwork(ctx, taskNetwork, sandboxID, runtimeIDFor(sandboxID)); err != nil {
				return err
			} else if !found {
				return fmt.Errorf("synthetic Postgres task network is missing")
			}
		}
	}
	if len(container.NetworkSettings.Networks) == 0 {
		return fmt.Errorf("synthetic Postgres has no verified network attachment")
	}
	return nil
}

func (o *Owner) Stop(ctx context.Context, sandboxID, runtimeID string) (StopResult, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return StopResult{}, err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return StopResult{}, ErrForeignObject
	}
	containerName, networkName := objectNames(canonical)
	result := StopResult{SandboxID: canonical, RuntimeID: runtimeID, Status: "stopped"}
	container, found, err := o.inspectContainer(ctx, containerName)
	if err != nil {
		return result, err
	}
	if found {
		if err := verifyN8nLabels(container.Config.Labels, canonical, runtimeID, "container"); err != nil {
			return result, err
		}
		if container.State.Running {
			if _, err := o.runner().Run(ctx, "stop", "--time", strconv.Itoa(containerStopWait), containerName); err != nil {
				stopped, found, inspectErr := o.inspectContainer(ctx, containerName)
				if inspectErr != nil || (found && stopped.State.Running) {
					return result, errors.Join(fmt.Errorf("stop owned n8n container: %w", err), inspectErr)
				}
			}
		}
		if _, err := o.runner().Run(ctx, "rm", containerName); err != nil && !isNotFound(err) {
			return result, fmt.Errorf("remove owned n8n container: %w", err)
		}
	}
	network, found, err := o.inspectNetwork(ctx, networkName, canonical, runtimeID)
	if err != nil {
		return result, err
	}
	if !found {
		return result, nil
	}
	for containerID := range network.Containers {
		container, err := o.inspectContainerByID(ctx, containerID)
		if err != nil {
			result.Retained = append(result.Retained, "network:"+networkName)
			return result, fmt.Errorf("inspect attached container before cleanup: %w", err)
		}
		labels := container.Config.Labels
		if labels[labelResource] == "n8n" && labels[labelSandboxID] == canonical && labels[labelRuntimeID] == runtimeID {
			// A failed `docker rm` can leave a stopped owner container attached.
			if _, err := o.runner().Run(ctx, "network", "disconnect", networkName, containerID); err != nil && !isNotFound(err) {
				result.Retained = append(result.Retained, "network:"+networkName)
				return result, fmt.Errorf("disconnect owned n8n container: %w", err)
			}
			continue
		}
		if labels[labelSandboxOwner] != canonical || labels[labelSandboxRunID] == "" || labels[labelSandboxDecl] != "true" {
			result.Retained = append(result.Retained, "network:"+networkName, "container:"+containerID)
			return result, fmt.Errorf("%w: network %s has an unattested attachment", ErrForeignObject, networkName)
		}
		if _, err := o.runner().Run(ctx, "network", "disconnect", networkName, containerID); err != nil && !isNotFound(err) {
			result.Retained = append(result.Retained, "network:"+networkName)
			return result, fmt.Errorf("detach sandbox companion %s during cleanup: %w", containerID, err)
		}
	}
	if err := o.removeOwnedNetwork(ctx, networkName, canonical, runtimeID); err != nil {
		result.Retained = append(result.Retained, "network:"+networkName)
		return result, err
	}
	return result, nil
}
