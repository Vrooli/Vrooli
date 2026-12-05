package aisearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// EmbedRunner runs the embedder subprocess. Injectable so tests substitute a
// fake without shelling out.
type EmbedRunner func(ctx context.Context, args []string, stdin []byte) ([]byte, error)

type cliEmbedder struct {
	expectedDigest string
	pinnedRecipeID string
	rejectOverflow bool
	centeredWidth  int
	dimensions     int
	bin            string
	model          string
	role           string
	run            EmbedRunner
	// queryPrefix / docPrefix are the asymmetric task-instruction prefixes some
	// embedding models require (see TaskPrefixesFor). Empty means symmetric.
	queryPrefix string
	docPrefix   string
}

// OllamaDimensionsProjection requests a reduced width from Ollama's embed API.
const OllamaDimensionsProjection = "ollama-api-dimensions"

// CenteredPrefix768Projection applies Nomic v1.5's centered projection to a
// full-width vector before returning the requested number of coordinates.
const CenteredPrefix768Projection = "centered-prefix-768-l2-v1"

// RejectEmbeddingOverflow tells the Ollama runtime to reject oversized input.
const RejectEmbeddingOverflow = "reject-overflow"

// NewPinnedRecipeEmbedder applies the immutable recipe instructions and
// requires the gateway to verify the model digest on each call.
func NewPinnedRecipeEmbedder(recipe EmbeddingRecipe) (Embedder, error) {
	input, err := recipe.Input()
	if err != nil {
		return nil, err
	}
	query, document := input.QueryInstruction, input.DocumentInstruction
	if query == "none" {
		query = ""
	}
	if document == "none" {
		document = ""
	}
	var dimensions, centeredWidth int
	switch input.Projection {
	case "", "none":
	case OllamaDimensionsProjection:
		dimensions = input.Dimensions
	case CenteredPrefix768Projection:
		if input.Dimensions < 2 || input.Dimensions >= 768 {
			return nil, fmt.Errorf("centered 768-coordinate projection requires an output width from 2 through 767")
		}
		centeredWidth = input.Dimensions
	default:
		return nil, fmt.Errorf("unsupported Ollama embedding projection %q", input.Projection)
	}
	rejectOverflow := input.Truncation == RejectEmbeddingOverflow
	var pinnedRecipeID string
	if rejectOverflow || centeredWidth != 0 {
		pinnedRecipeID = recipe.ID()
	}
	return &cliEmbedder{
		bin: defaultEmbedderBin, model: input.ModelID, run: runLocalCLI,
		queryPrefix: query, docPrefix: document, expectedDigest: input.ArtifactSHA256, dimensions: dimensions,
		pinnedRecipeID: pinnedRecipeID, rejectOverflow: rejectOverflow, centeredWidth: centeredWidth,
	}, nil
}

const defaultEmbedderBin = "resource-ollama"

// TaskPrefixesFor returns the (query, document) task-instruction prefixes an
// asymmetric embedding model is trained to expect, or ("","") for a symmetric
// model. The current embedding.default target is the salient case: it was
// trained with "search_query:" on the query side and "search_document:" on the
// indexed-passage side, and retrieval quality drops markedly when neither is
// applied (it silently falls back to the model's clustering behavior). The drop
// is worst for a short, terse corpus matched against long natural-language
// queries (exactly cli-health's command index). Only models we can attribute
// with confidence get a prefix; everything else stays symmetric so we never
// mis-prefix an unknown model.
func TaskPrefixesFor(model string) (query, document string) {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(m, "nomic-embed"):
		return "search_query: ", "search_document: "
	case m == "embeddinggemma:latest":
		return "task: search result | query: ", "title: none | text: "
	case m == "snowflake-arctic-embed:110m", m == "snowflake-arctic-embed:110m-m-fp16",
		m == "snowflake-arctic-embed:137m", m == "snowflake-arctic-embed:137m-m-long-fp16":
		// Snowflake's m and m-long model cards apply the instruction only to queries.
		return "Represent this sentence for searching relevant passages: ", ""
	default:
		return "", ""
	}
}

