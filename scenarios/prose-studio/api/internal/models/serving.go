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
	Job      string `json:"jobId"`
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Plan     string `json:"planSha256"`
	Adapter  string `json:"adapterSha256"`
	Verified string `json:"verifiedAt"`
	Canary   string `json:"canarySha256"`
	Receipt  string `json:"receipt,omitempty"`
}

func (v PrivateVoice) digest() string { v.Receipt = ""; return checksum(encode(v)) }

func (v PrivateVoice) valid() bool {
	return resourceID.MatchString(v.Job) && v.Role == "prose.private."+v.Job && v.Model != "" && v.Provider == "ollama" && planDigest.MatchString(v.Plan) && planDigest.MatchString(v.Adapter) && planDigest.MatchString(v.Canary) && v.Receipt == v.digest()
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
func canary(ctx context.Context, route localModel, input, want string) error {
	if !meaningfulCanaryText(want) {
		return errors.New("The local canary candidate was blank or punctuation only. Your current writer is unchanged.")
	}
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := gateway.NewInferenceServiceClient(client, os.Getenv("AI_GATEWAY_URL"))
	temp := 0.0
	resp, e := c.Run(ctx, connect.NewRequest(&inference.RunRequest{Role: route.ResourceRole, Instruction: canaryInstruction, Source: input, SchemaJson: canarySchema, Profile: shared.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: "prose-studio.private.held-out-evaluation", Sampling: &shared.SamplingControls{Temperature: &temp}}))
	var wrapped struct {
		Text string `json:"text"`
	}
	if e != nil || resp.Msg.GetError() != nil || !resp.Msg.GetValidated() || resp.Msg.GetModel() != route.Model || resp.Msg.GetProvider() != route.Provider || json.Unmarshal([]byte(resp.Msg.GetValueJson()), &wrapped) != nil {
		return errors.New("The local canary did not reproduce the evaluated candidate through its verified route. Your current writer is unchanged.")
	}
	value := wrapped.Text
	if !meaningfulCanaryText(value) {
		return errors.New("The local canary output was blank or punctuation only and cannot verify the evaluated candidate. Your current writer is unchanged.")
	}
	if strings.TrimSpace(value) != strings.TrimSpace(want) {
		return errors.New("The local canary did not reproduce the evaluated candidate through its verified route. Your current writer is unchanged.")
	}
	return nil
}

// Keep the artifact location server-side and revalidate it after promotion.
type storedVoice struct {
	PrivateVoice
	Path string
}

func (v storedVoice) matchesArtifact() bool {
	path, ok := safeManifestPath(v.Path, forgeRoot())
	if !ok || !strings.HasSuffix(path, ".safetensors") {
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

func voice(ctx context.Context, db voiceDB, job string) (PrivateVoice, error) {
	var v storedVoice
	var raw, pin string
	e := db.QueryRowContext(ctx, `SELECT v.payload,v.receipt FROM training_voices v JOIN training_jobs j ON j.id=v.job JOIN training_snapshots s ON s.manifest=j.manifest WHERE v.job=? AND s.revoked=0`, job).Scan(&raw, &pin)
	if e != nil || json.Unmarshal([]byte(raw), &v) != nil || !v.valid() || v.Job != job || pin != v.Receipt || !v.matchesArtifact() {
		return PrivateVoice{}, errProof
	}
	return v.PrivateVoice, nil
}

func (s trainingStore) promote(ctx context.Context, job jobRecord, result evaluation, original map[string]string, manifest, gateFile string) (PrivateVoice, error) {
	var v PrivateVoice
	route, e := privateRoute(ctx, job.ID)
	if e != nil {
		return v, e
	}
	path := job.adapterPath(result.Candidate)
	if !(storedVoice{PrivateVoice{Adapter: result.Candidate}, path}).matchesArtifact() {
		return v, errProof
	}
	if _, e = s.forge(ctx, "datasets", "verify", "--file", manifest, "--json"); e != nil {
		return v, errProof
	}
	first := result.Cases[0]
	if e = canary(ctx, route, original[first.ID], first.Candidate); e != nil {
		return v, e
	}
	var active int
	if s.db.QueryRowContext(ctx, "SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=0", manifest).Scan(&active) != nil || active != 1 {
		return v, errProof
	}
	if e = s.promoteVariant(ctx, job, route, gateFile); e != nil {
		return v, e
	}
	if !s.adapterReady(ctx, job.ID, result.Candidate) {
		return v, errProof
	}
	v = PrivateVoice{Job: job.ID, Role: route.ResourceRole, Provider: route.Provider, Model: route.Model, Plan: job.SHA, Adapter: result.Candidate, Verified: now(), Canary: checksum(encode(first))}
	v.Receipt = v.digest()
	_, e = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO training_voices(job,receipt,payload) SELECT ?,?,? WHERE EXISTS (SELECT 1 FROM training_snapshots WHERE manifest=? AND revoked=0)`, v.Job, v.Receipt, encode(storedVoice{v, path}), manifest)
	if e != nil {
		return PrivateVoice{}, errProof
	}
	return voice(ctx, s.db, job.ID)
}

func (job jobRecord) adapterPath(digest string) string {
	var path string
	for _, f := range job.Result.Artifact.Files {
		if f.SHA256 == digest && strings.HasSuffix(f.Path, ".safetensors") {
			path = f.Path
		}
	}
	return path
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
	raw, e := s.forge(ctx, "adapters", "check", "--id", id, "--target", "ollama", "--json")
	var check struct {
		Adapter struct {
			Ready    bool
			Job      string `json:"job_id"`
			Artifact struct{ Files []artifactFile }
		}
		Support struct{ Mode, Target string }
	}
	if e != nil || json.Unmarshal(raw, &check) != nil || !check.Adapter.Ready || check.Adapter.Job != id || check.Support.Mode != "derived_model" || check.Support.Target != "ollama" {
		return false
	}

	for _, f := range check.Adapter.Artifact.Files {
		if f.SHA256 == digest {
			return true
		}
	}

	return false
}
