package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type checkedAdapter struct {
	ID          string
	JobID       string
	BaseModelID string
	BaseDigest  string
	Format      string
	Digest      string
}

type adapterRecipeFile struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type adapterRecipe struct {
	Schema        string              `json:"schema"`
	AdapterID     string              `json:"adapter_id"`
	VariantID     string              `json:"variant_id"`
	JobID         string              `json:"job_id"`
	Target        string              `json:"target"`
	Mode          string              `json:"mode"`
	BaseModel     string              `json:"base_model"`
	BaseDigest    string              `json:"base_digest"`
	AdapterPath   string              `json:"adapter_path"`
	AdapterSHA256 string              `json:"adapter_sha256"`
	AdapterFormat string              `json:"adapter_format"`
	Files         []adapterRecipeFile `json:"files"`
	Command       []string            `json:"command"`
}

func servingFileValue(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 4096 || strings.HasPrefix(value, "-") || !stringsValidUTF8ControlFree(value) {
		return false
	}
	return true
}

type adapterCheckRecord struct {
	ID          string `json:"id"`
	JobID       string `json:"job_id"`
	VariantID   string `json:"variant_id"`
	BaseModelID string `json:"base_model_id"`
	BaseDigest  string `json:"base_digest"`
	Format      string `json:"format"`
	Ready       bool   `json:"ready"`
	Artifact    struct {
		Files []artifactFile `json:"files"`
	} `json:"artifact"`
}

type adapterCheckReply struct {
	Adapter adapterCheckRecord `json:"adapter"`
	Support struct {
		Mode   string `json:"mode"`
		Target string `json:"target"`
	} `json:"support"`
}

func adapterCheckIdentity(reply adapterCheckReply, id, digest string) bool {
	if reply.Adapter.ID != id || reply.Adapter.JobID != id || reply.Adapter.VariantID != id {
		return false
	}
	if !reply.Adapter.Ready || reply.Support.Mode != "derived_model" || reply.Support.Target != "ollama" {
		return false
	}
	if !servingFileValue(reply.Adapter.BaseModelID) || !planDigest.MatchString(reply.Adapter.BaseDigest) {
		return false
	}
	return planDigest.MatchString(digest) && strings.TrimSpace(reply.Adapter.Format) != ""
}

func adapterHasArtifact(files []artifactFile, digest string) bool {
	for _, file := range files {
		if file.SHA256 == digest && isAdapterArtifact(file.Path) {
			return true
		}
	}
	return false
}

func adapterCheckResponse(raw []byte, id, digest string) (checkedAdapter, bool) {
	var reply adapterCheckReply
	if json.Unmarshal(raw, &reply) != nil || !adapterCheckIdentity(reply, id, digest) {
		return checkedAdapter{}, false
	}
	if !adapterHasArtifact(reply.Adapter.Artifact.Files, digest) {
		return checkedAdapter{}, false
	}
	a := reply.Adapter
	return checkedAdapter{ID: id, JobID: id, BaseModelID: a.BaseModelID, BaseDigest: a.BaseDigest, Format: a.Format, Digest: digest}, true
}

func (s trainingStore) adapterCheck(ctx context.Context, id, digest string) (checkedAdapter, bool) {
	raw, e := s.forge(ctx, "adapters", "check", "--id", id, "--target", "ollama", "--json")
	if e != nil {
		return checkedAdapter{}, false
	}
	return adapterCheckResponse(raw, id, digest)
}

func servingSubdir(jobID, name string) (string, bool) {
	if !resourceID.MatchString(jobID) || forgeRoot() == "" {
		return "", false
	}
	root, err := filepath.Abs(forgeRoot())
	if err != nil {
		return "", false
	}
	return filepath.Join(root, "work", "prose-studio", jobID, "serving", name), true
}

func ensureServingSubdir(jobID, name string) (string, error) {
	dir, ok := servingSubdir(jobID, name)
	if !ok {
		return "", errProof
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", errProof
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", errProof
	}
	rootPath, e := filepath.Abs(forgeRoot())
	if e != nil {
		return "", errProof
	}
	root, e := filepath.EvalSymlinks(rootPath)
	if e != nil {
		return "", errProof
	}
	resolved, e := filepath.EvalSymlinks(dir)
	if e != nil {
		return "", errProof
	}
	if _, ok := insideRoot(root, resolved); !ok {
		return "", errProof
	}
	info, e := os.Stat(resolved)
	if e != nil || !info.IsDir() {
		return "", errProof
	}
	return resolved, nil
}