// NewEmbedder returns the production CLI-backed Embedder. It shells out to
// `resource-ollama gateway embed` (lifted verbatim from cli-health) and is
// SYMMETRIC (no task prefix) — the legacy behavior — so existing collections are
// never silently invalidated. Opt into asymmetric task prefixes via config
// (Config.EmbedTaskPrefix → NewEmbedderForConfig) or explicitly with
// NewEmbedderWithPrefixes; an adopter that flips it on must reindex (the
// recipe-aware drift hash detects the change and re-embeds automatically).
func NewEmbedder(model string) Embedder {
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	return &cliEmbedder{
		bin:   defaultEmbedderBin,
		model: model,
		role:  DefaultEmbedRole,
		run:   runLocalCLI,
	}
}

// NewEmbedderForConfig returns the embedder a Config asks for: prefixed
// (asymmetric, via TaskPrefixesFor) when cfg.EmbedTaskPrefix is set AND the
// model has known prefixes, symmetric otherwise. This is the constructor the
// engine assemblers (NewDenseEngine / NewHybridEngine) use so the prefix is a
// per-adopter, env-gated decision rather than a silent global default.
func NewEmbedderForConfig(cfg Config) Embedder {
	model := cfg.EmbedModel
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	role := strings.TrimSpace(cfg.EmbedRole)
	if role == "" {
		role = DefaultEmbedRole
	}
	if cfg.EmbedTaskPrefix {
		if qp, dp := TaskPrefixesFor(model); qp != "" || dp != "" {
			return newEmbedderWithRoleAndPrefixes(model, role, qp, dp, runLocalCLI)
		}
	}
	return newEmbedderWithRoleAndPrefixes(model, role, "", "", runLocalCLI)
}

// NewEmbedderWithPrefixes returns the production CLI-backed Embedder with the
// task prefixes supplied explicitly rather than derived from the model name.
// Pass ("","") to force symmetric embedding (e.g. to A/B the prefix effect, or
// for a model whose prefixes TaskPrefixesFor does not yet know).
func NewEmbedderWithPrefixes(model, queryPrefix, docPrefix string) Embedder {
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	return &cliEmbedder{
		bin:         defaultEmbedderBin,
		model:       model,
		role:        DefaultEmbedRole,
		run:         runLocalCLI,
		queryPrefix: queryPrefix,
		docPrefix:   docPrefix,
	}
}

// NewEmbedderWithRunner returns a SYMMETRIC Embedder with an injected runner
// (tests). Use NewEmbedderWithRunnerPrefixed to exercise the task-prefix path.
func NewEmbedderWithRunner(model string, run EmbedRunner) Embedder {
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	return &cliEmbedder{bin: defaultEmbedderBin, model: model, role: DefaultEmbedRole, run: run}
}

// NewEmbedderWithRunnerPrefixed returns an Embedder with an injected runner that
// applies the model's task prefixes (tests).
func NewEmbedderWithRunnerPrefixed(model string, run EmbedRunner) Embedder {
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	qp, dp := TaskPrefixesFor(model)
	return &cliEmbedder{bin: defaultEmbedderBin, model: model, role: DefaultEmbedRole, run: run, queryPrefix: qp, docPrefix: dp}
}

func newEmbedderWithRoleAndPrefixes(model, role, queryPrefix, docPrefix string, run EmbedRunner) Embedder {
	if strings.TrimSpace(model) == "" {
		model = DefaultEmbedModel
	}
	if strings.TrimSpace(role) == "" {
		role = DefaultEmbedRole
	}
	return &cliEmbedder{bin: defaultEmbedderBin, model: model, role: role, run: run, queryPrefix: queryPrefix, docPrefix: docPrefix}
}

// runLocalCLI is the shared default subprocess runner behind both the embedder
// (EmbedRunner) and the LLM reranker (GenerateRunner) — they shell out the same
// way (resource-ollama gateway {embed,generate}), so the plumbing lives here
// once. It runs args[0] with args[1:], pipes stdin when present, and surfaces
// stderr in the error so a failed gateway call is diagnosable.
func runLocalCLI(ctx context.Context, args []string, stdin []byte) ([]byte, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, err
		}
		return nil, fmt.Errorf("%s: %w", msg, err)
	}
	return stdout.Bytes(), nil
}

