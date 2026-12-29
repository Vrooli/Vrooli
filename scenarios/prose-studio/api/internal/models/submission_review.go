package models

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// One explicitly reviewed resume for an unchanged interrupted local job is part
// of the reviewed terms. Any future change to that policy produces a stale-review
// diff.
const (
	reviewBindingVersion = 1
	reviewRetryLimit     = 1
)

type reviewSnapshot struct {
	Manifest string
	Corpus   string
	Revision int64
	Digest   string
	Revoked  bool
}

type reviewRights struct {
	Ref            string   `json:"ref"`
	SHA256         string   `json:"sha256"`
	License        string   `json:"license"`
	Classification string   `json:"classification"`
	Uses           []string `json:"uses"`
}

type reviewDatasetPin struct {
	ID             string `json:"id"`
	Revision       string `json:"revision"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Split          string `json:"split"`
	RightsRef      string `json:"rights_ref"`
	RightsSHA256   string `json:"rights_sha256"`
}

type reviewPlan struct {
	JobID      string `json:"job_id"`
	PlanSHA256 string `json:"plan_sha256"`
	Recipe     struct {
		ID string `json:"id"`
	} `json:"recipe"`
	Base          reviewArtifact    `json:"base"`
	Adapter       *reviewArtifact   `json:"adapter"`
	Dataset       *reviewDatasetPin `json:"dataset"`
	DatasetRights *reviewRights     `json:"dataset_rights"`
	Rights        *reviewRights     `json:"rights"`
	Output        struct {
		Path   string `json:"path"`
		Format string `json:"format"`
		Kind   string `json:"kind"`
	} `json:"output"`
	Capacity struct {
		RAMPeakBytes  int64 `json:"ram_peak_bytes"`
		VRAMPeakBytes int64 `json:"vram_peak_bytes"`
		DiskPaths     []struct {
			PeakBytes int64 `json:"peak_bytes"`
		} `json:"disk_paths"`
	} `json:"capacity"`
}

type reviewArtifact struct {
	ModelID  string `json:"model_id"`
	Source   string `json:"source"`
	Revision string `json:"revision"`
	Format   string `json:"format"`
}

type reviewPermission struct {
	ID            string `json:"id"`
	Revision      string `json:"revision"`
	Confirmed     bool   `json:"confirmed"`
	License       string `json:"license"`
	Normalization string `json:"normalization"`
	Reviewer      string `json:"reviewer"`
}

type reviewManifest struct {
	ID       string        `json:"id"`
	Revision string        `json:"revision"`
	Rights   *reviewRights `json:"rights"`
}

type storedReview struct {
	Version int               `json:"version"`
	Hash    string            `json:"hash"`
	Fields  map[string]string `json:"fields"`
}

type reviewFieldChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type staleReviewError struct {
	Changes map[string]reviewFieldChange
}

func (e *staleReviewError) Error() string {
	keys := make([]string, 0, len(e.Changes))
	for key := range e.Changes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return "The training review is stale. Review the changed fields and authorize training again: " + strings.Join(keys, ", ")
}

type reviewEvidence struct {
	Fields           map[string]string
	Plan             reviewPlan
	PlanOK           bool
	Permission       reviewPermission
	PermissionSHA    string
	PermissionOK     bool
	Manifest         reviewManifest
	ManifestOK       bool
	ManifestSHA      string
	ExpectedRightSHA string
	Uses             []string
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func loadReviewPlan(jobID, planPath string) (reviewPlan, bool) {
	var plan reviewPlan
	dir := filepath.Join(forgeRoot(), "work", "prose-studio", jobID)
	safe, ok := safeManifestPath(planPath, dir)
	if !ok || !resourceID.MatchString(jobID) {
		return plan, false
	}
	data, err := os.ReadFile(safe)
	if err != nil || json.Unmarshal(data, &plan) != nil {
		return plan, false
	}
	return plan, true
}

func snapshotRootDir(manifest string) string {
	dir := filepath.Dir(manifest)
	if filepath.Base(dir) == "dataset" {
		return filepath.Dir(dir)
	}
	return dir
}

func loadReviewManifest(manifest string) (reviewManifest, string, bool) {
	var parsed reviewManifest
	safe, ok := safeManifestPath(manifest, forgeDataRoot())
	if !ok {
		return parsed, "", false
	}
	data, err := os.ReadFile(safe)
	if err != nil || json.Unmarshal(data, &parsed) != nil {
		return parsed, "", false
	}
	return parsed, fmt.Sprintf("%x", sha256.Sum256(data)), true
}

func loadReviewPermission(manifest string) (reviewPermission, string, bool) {
	var permission reviewPermission
	root := snapshotRootDir(manifest)
	receipt := filepath.Join(root, "permission.json")
	safe, ok := safeManifestPath(receipt, forgeDataRoot())
	if !ok {
		return permission, "", false
	}
	data, err := os.ReadFile(safe)
	if err != nil || json.Unmarshal(data, &permission) != nil {
		return permission, "", false
	}
	return permission, fmt.Sprintf("%x", sha256.Sum256(data)), true
}

func collectReviewEvidence(body submission, planPath, manifest string, snap reviewSnapshot) reviewEvidence {
	ev := reviewEvidence{
		Fields: map[string]string{
			"jobId":               body.JobID,
			"planSha256":          body.PlanSHA256,
			"snapshotManifest":    manifest,
			"snapshotCorpus":      snap.Corpus,
			"snapshotRevision":    strconv.FormatInt(snap.Revision, 10),
			"snapshotDigest":      snap.Digest,
			"snapshotRevoked":     boolText(snap.Revoked),
			"windowStartNow":      boolText(body.StartNow),
			"windowAfter":         body.After,
			"windowBy":            body.By,
			"retryLimit":          strconv.Itoa(reviewRetryLimit),
			"runEstimate":         body.Estimate,
			"allowReclaim":        boolText(body.Reclaim),
			"planAvailable":       "false",
			"manifestAvailable":   "false",
			"permissionAvailable": "false",
		},
	}
	ev.Plan, ev.PlanOK = loadReviewPlan(body.JobID, planPath)
	if ev.PlanOK {
		addPlanReviewFields(ev.Fields, ev.Plan)
	}
	ev.Manifest, ev.ManifestSHA, ev.ManifestOK = loadReviewManifest(manifest)
	if ev.ManifestOK {
		addManifestReviewFields(ev.Fields, ev.Manifest, ev.ManifestSHA)
	}
	ev.Permission, ev.PermissionSHA, ev.PermissionOK = loadReviewPermission(manifest)
	if ev.PermissionOK {
		addPermissionReviewFields(ev.Fields, ev.Permission, ev.PermissionSHA)
	}
	ev.ExpectedRightSHA, ev.Uses = expectedReviewRights(ev)
	return ev
}

func addPlanReviewFields(fields map[string]string, plan reviewPlan) {
	fields["planAvailable"] = "true"
	fields["planJobId"] = plan.JobID
	fields["planPinnedSha256"] = plan.PlanSHA256
	fields["planRecipe"] = plan.Recipe.ID
	fields["planBase"] = plan.Base.ModelID + "@" + plan.Base.Revision
	fields["planBaseSource"] = plan.Base.Source
	fields["planBaseFormat"] = plan.Base.Format
	fields["planDestination"] = plan.Output.Path
	fields["planDestinationFormat"] = plan.Output.Format
	fields["planDestinationKind"] = plan.Output.Kind
	fields["planCapacity"] = planCapacityText(plan)
	addDatasetReviewFields(fields, plan)
	if plan.Adapter != nil {
		fields["planAdapter"] = plan.Adapter.ModelID + "@" + plan.Adapter.Revision
	}
	if plan.Dataset != nil {
		fields["planDatasetId"] = plan.Dataset.ID
		fields["planDatasetRevision"] = plan.Dataset.Revision
		fields["planDatasetManifestSha256"] = plan.Dataset.ManifestSHA256
		fields["planDatasetSplit"] = plan.Dataset.Split
		fields["planDatasetRightsRef"] = plan.Dataset.RightsRef
		fields["planDatasetRightsSha256"] = plan.Dataset.RightsSHA256
	}
	if plan.Rights != nil {
		addRightsPinFields(fields, "planCandidateRights", *plan.Rights)
	}
}

func addRightsPinFields(fields map[string]string, prefix string, rights reviewRights) {
	fields[prefix+"Ref"] = rights.Ref
	fields[prefix+"Sha256"] = rights.SHA256
	fields[prefix+"License"] = rights.License
	fields[prefix+"Classification"] = rights.Classification
	fields[prefix+"Uses"] = strings.Join(rights.Uses, ",")
}

func addDatasetReviewFields(fields map[string]string, plan reviewPlan) {
	rights := plan.DatasetRights
	if rights == nil && plan.Dataset != nil {
		rights = &reviewRights{Ref: plan.Dataset.RightsRef, SHA256: plan.Dataset.RightsSHA256}
	}
	if rights != nil {
		addRightsPinFields(fields, "planDatasetRights", *rights)
	}
}

func planCapacityText(plan reviewPlan) string {
	var disk int64
	for _, path := range plan.Capacity.DiskPaths {
		disk += path.PeakBytes
	}
	return fmt.Sprintf("%d/%d/%d", plan.Capacity.RAMPeakBytes, plan.Capacity.VRAMPeakBytes, disk)
}

func addManifestReviewFields(fields map[string]string, manifest reviewManifest, sha string) {
	fields["manifestAvailable"] = "true"
	fields["manifestSha256"] = sha
	fields["manifestId"] = manifest.ID
	fields["manifestRevision"] = manifest.Revision
	if manifest.Rights != nil {
		addRightsPinFields(fields, "manifestRights", *manifest.Rights)
	}
}

func addPermissionReviewFields(fields map[string]string, permission reviewPermission, sha string) {
	fields["permissionAvailable"] = "true"
	fields["permissionSha256"] = sha
	fields["permissionId"] = permission.ID
	fields["permissionRevision"] = permission.Revision
	fields["permissionConfirmed"] = boolText(permission.Confirmed)
	fields["permissionLicense"] = permission.License
	fields["permissionNormalization"] = permission.Normalization
	fields["permissionReviewer"] = permission.Reviewer
}

func expectedReviewRights(ev reviewEvidence) (string, []string) {
	var shas []string
	var uses []string
	if ev.Plan.DatasetRights != nil {
		shas = append(shas, ev.Plan.DatasetRights.SHA256)
		uses = append(uses, ev.Plan.DatasetRights.Uses...)
	}
	if ev.Plan.Dataset != nil {
		shas = append(shas, ev.Plan.Dataset.RightsSHA256)
	}
	if ev.Manifest.Rights != nil {
		shas = append(shas, ev.Manifest.Rights.SHA256)
		uses = append(uses, ev.Manifest.Rights.Uses...)
	}
	for _, sha := range shas {
		if sha != "" {
			return sha, uses
		}
	}
	return "", uses
}

func validateReviewEvidence(body submission, snap reviewSnapshot, ev reviewEvidence) error {
	if snap.Revoked {
		return errors.New("snapshot or permission unavailable")
	}
	if err := validatePlanEvidence(body, ev.Plan, ev.PlanOK); err != nil {
		return err
	}
	if err := validateReviewReceipt(ev.ManifestOK, ev.PermissionOK, ev.Permission.Confirmed); err != nil {
		return err
	}
	if err := validateReviewRightsMatch(snap, ev); err != nil {
		return err
	}
	if len(ev.Uses) > 0 && !containsReviewUse(ev.Uses, "model_training") {
		return errors.New("the reviewed dataset rights do not permit model training.")
	}
	return nil
}

func validatePlanEvidence(body submission, plan reviewPlan, planOK bool) error {
	if !planOK {
		return errors.New("the training plan is unavailable. Preview it again before submitting.")
	}
	if plan.JobID != body.JobID || plan.PlanSHA256 != body.PlanSHA256 {
		return errors.New("the training plan no longer matches the preview. Preview it again before submitting.")
	}
	return nil
}

func validateReviewReceipt(manifestOK, permissionOK, confirmed bool) error {
	if !manifestOK {
		return errors.New("the reviewed dataset manifest is unavailable or changed.")
	}
	if !permissionOK || !confirmed {
		return errors.New("the reviewed dataset rights receipt is unavailable or unconfirmed.")
	}
	return nil
}

func validateReviewRightsMatch(snap reviewSnapshot, ev reviewEvidence) error {
	if ev.Permission.ID != "" && snap.Corpus != "" && ev.Permission.ID != snap.Corpus {
		return errors.New("the dataset rights receipt does not match this snapshot.")
	}
	if ev.ExpectedRightSHA != "" && ev.ExpectedRightSHA != ev.PermissionSHA {
		return errors.New("the dataset rights receipt changed since the plan was prepared. Review the plan again.")
	}
	return nil
}

func containsReviewUse(uses []string, want string) bool {
	for _, use := range uses {
		if use == want {
			return true
		}
	}
	return false
}

func reviewFieldsHash(fields map[string]string) string {
	return checksum(encode(fields))
}

func marshalStoredReview(fields map[string]string) (string, error) {
	data, err := json.Marshal(storedReview{Version: reviewBindingVersion, Hash: reviewFieldsHash(fields), Fields: fields})
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func compareStoredReview(raw string, fields map[string]string) error {
	hash := reviewFieldsHash(fields)
	var stored storedReview
	if json.Unmarshal([]byte(raw), &stored) != nil || stored.Version != reviewBindingVersion || stored.Fields == nil {
		from := raw
		if from == "" {
			from = "unbound"
		}
		return &staleReviewError{Changes: map[string]reviewFieldChange{
			"reviewBinding": {From: from, To: hash},
		}}
	}
	changes := diffReviewFields(stored.Fields, fields)
	if len(changes) == 0 && stored.Hash != hash {
		changes["reviewHash"] = reviewFieldChange{From: stored.Hash, To: hash}
	}
	if len(changes) > 0 {
		return &staleReviewError{Changes: changes}
	}
	return nil
}

func diffReviewFields(previous, current map[string]string) map[string]reviewFieldChange {
	changes := map[string]reviewFieldChange{}
	for key, value := range current {
		if previous[key] != value {
			changes[key] = reviewFieldChange{From: previous[key], To: value}
		}
	}
	for key, value := range previous {
		if _, ok := current[key]; !ok {
			changes[key] = reviewFieldChange{From: value, To: ""}
		}
	}
	return changes
}
