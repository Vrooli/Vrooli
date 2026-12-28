package server

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"deployment-manager/readiness"
	"deployment-manager/releases"
	repocontract "github.com/vrooli/repo-contract-go"
)

type candidateScopeResolver struct {
	validateIntent func(context.Context, releases.CandidateIntent) error
	candidates     releases.IdentityRepository
	intents        releases.CandidateIntentRepository
}

func (r candidateScopeResolver) ReleaseFacts(ctx context.Context, id readiness.ReviewIdentity) (map[string]string, error) {
	candidate, err := reviewCandidate(ctx, r.candidates, id)
	if err != nil {
		return nil, err
	}
	intent, err := reviewSourceIntent(ctx, r.intents, id)
	if err != nil || intent == nil {
		return nil, err
	}
	if err := r.validateIntent(ctx, intent.CandidateIntent); err != nil {
		return nil, err
	}
	if err := r.validateArtifact(ctx, id, candidate, intent); err != nil {
		return nil, err
	}
	facts, err := factsAtCommit(ctx, id.Scenario, id.CandidateCommit)
	if err != nil {
		return nil, err
	}
	switch intent.Targets[0].Format {
	case "appimage":
		facts["packaged_platform"] = "true"
	case "tar.gz":
		facts["packaged_platform"] = "false"
	}
	return facts, nil
}

func reviewCandidate(ctx context.Context, repo releases.IdentityRepository, id readiness.ReviewIdentity) (*releases.CandidateRecord, error) {
	record, err := repo.GetCandidate(ctx, id.CandidateID)
	if err != nil || record == nil || record.ID != id.CandidateID || record.ArtifactManifestDigest != id.ArtifactDigest ||
		strings.TrimSpace(record.Candidate.SourceRevision) == "" || record.Candidate.SourceRevision != id.CandidateCommit {
		return nil, errors.New("the signed candidate no longer matches the selected source and artifact. Reopen the candidate")
	}
	return record, nil
}

// External candidates registered via the CLI can have no intent. They still
// need explicit release facts, and cannot satisfy an existing cloud preview.
func reviewSourceIntent(ctx context.Context, repo releases.CandidateIntentRepository, id readiness.ReviewIdentity) (*releases.CandidateIntentRecord, error) {
	if repo == nil {
		return nil, errors.New("candidate intent repository is unavailable for exact cloud source binding")
	}
	intentID, err := repo.CandidateIntentForCandidate(ctx, id.CandidateID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || strings.TrimSpace(intentID) == "" {
		return nil, errors.New("a finalized candidate intent is required to read release declarations. Qualify this build first")
	}
	intent, err := repo.GetCandidateIntent(ctx, intentID)
	if err != nil || intent == nil || intent.ID != intentID || intent.SourceReleaseDigest == "" || !intentReviewMatches(intent, id) {
		return nil, errors.New("the signed build does not match this app, profile and destination. Select the matching candidate")
	}
	return intent, nil
}

func (r candidateScopeResolver) validateArtifact(ctx context.Context, id readiness.ReviewIdentity, record *releases.CandidateRecord, intent *releases.CandidateIntentRecord) error {
	candidate := record.Candidate
	if intent.ProfileRevision != candidate.ProfileRevision || intent.PolicyDigest != candidate.PolicyDigest {
		return errors.New("the signed build does not match this app, profile and destination. Select the matching candidate")
	}
	if len(candidate.Artifacts) != 1 || len(intent.Targets) != 1 || candidate.Artifacts[0].Target != intent.Targets[0] ||
		candidate.Artifacts[0].SignerRef != intent.ExpectedLinuxSignerRef {
		return errors.New("target or signer differs from the finalized candidate. Qualify the signed build again")
	}
	if intent.Targets[0].Format == "tar.gz" {
		return r.validateCloudDestination(ctx, id)
	}
	return nil
}

func (r candidateScopeResolver) validateCloudDestination(ctx context.Context, id readiness.ReviewIdentity) error {
	destination, err := r.candidates.GetDestinationRevision(ctx, id.DestinationRevisionID)
	if err != nil || destination == nil || destination.ID != id.DestinationRevisionID || destination.Revision.Channel != id.Channel ||
		(destination.Revision.Kind != "cloud" && destination.Revision.Kind != "cloud-provision") {
		return errors.New("a signed cloud archive needs a matching cloud destination")
	}
	return nil
}

// Resolve both manifests in a single bounded, local-only Git read. A working
// copy may have changed since signing. Neither its files nor a branch name
// are evidence for this release. The product declaration is optional.
func factsAtCommit(ctx context.Context, scenario, revision string) (map[string]string, error) {
	if _, err := hex.DecodeString(revision); err != nil || (len(revision) != 40 && len(revision) != 64) || !repocontract.IsScenarioSlug(scenario) {
		return nil, errors.New("a full source commit and valid scenario are required to read release declarations")
	}
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return nil, errors.New("the source repository is unavailable. Restore local access and retry")
	}
	service, err := repocontract.ScenarioWellKnownRepoRel(root, scenario, repocontract.ScenarioPathService)
	if err != nil {
		return nil, err
	}
	product := path.Join(path.Dir(service), "monetization.json")
	return readScopeManifests(ctx, root, scenario, revision, service, product)
}