type cliEmbedResponse struct {
	Embedding []float64 `json:"embedding"`
	Truncated *bool     `json:"truncated"`
}

// Embed embeds text symmetrically (no task prefix). It is kept for the generic
// Embedder contract and the availability ping; the read path and reconciler use
// the role-aware EmbedQuery / EmbedDocument so an asymmetric model embeds in its
// trained role.
func (e *cliEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	return e.embed(ctx, "", text)
}

// EmbedQuery embeds text in the query role (TaskEmbedder).
func (e *cliEmbedder) EmbedQuery(ctx context.Context, text string) ([]float64, error) {
	return e.embed(ctx, e.queryPrefix, text)
}

// EmbedDocument embeds text in the indexed-passage role (TaskEmbedder).
func (e *cliEmbedder) EmbedDocument(ctx context.Context, text string) ([]float64, error) {
	return e.embed(ctx, e.docPrefix, text)
}

func (e *cliEmbedder) embed(ctx context.Context, prefix, text string) ([]float64, error) {
	if e.run == nil {
		return nil, errors.New("embedder runner is not configured")
	}
	role := strings.TrimSpace(e.role)
	if role == "" {
		role = DefaultEmbedRole
	}
	args := []string{e.bin, "gateway", "embed"}
	if e.expectedDigest != "" {
		args = append(args, "--model", e.model, "--expected-artifact-digest", e.expectedDigest, "--require-loopback")
	} else if strings.TrimSpace(e.model) != "" && strings.TrimSpace(e.model) != DefaultEmbedModel {
		args = append(args, "--model", e.model)
	} else {
		args = append(args, "--role", role)
	}
	if e.dimensions > 0 {
		args = append(args, "--dimensions", strconv.Itoa(e.dimensions))
	}
	if e.rejectOverflow {
		args = append(args, "--reject-overflow")
	}
	args = append(args, "--json", "--input-stdin")
	out, err := e.run(ctx, args, []byte(prefix+text))
	if err != nil {
		return nil, fmt.Errorf("resource-ollama gateway embed: %w", err)
	}
	var decoded cliEmbedResponse
	if err := json.Unmarshal(bytes.TrimSpace(out), &decoded); err != nil {
		return nil, fmt.Errorf("decode embed response: %w", err)
	}
	if len(decoded.Embedding) == 0 {
		return nil, errors.New("embed response contained no vector")
	}
	if e.rejectOverflow && (decoded.Truncated == nil || *decoded.Truncated) {
		return nil, errors.New("strict embedding response did not confirm an untruncated input")
	}
	if e.centeredWidth != 0 {
		return centeredPrefix768(decoded.Embedding, e.centeredWidth)
	}
	return decoded.Embedding, nil
}

func centeredPrefix768(vector []float64, width int) ([]float64, error) {
	if len(vector) != 768 {
		return nil, fmt.Errorf("centered projection received %d coordinates, want 768", len(vector))
	}
	origin := vector[0]
	var meanOffset float64
	for _, value := range vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, errors.New("centered projection received a non-finite coordinate")
		}
		meanOffset += value - origin
	}
	meanOffset /= float64(len(vector))
	prefix := make([]float64, width)
	var norm float64
	for i := range prefix {
		prefix[i] = (vector[i] - origin) - meanOffset
		norm = math.Hypot(norm, prefix[i])
	}
	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return nil, errors.New("centered projection has an invalid norm")
	}
	for i := range prefix {
		prefix[i] /= norm
	}
	return prefix, nil
}

// EmbedRecipe reports the immutable recipe ID for projected or strict recipes.
// Existing embedders keep their prefix-based identity.
func (e *cliEmbedder) EmbedRecipe() string {
	if e.pinnedRecipeID != "" {
		return e.pinnedRecipeID
	}
	if e.queryPrefix == "" && e.docPrefix == "" {
		return ""
	}
	return "model=" + e.model + "|q=" + e.queryPrefix + "|d=" + e.docPrefix
}

func (e *cliEmbedder) Available(ctx context.Context) bool {
	if e.run == nil {
		return false
	}
	_, err := e.Embed(ctx, "ping")
	return err == nil
}