func emptyBytes(value string) bool {
	return len(strings.TrimSpace(value)) == 0
}

func recipeJobIdentity(recipe adapterRecipe, job jobRecord) bool {
	if recipe.Schema != "model-variant-adapter-recipe/v1" {
		return false
	}
	return recipe.AdapterID == job.ID && recipe.JobID == job.ID && recipe.VariantID == job.ID
}

func recipeTargetIdentity(recipe adapterRecipe, checked checkedAdapter) bool {
	if recipe.Target != "ollama" || recipe.Mode != "derived_model" {
		return false
	}
	return recipe.AdapterFormat == checked.Format
}

func recipeAdapterIdentity(recipe adapterRecipe, checked checkedAdapter, artifactPath string) bool {
	if recipe.BaseModel != checked.BaseModelID || recipe.BaseDigest != checked.BaseDigest {
		return false
	}
	return recipe.AdapterPath == artifactPath && recipe.AdapterSHA256 == checked.Digest
}

func recipeCommandMatches(recipe adapterRecipe, route localModel, modelfile string) bool {
	expected := []string{"ollama", "create", route.Model, "-f", modelfile}
	if len(recipe.Command) != len(expected) {
		return false
	}
	for i := range expected {
		if recipe.Command[i] != expected[i] {
			return false
		}
	}
	return true
}

func recipeMatchesExpected(recipe adapterRecipe, job jobRecord, route localModel, checked checkedAdapter, artifactPath, dir string) error {
	if !recipeJobIdentity(recipe, job) {
		return errors.New("The materialized adapter recipe does not match this training job.")
	}
	if !recipeTargetIdentity(recipe, checked) {
		return errors.New("The materialized adapter recipe is not an Ollama derived model for this adapter.")
	}
	if !recipeAdapterIdentity(recipe, checked, artifactPath) {
		return errors.New("The materialized adapter recipe does not bind the verified base and adapter.")
	}
	modelfile := filepath.Join(dir, "Modelfile")
	if err := recipeFilesMatch(recipe.Files, modelfile); err != nil {
		return err
	}
	if !recipeCommandMatches(recipe, route, modelfile) {
		return errors.New("The materialized adapter recipe command does not target the private route model.")
	}
	return nil
}

func recipeFileMatches(file adapterRecipeFile, modelfile string) error {
	if file.Kind != "ollama-modelfile" || filepath.Clean(file.Path) != filepath.Clean(modelfile) {
		return errors.New("The materialized adapter recipe is missing its Modelfile record.")
	}
	safe, ok := safeManifestPath(file.Path, filepath.Dir(modelfile))
	if !ok || safe != filepath.Clean(file.Path) {
		return errors.New("The materialized adapter Modelfile is unavailable.")
	}
	body, e := os.ReadFile(safe)
	if e != nil || checksum(string(body)) != file.SHA256 {
		return errors.New("The materialized adapter Modelfile digest does not match its record.")
	}
	if file.Bytes > 0 && int64(len(body)) != file.Bytes {
		return errors.New("The materialized adapter Modelfile digest does not match its record.")
	}
	return nil
}

func recipeFilesMatch(files []adapterRecipeFile, modelfile string) error {
	if len(files) != 1 {
		return errors.New("The materialized adapter recipe is missing its Modelfile record.")
	}
	return recipeFileMatches(files[0], modelfile)
}

func decodeRecipe(raw []byte) (adapterRecipe, error) {
	var recipe adapterRecipe
	if json.Unmarshal(raw, &recipe) != nil || recipe.Schema == "" {
		return adapterRecipe{}, errors.New("The materialized adapter recipe is unreadable.")
	}
	return recipe, nil
}

type materializeReply struct {
	Recipe adapterRecipe `json:"recipe"`
	Path   string        `json:"path"`
}

func decodeMaterializeReply(raw []byte, dir string, job jobRecord, route localModel, checked checkedAdapter, artifactPath string) (materializeReply, error) {
	var reply materializeReply
	recipePath := filepath.Join(dir, "adapter-recipe.json")
	if json.Unmarshal(raw, &reply) != nil || filepath.Clean(reply.Path) != recipePath {
		return materializeReply{}, errors.New("Forge returned an unverified adapter recipe location.")
	}
	if err := recipeMatchesExpected(reply.Recipe, job, route, checked, artifactPath, dir); err != nil {
		return materializeReply{}, err
	}
	return reply, nil
}