func readScopeManifests(ctx context.Context, root, scenario, revision, service, product string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "cat-file", "--batch")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	cmd.Stdin = strings.NewReader(revision + ":" + service + "\n" + revision + ":" + product + "\n")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, errors.New("Git is unavailable. Restore local source access and retry")
	}
	reader := bufio.NewReader(stdout)
	serviceData, err := readScopeBlob(reader)
	var productData []byte
	if err == nil && serviceData != nil {
		productData, err = readScopeBlob(reader)
	}
	readFailed := err != nil || serviceData == nil
	if readFailed {
		cancel()
	}
	if waitErr := cmd.Wait(); waitErr != nil || readFailed {
		return nil, errors.New("could not read release declarations at the signed commit. Check local source history and try again")
	}
	return declaredScope(scenario, serviceData, productData)
}

func readScopeBlob(reader *bufio.Reader) ([]byte, error) {
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	parts := strings.Fields(string(header))
	if len(parts) == 2 && parts[1] == "missing" {
		return nil, nil
	}
	if len(parts) != 3 || parts[1] != "blob" {
		return nil, errors.New("expected a source declaration")
	}
	return readDeclaration(reader, parts[2])
}

func readDeclaration(reader io.Reader, length string) ([]byte, error) {
	size, err := strconv.Atoi(length)
	if err != nil || size <= 0 || size > 1<<20 {
		return nil, errors.New("invalid source declaration size")
	}
	data := make([]byte, size+1)
	if _, err := io.ReadFull(reader, data); err != nil || data[size] != '\n' {
		return nil, errors.New("incomplete source declaration")
	}
	return data[:size], nil
}

type serviceDeclaration struct {
	Service struct{ Name string }
	Storage struct {
		Entries map[string]struct {
			Class       string
			Regenerable *bool
		}
	}
	Dependencies struct {
		Resources map[string]struct {
			Type              string
			Required, Enabled bool
		}
	}
}

func (service serviceDeclaration) persistentStorage() bool {
	for _, entry := range service.Storage.Entries {
		if entry.Class == "data" && entry.Regenerable != nil && !*entry.Regenerable {
			return true
		}
	}
	for _, resource := range service.Dependencies.Resources {
		if resource.Enabled && resource.Required && resource.Type == "postgres" {
			return true
		}
	}
	return false
}

func declaredScope(scenario string, serviceData, productData []byte) (map[string]string, error) {
	var service serviceDeclaration
	if err := json.Unmarshal(serviceData, &service); err != nil || service.Service.Name != scenario {
		return nil, errors.New("the service declaration at this commit does not match the selected app")
	}
	facts := map[string]string{}
	if service.persistentStorage() {
		facts["persistent_storage"] = "true"
	}
	if productData != nil {
		if err := addProductFacts(scenario, productData, facts); err != nil {
			return nil, err
		}
	}
	return facts, nil
}

func addProductFacts(scenario string, productData []byte, facts map[string]string) error {
	type gate struct {
		Paths []string `json:"enforcement_paths"`
	}
	var product struct {
		AppKey           string `json:"app_key"`
		Version          int
		Features, Meters []gate
		CreditFeatures   []struct{ ID string } `json:"credit_features"`
		AIFeatures       []struct{ ID string } `json:"ai_features"`
	}
	if err := json.Unmarshal(productData, &product); err != nil || product.Version != 2 || product.AppKey != scenario {
		return fmt.Errorf("check the monetization declaration for %s at the signed commit", scenario)
	}
	// Presence is positive evidence. Empty or missing arrays do not rule out
	// additional features, storage or gates outside this product manifest.
	if len(product.Features)+len(product.AIFeatures)+len(product.CreditFeatures) > 0 {
		facts["declared_features"] = "true"
	}
	if len(product.Meters) > 0 {
		facts["declared_meters"] = "true"
	}
	for _, item := range append(product.Features, product.Meters...) {
		if len(item.Paths) > 0 {
			facts["declared_enforcement"] = "true"
		}
	}
	return nil
}
