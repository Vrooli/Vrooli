package models

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	inference "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	gateway "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

const ServingSchema = `
CREATE TABLE IF NOT EXISTS training_voices(job TEXT PRIMARY KEY, receipt TEXT UNIQUE NOT NULL,payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS training_bindings(piece TEXT PRIMARY KEY,job TEXT,receipt TEXT,prior_job TEXT,prior_receipt TEXT);
CREATE TABLE IF NOT EXISTS training_binding_events(key TEXT PRIMARY KEY,digest TEXT,payload TEXT,recorded TEXT);
`

type PrivateVoice struct {
	Job          string `json:"jobId"`
	Role         string `json:"role"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Plan         string `json:"planSha256"`
	Manifest     string `json:"manifestSha256"`
	Base         string `json:"baseModel"`
	Adapter      string `json:"adapterSha256"`
	Materialized string `json:"materializedSha256"`
	Verified     string `json:"verifiedAt"`
	Canary       string `json:"canarySha256"`
	CanaryCases  int    `json:"canaryCases"`
	Receipt      string `json:"receipt,omitempty"`
}

func (v PrivateVoice) digest() string { v.Receipt = ""; return checksum(encode(v)) }

func (v PrivateVoice) validIdentity() bool {
	if !resourceID.MatchString(v.Job) || v.Role != "prose.private."+v.Job {
		return false
	}
	if v.Model == "" || v.Provider != "ollama" {
		return false
	}
	return true
}

func (v PrivateVoice) validDigests() bool {
	if !planDigest.MatchString(v.Plan) || !planDigest.MatchString(v.Manifest) {
		return false
	}
	return planDigest.MatchString(v.Adapter) && planDigest.MatchString(v.Materialized) && planDigest.MatchString(v.Canary)
}

func (v PrivateVoice) validProof() bool {
	if v.Base == "" || v.CanaryCases < 2 {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, v.Verified); err != nil {
		return false
	}
	return v.Receipt == v.digest()
}

func (v PrivateVoice) valid() bool {
	if !v.validIdentity() || !v.validDigests() {
		return false
	}
	return v.validProof()
}

var errProof = errors.New("No matching verified private voice. Check the exact model, canary receipt and active rights.")

func privateRoute(ctx context.Context, id string) (localModel, error) {
	if os.Getenv("PROSE_STUDIO_SERVING") != "on" {
		return localModel{}, errors.New("Private serving is disabled. Configure a dedicated local role and enable private serving on this installation.")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	roles := []writingRole{{ID: "prose.private." + id}}
	if !describeLocalModels(ctx, os.Getenv("AI_GATEWAY_URL"), roles) || len(roles[0].Local) != 1 {
		return localModel{}, errors.New("Configure one dedicated local provider for this private AI Gateway role before promotion.")
	}
	m := roles[0].Local[0]
	if m.Provider != "ollama" || m.ResourceRole != roles[0].ID || m.Status != "available" || m.Model == "" {
		return localModel{}, errProof
	}
	return m, nil
}

const canaryInstruction = "Rewrite the sentence in a natural voice. Keep every fact, including when it happened. Do not add details. Put only the rewritten sentence in the text field."
const canarySchema = `{"type":"object","required":["text"],"properties":{"text":{"type":"string"}}}`

func meaningfulCanaryText(value string) bool {
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// Probe an owner-installed private runtime before qualifying the job.
// Never redirect a writer's ordinary role or change a provider policy.
func validCanaryReply(resp *connect.Response[inference.RunResponse], route localModel) (string, bool) {
	if resp == nil || resp.Msg == nil || resp.Msg.GetError() != nil || !resp.Msg.GetValidated() {
		return "", false
	}
	if resp.Msg.GetModel() != route.Model || resp.Msg.GetProvider() != route.Provider {
		return "", false
	}
	var wrapped struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(resp.Msg.GetValueJson()), &wrapped) != nil {
		return "", false
	}
	return wrapped.Text, true
}

func canary(ctx context.Context, route localModel, input, want string) error {
	if !meaningfulCanaryText(want) {
		return errors.New("The local canary candidate was blank or punctuation only. Your current writer is unchanged.")
	}
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := gateway.NewInferenceServiceClient(client, os.Getenv("AI_GATEWAY_URL"))
	temp := 0.0
	resp, e := c.Run(ctx, connect.NewRequest(&inference.RunRequest{Role: route.ResourceRole, Instruction: canaryInstruction, Source: input, SchemaJson: canarySchema, Profile: shared.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: "prose-studio.private.held-out-evaluation", Sampling: &shared.SamplingControls{Temperature: &temp}}))
	if e != nil {
		return errors.New("The local canary did not reproduce the evaluated candidate through its verified route. Your current writer is unchanged.")
	}
	value, ok := validCanaryReply(resp, route)
	if !ok {
		return errors.New("The local canary did not reproduce the evaluated candidate through its verified route. Your current writer is unchanged.")
	}
	if !meaningfulCanaryText(value) {
		return errors.New("The local canary output was blank or punctuation only and cannot verify the evaluated candidate. Your current writer is unchanged.")
	}
	if strings.TrimSpace(value) != strings.TrimSpace(want) {
		return errors.New("The local canary did not reproduce the evaluated candidate through its verified route. Your current writer is unchanged.")
	}
	return nil
}

type canaryCase struct {
	ID        string `json:"id"`
	Input     string `json:"inputSha256"`
	Candidate string `json:"candidateSha256"`
}

// Verify the live private route against every evaluated case, not one sample.
func canaryAll(ctx context.Context, route localModel, result evaluation, original map[string]string) (string, error) {
	if len(result.Cases) < 2 {
		return "", errors.New("At least two held-out canary cases are required before private serving.")
	}
	seen := map[string]bool{}
	proof := make([]canaryCase, 0, len(result.Cases))
	for _, c := range result.Cases {
		source := strings.TrimSpace(original[c.ID])
		if source == "" || seen[c.ID] {
			return "", errors.New("A held-out canary case is missing its source or repeats an ID. Your current writer is unchanged.")
		}
		seen[c.ID] = true
		if err := canary(ctx, route, source, c.Candidate); err != nil {
			return "", err
		}
		proof = append(proof, canaryCase{ID: c.ID, Input: checksum(source), Candidate: checksum(c.Candidate)})
	}
	return checksum(encode(proof)), nil
}

// Keep the artifact location server-side and revalidate it after promotion.
type storedVoice struct {
	PrivateVoice
	Path string
}

func isAdapterArtifact(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".safetensors") || strings.HasSuffix(lower, ".gguf")
}

func (v storedVoice) matchesArtifact() bool {
	path, ok := safeManifestPath(v.Path, forgeRoot())
	if !ok || !isAdapterArtifact(path) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == v.Adapter
}

type voiceDB interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func planMatchesVoice(planPath string, v PrivateVoice) bool {
	safe, ok := safeManifestPath(planPath, filepath.Join(forgeRoot(), "work", "prose-studio"))
	if !ok {
		return false
	}
	raw, e := os.ReadFile(safe)
	var pin struct {
		SHA        string `json:"plan_sha256"`
		Evaluation struct {
			Manifest string `json:"case_manifest_sha256"`
		} `json:"evaluation"`
	}
	return e == nil && json.Unmarshal(raw, &pin) == nil && pin.SHA == v.Plan && pin.Evaluation.Manifest == v.Manifest
}

func voice(ctx context.Context, db voiceDB, job string) (PrivateVoice, error) {
	var v storedVoice
	var raw, pin, plan string
	e := db.QueryRowContext(ctx, `SELECT v.payload,v.receipt,j.plan FROM training_voices v JOIN training_jobs j ON j.id=v.job JOIN training_snapshots s ON s.manifest=j.manifest WHERE v.job=? AND s.revoked=0`, job).Scan(&raw, &pin, &plan)
	if e != nil || json.Unmarshal([]byte(raw), &v) != nil || !v.valid() || v.Job != job || pin != v.Receipt {
		return PrivateVoice{}, errProof
	}
	if !v.matchesArtifact() || !planMatchesVoice(plan, v.PrivateVoice) || verifyStoredRecipe(v.PrivateVoice, v.Path) != nil {
		return PrivateVoice{}, errProof
	}
	return v.PrivateVoice, nil
}

func (job jobRecord) adapterPath(digest string) string {
	var path string
	for _, f := range job.Result.Artifact.Files {
		if f.SHA256 == digest && isAdapterArtifact(f.Path) {
			path = f.Path
		}
	}
	return path
}

func checkedCandidate(job jobRecord, result evaluation) (string, error) {
	if result.ID != job.ID || !planDigest.MatchString(result.Candidate) || !planDigest.MatchString(result.Base) || !planDigest.MatchString(result.Manifest) {
		return "", errProof
	}
	if len(result.Cases) < 2 {
		return "", errors.New("At least two held-out canary cases are required before private serving.")
	}
	path := job.adapterPath(result.Candidate)
	if path == "" || !(storedVoice{PrivateVoice{Adapter: result.Candidate}, path}).matchesArtifact() {
		return "", errProof
	}
	return path, nil
}

func activeJobPlan(ctx context.Context, db *sql.DB, job jobRecord, result evaluation, manifest string) (string, bool) {
	var plan string
	e := db.QueryRowContext(ctx, `SELECT j.plan FROM training_jobs j JOIN training_snapshots s ON j.manifest=s.manifest WHERE j.id=? AND j.manifest=? AND s.revoked=0`, job.ID, manifest).Scan(&plan)
	if e != nil {
		return "", false
	}
	safe, ok := safeManifestPath(plan, filepath.Join(forgeRoot(), "work", "prose-studio"))
	if !ok || !validPlan(safe, job, result) {
		return "", false
	}
	return safe, true
}

func existingVoiceMatches(v PrivateVoice, job jobRecord, route localModel, result evaluation, manifest, canaryDigest string) bool {
	return v.Job == job.ID && v.Plan == job.SHA && v.Manifest == manifest && v.Role == route.ResourceRole &&
		v.Provider == route.Provider && v.Model == route.Model && v.Adapter == result.Candidate &&
		v.Canary == canaryDigest && v.CanaryCases == len(result.Cases)
}

func newPrivateVoice(job jobRecord, route localModel, result evaluation, recipe, canaryDigest string) PrivateVoice {
	v := PrivateVoice{Job: job.ID, Role: route.ResourceRole, Provider: route.Provider, Model: route.Model, Plan: job.SHA, Manifest: result.Manifest, Base: "", Adapter: result.Candidate, Materialized: recipe, Verified: now(), Canary: canaryDigest, CanaryCases: len(result.Cases)}
	return v
}

func (s trainingStore) persistVoice(ctx context.Context, v PrivateVoice, path, manifest string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return errProof
	}
	defer tx.Rollback()
	var active int
	if tx.QueryRowContext(ctx, "SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=0", manifest).Scan(&active) != nil || active != 1 {
		return errProof
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO training_voices(job,receipt,payload) VALUES(?,?,?) ON CONFLICT(job) DO UPDATE SET receipt=excluded.receipt,payload=excluded.payload", v.Job, v.Receipt, encode(storedVoice{v, path}))
	if e != nil {
		return errProof
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errProof
	}
	stored, e := voice(ctx, tx, v.Job)
	if e != nil || stored.Receipt != v.Receipt {
		return errProof
	}
	return tx.Commit()
}

func (s trainingStore) deleteVoice(ctx context.Context, job, receipt string) {
	_, _ = s.db.ExecContext(ctx, "DELETE FROM training_voices WHERE job=? AND receipt=?", job, receipt)
}

func (s trainingStore) verifyPromotionEligibility(ctx context.Context, job jobRecord, result evaluation, manifest, gateFile string) (string, error) {
	planPath, ok := activeJobPlan(ctx, s.db, job, result, manifest)
	if !ok {
		return "", errProof
	}
	if !s.currentSuite(ctx, planPath, result) {
		return "", errors.New("The comparison suite changed. Evaluate the frozen suite again.")
	}
	if !s.gate(ctx, planPath, gateFile, job.State, result) {
		return "", errors.New("The held-out gate no longer passes. Your current writer is unchanged.")
	}
	return planPath, nil
}

func alreadyPromoted(ctx context.Context, db *sql.DB, job jobRecord, route localModel, result evaluation, manifest, digest string) (PrivateVoice, bool) {
	existing, err := voice(ctx, db, job.ID)
	if err != nil || !existingVoiceMatches(existing, job, route, result, manifest, digest) {
		return PrivateVoice{}, false
	}
	return existing, true
}

func (s trainingStore) promote(ctx context.Context, job jobRecord, result evaluation, original map[string]string, manifest, gateFile string) (PrivateVoice, error) {
	route, e := privateRoute(ctx, job.ID)
	if e != nil {
		return PrivateVoice{}, e
	}
	path, e := checkedCandidate(job, result)
	if e != nil {
		return PrivateVoice{}, e
	}
	if _, e = s.verifyPromotionEligibility(ctx, job, result, manifest, gateFile); e != nil {
		return PrivateVoice{}, e
	}
	digest, e := canaryAll(ctx, route, result, original)
	if e != nil {
		return PrivateVoice{}, e
	}
	if existing, ok := alreadyPromoted(ctx, s.db, job, route, result, manifest, digest); ok {
		return existing, nil
	}
	if _, e = s.forge(ctx, "datasets", "verify", "--file", manifest, "--json"); e != nil {
		return PrivateVoice{}, errProof
	}
	checked, ok := s.adapterCheck(ctx, job.ID, result.Candidate)
	if !ok {
		return PrivateVoice{}, errProof
	}
	recipe, e := s.materializeAdapter(ctx, job, route, checked, path)
	if e != nil {
		return PrivateVoice{}, e
	}
	if e = s.promoteVariant(ctx, job, route, gateFile); e != nil {
		return PrivateVoice{}, e
	}
	return s.finishPromotion(ctx, job, route, result, manifest, path, checked, recipe, digest)
}

// finishPromotion records the verified private receipt after the catalog
// commit. All adapter and recipe failures happen before the commit so the
// rollback path is only needed for a rare persistence failure.
func (s trainingStore) finishPromotion(ctx context.Context, job jobRecord, route localModel, result evaluation, manifest, artifactPath string, checked checkedAdapter, recipe, digest string) (PrivateVoice, error) {
	v := newPrivateVoice(job, route, result, recipe, digest)
	v.Base = checked.BaseModelID
	v.Receipt = v.digest()
	if e := s.persistVoice(ctx, v, artifactPath, manifest); e != nil {
		return s.failPromotion(ctx, job, route, errors.New("Could not store the verified private voice receipt. Your current writer is unchanged."))
	}
	stored, e := voice(ctx, s.db, job.ID)
	if e != nil {
		s.deleteVoice(ctx, job.ID, v.Receipt)
		return s.failPromotion(ctx, job, route, errProof)
	}
	return stored, nil
}

func (s trainingStore) failPromotion(ctx context.Context, job jobRecord, route localModel, cause error) (PrivateVoice, error) {
	errs := []error{cause}
	if e := s.rollbackVariant(ctx, job, route); e != nil {
		errs = append(errs, e)
	}
	return PrivateVoice{}, errors.Join(errs...)
}

func (s trainingStore) promoteVariant(ctx context.Context, job jobRecord, route localModel, gateFile string) error {
	if job.State == "evaluated" {
		if _, e := s.forge(ctx, "jobs", "evaluate", "--id", job.ID, "--result", gateFile, "--promote", "--json"); e != nil {
			return errors.New("Forge did not qualify this adapter. Check the current job and held-out result.")
		}
	}
	raw, e := s.forge(ctx, "variants", "promote", "--job", job.ID, "--role", route.ResourceRole, "--json")
	var promotion struct {
		Variant struct {
			ID, Role string
			Job      string `json:"job_id"`
			Plan     string `json:"plan_sha256"`
		}
	}
	if e != nil || json.Unmarshal(raw, &promotion) != nil || promotion.Variant.Job != job.ID || promotion.Variant.ID != job.ID || promotion.Variant.Role != route.ResourceRole || promotion.Variant.Plan != job.SHA {
		return errors.New("Forge did not verify the private catalog entry. Check its role and plan.")
	}
	return nil
}

func (s trainingStore) adapterReady(ctx context.Context, id, digest string) bool {
	_, ok := s.adapterCheck(ctx, id, digest)
	return ok
}