func (s trainingStore) materializeAdapter(ctx context.Context, job jobRecord, route localModel, checked checkedAdapter, artifactPath string) (string, error) {
	dir, e := ensureServingSubdir(job.ID, "recipe")
	if e != nil {
		return "", e
	}
	raw, e := s.forge(ctx, "adapters", "materialize", "--id", job.ID, "--target", "ollama", "--base-model", checked.BaseModelID, "--model-id", route.Model, "--out", dir, "--json")
	if e != nil {
		return "", errors.New("Forge could not materialize the adapter recipe for private serving.")
	}
	reply, e := decodeMaterializeReply(raw, dir, job, route, checked, artifactPath)
	if e != nil {
		return "", e
	}
	body, e := os.ReadFile(filepath.Join(dir, "adapter-recipe.json"))
	if e != nil {
		return "", errors.New("The materialized adapter recipe file is unavailable.")
	}
	fileRecipe, e := decodeRecipe(body)
	if e != nil || encode(fileRecipe) != encode(reply.Recipe) {
		return "", errors.New("The materialized adapter recipe file does not match Forge's response.")
	}
	if e = verifyModelfileBody(filepath.Join(dir, "Modelfile"), checked, artifactPath); e != nil {
		return "", e
	}
	digest := sha256.Sum256(body)
	return fmt.Sprintf("%x", digest[:]), nil
}

func verifyModelfileBody(path string, checked checkedAdapter, artifactPath string) error {
	body, e := os.ReadFile(path)
	if e != nil {
		return errors.New("The materialized adapter Modelfile is unavailable.")
	}
	expected := fmt.Sprintf("FROM %s\nADAPTER %s\n", checked.BaseModelID, artifactPath)
	if string(body) != expected {
		return errors.New("The materialized adapter Modelfile does not bind the exact base and adapter.")
	}
	return nil
}

func storedRecipeJobMatches(recipe adapterRecipe, v PrivateVoice) bool {
	return recipe.AdapterID == v.Job && recipe.JobID == v.Job && recipe.VariantID == v.Job
}

func storedRecipeBaseMatches(recipe adapterRecipe, v PrivateVoice) bool {
	if recipe.Target != "ollama" || recipe.Mode != "derived_model" {
		return false
	}
	if recipe.BaseModel != v.Base || !planDigest.MatchString(recipe.BaseDigest) {
		return false
	}
	return !emptyBytes(recipe.AdapterFormat)
}

func storedRecipeAdapterMatches(recipe adapterRecipe, v PrivateVoice, artifactPath string) bool {
	if filepath.Clean(recipe.AdapterPath) != filepath.Clean(artifactPath) {
		return false
	}
	return recipe.AdapterSHA256 == v.Adapter
}

func storedRecipeIdentityMatches(recipe adapterRecipe, v PrivateVoice, artifactPath string) bool {
	if !storedRecipeJobMatches(recipe, v) || !storedRecipeBaseMatches(recipe, v) {
		return false
	}
	return storedRecipeAdapterMatches(recipe, v, artifactPath)
}

func storedRecipeCommandMatches(recipe adapterRecipe, dir string, v PrivateVoice) bool {
	modelfile := filepath.Join(dir, "Modelfile")
	if len(recipe.Command) != 5 || recipe.Command[0] != "ollama" || recipe.Command[1] != "create" || recipe.Command[2] != v.Model || recipe.Command[3] != "-f" {
		return false
	}
	return filepath.Clean(recipe.Command[4]) == modelfile
}

func verifyStoredRecipe(v PrivateVoice, artifactPath string) error {
	rawDir, ok := servingSubdir(v.Job, "recipe")
	if !ok {
		return errProof
	}
	path, ok := safeManifestPath(filepath.Join(rawDir, "adapter-recipe.json"), forgeRoot())
	if !ok {
		return errProof
	}
	body, e := os.ReadFile(path)
	if e != nil {
		return errProof
	}
	digest := sha256.Sum256(body)
	if fmt.Sprintf("%x", digest[:]) != v.Materialized {
		return errProof
	}
	recipe, e := decodeRecipe(body)
	if e != nil || !storedRecipeIdentityMatches(recipe, v, artifactPath) {
		return errProof
	}
	dir := filepath.Dir(path)
	if err := recipeFilesMatch(recipe.Files, filepath.Join(dir, "Modelfile")); err != nil {
		return errProof
	}
	if !storedRecipeCommandMatches(recipe, dir, v) {
		return errProof
	}
	checked := checkedAdapter{BaseModelID: recipe.BaseModel, BaseDigest: recipe.BaseDigest, Format: recipe.AdapterFormat}
	return verifyModelfileBody(filepath.Join(dir, "Modelfile"), checked, artifactPath)
}
