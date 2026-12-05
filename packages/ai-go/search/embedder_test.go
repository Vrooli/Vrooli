package aisearch

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"testing"
)

func TestPinnedRecipeEmbedderCentersFullVectorBeforeProjection(t *testing.T) {
	input := validEmbeddingRecipeInput()
	input.ModelID = "nomic-embed-text:latest"
	input.Projection = CenteredPrefix768Projection
	input.Dimensions = 2
	recipe, err := NewEmbeddingRecipe(input)
	if err != nil {
		t.Fatal(err)
	}
	embedder, err := NewPinnedRecipeEmbedder(recipe)
	if err != nil {
		t.Fatal(err)
	}
	cli := embedder.(*cliEmbedder)
	if cli.EmbedRecipe() != recipe.ID() {
		t.Fatalf("projected embedding lacks canonical recipe identity")
	}
	full := make([]float64, 768)
	full[0], full[1], full[2] = 3, -1, 2
	cli.run = func(_ context.Context, args []string, _ []byte) ([]byte, error) {
		if slices.Contains(args, "--dimensions") {
			t.Fatalf("centered projection requires the full vector: %q", args)
		}
		return json.Marshal(cliEmbedResponse{Embedding: full})
	}
	vector, err := cli.EmbedQuery(t.Context(), "query")
	mean := 4.0 / 768.0
	a, b := 3-mean, -1-mean
	norm := math.Hypot(a, b)
	if err != nil || len(vector) != 2 || math.Abs(vector[0]-a/norm) > 1e-12 || math.Abs(vector[1]-b/norm) > 1e-12 {
		t.Fatalf("centered prefix = %v, %v", vector, err)
	}
	if _, err := centeredPrefix768(full[:2], 2); err == nil {
		t.Fatal("accepted an already projected vector")
	}
	if _, err := centeredPrefix768(make([]float64, 768), 2); err == nil {
		t.Fatal("accepted a zero-norm projection")
	}
}

const fixtureNomicEmbeddingModel = "fixture-nomic-embed-model:latest"

func TestTaskPrefixesFor(t *testing.T) {
	cases := []struct {
		model        string
		query, docpx string
	}{
		{fixtureNomicEmbeddingModel, "search_query: ", "search_document: "},
		{"FIXTURE-NOMIC-EMBED-MODEL:latest", "search_query: ", "search_document: "},
		{"snowflake-arctic-embed:110m", "Represent this sentence for searching relevant passages: ", ""},
		{"snowflake-arctic-embed:110m-m-fp16", "Represent this sentence for searching relevant passages: ", ""},
		{"snowflake-arctic-embed:137m", "Represent this sentence for searching relevant passages: ", ""},
		{"SNOWFLAKE-ARCTIC-EMBED:137m-m-long-fp16", "Represent this sentence for searching relevant passages: ", ""},
		{"snowflake-arctic-embed:latest", "", ""},
		{"embeddinggemma:latest", "task: search result | query: ", "title: none | text: "},
		{"mxbai-embed-large", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		q, d := TaskPrefixesFor(c.model)
		if q != c.query || d != c.docpx {
			t.Errorf("TaskPrefixesFor(%q) = (%q,%q); want (%q,%q)", c.model, q, d, c.query, c.docpx)
		}
	}
}

func TestArcticTaskPrefixChangesOptInRecipe(t *testing.T) {
	cfg := Config{EmbedModel: "snowflake-arctic-embed:110m"}
	if got := embedderRecipe(NewEmbedderForConfig(cfg)); got != "" {
		t.Fatalf("default Arctic recipe = %q, want symmetric embedding", got)
	}
	cfg.EmbedTaskPrefix = true
	want := "model=snowflake-arctic-embed:110m|q=Represent this sentence for searching relevant passages: |d="
	if got := embedderRecipe(NewEmbedderForConfig(cfg)); got != want {
		t.Fatalf("opt-in Arctic recipe = %q, want %q", got, want)
	}
}

// capturingRunner records the stdin handed to each embed invocation so a test
// can assert the task prefix the embedder applied.
func capturingRunner(seen *[]string) EmbedRunner {
	return func(_ context.Context, _ []string, stdin []byte) ([]byte, error) {
		*seen = append(*seen, string(stdin))
		return []byte(`{"embedding":[0.1,0.2,0.3]}`), nil
	}
}

func TestCLIEmbedderAppliesTaskPrefixes(t *testing.T) {
	var seen []string
	e := NewEmbedderWithRunnerPrefixed(fixtureNomicEmbeddingModel, capturingRunner(&seen))

	te, ok := e.(TaskEmbedder)
	if !ok {
		t.Fatal("prefixed fixture embedder must implement TaskEmbedder")
	}
	if _, err := te.EmbedQuery(context.Background(), "list scenarios"); err != nil {
		t.Fatal(err)
	}
	if _, err := te.EmbedDocument(context.Background(), "vrooli scenario list"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Embed(context.Background(), "ping"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"search_query: list scenarios",
		"search_document: vrooli scenario list",
		"ping", // symmetric Embed applies no prefix
	}
	if len(seen) != len(want) {
		t.Fatalf("captured %d inputs, want %d: %q", len(seen), len(want), seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("input[%d] = %q; want %q", i, seen[i], want[i])
		}
	}
}

func TestEmbedderWithEmptyPrefixesIsSymmetric(t *testing.T) {
	var seen []string
	// NewEmbedderWithRunner derives prefixes from the model, so to force symmetric
	// we construct the prefixes explicitly via the unexported path used by
	// NewEmbedderWithPrefixes — mirror it here with the runner seam.
	e := &cliEmbedder{bin: defaultEmbedderBin, model: fixtureNomicEmbeddingModel, role: DefaultEmbedRole, run: capturingRunner(&seen), queryPrefix: "", docPrefix: ""}
	te := TaskEmbedder(e)
	if _, err := te.EmbedQuery(context.Background(), "q"); err != nil {
		t.Fatal(err)
	}
	if _, err := te.EmbedDocument(context.Background(), "d"); err != nil {
		t.Fatal(err)
	}
	if seen[0] != "q" || seen[1] != "d" {
		t.Errorf("empty-prefix embedder must pass text verbatim, got %q", seen)
	}
}

func TestCLIEmbedderUsesRole(t *testing.T) {
	var gotArgs []string
	run := func(_ context.Context, args []string, _ []byte) ([]byte, error) {
		gotArgs = append([]string(nil), args...)
		return []byte(`{"embedding":[0.1,0.2,0.3]}`), nil
	}
	e := newEmbedderWithRoleAndPrefixes(DefaultEmbedModel, "embedding.default", "", "", run)
	if _, err := e.Embed(context.Background(), "ping"); err != nil {
		t.Fatal(err)
	}
	want := []string{defaultEmbedderBin, "gateway", "embed", "--role", "embedding.default", "--json", "--input-stdin"}
	if len(gotArgs) != len(want) {
		t.Fatalf("args = %v, want %v", gotArgs, want)
	}
	for i := range want {
		if gotArgs[i] != want[i] {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	}
}

// nonTaskEmbedder implements only the base Embedder; the role-aware helpers must
// fall back to Embed for it (back-compat with existing fakes / symmetric models).
type nonTaskEmbedder struct{ calls int }

func (e *nonTaskEmbedder) Embed(context.Context, string) ([]float64, error) {
	e.calls++
	return []float64{1}, nil
}
func (e *nonTaskEmbedder) Available(context.Context) bool { return true }

func TestRoleHelpersFallBackToEmbed(t *testing.T) {
	e := &nonTaskEmbedder{}
	if _, err := embedQueryText(context.Background(), e, "q"); err != nil {
		t.Fatal(err)
	}
	if _, err := embedDocumentText(context.Background(), e, "d"); err != nil {
		t.Fatal(err)
	}
	if e.calls != 2 {
		t.Errorf("expected 2 fallback Embed calls, got %d", e.calls)
	}
}

func TestPinnedRecipeEmbedderUsesExactGatewayIdentityAndInstructions(t *testing.T) {
	input := validEmbeddingRecipeInput()
	input.ModelID = "snowflake-arctic-embed:110m"
	input.Dimensions = 256
	input.Projection = OllamaDimensionsProjection
	input.QueryInstruction = "Represent this sentence for searching relevant passages: "
	input.DocumentInstruction = "none"
	recipe, err := NewEmbeddingRecipe(input)
	if err != nil {
		t.Fatal(err)
	}
	embedder, err := NewPinnedRecipeEmbedder(recipe)
	if err != nil {
		t.Fatal(err)
	}
	cli := embedder.(*cliEmbedder)
	var seen []string
	cli.run = func(_ context.Context, args []string, stdin []byte) ([]byte, error) {
		want := []string{defaultEmbedderBin, "gateway", "embed", "--model", input.ModelID,
			"--expected-artifact-digest", input.ArtifactSHA256, "--require-loopback", "--dimensions", "256", "--json", "--input-stdin"}
		if !slices.Equal(args, want) {
			t.Fatalf("gateway args = %q, want %q", args, want)
		}
		seen = append(seen, string(stdin))
		return []byte(`{"embedding":[0.1]}`), nil
	}
	if _, err := cli.EmbedQuery(t.Context(), "query"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.EmbedDocument(t.Context(), "document"); err != nil {
		t.Fatal(err)
	}
	if want := []string{input.QueryInstruction + "query", "document"}; !slices.Equal(seen, want) {
		t.Fatalf("gateway inputs = %q, want %q", seen, want)
	}
}

func TestPinnedRecipeEmbedderRejectsUnconfirmedOverflowPolicy(t *testing.T) {
	input := validEmbeddingRecipeInput()
	input.Truncation = RejectEmbeddingOverflow
	recipe, err := NewEmbeddingRecipe(input)
	if err != nil {
		t.Fatal(err)
	}
	embedder, err := NewPinnedRecipeEmbedder(recipe)
	if err != nil {
		t.Fatal(err)
	}
	cli := embedder.(*cliEmbedder)
	if cli.EmbedRecipe() != recipe.ID() {
		t.Fatalf("strict embedder recipe = %q, want %q", cli.EmbedRecipe(), recipe.ID())
	}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"embedding":[0.1]}`, false},
		{`{"embedding":[0.1],"truncated":true}`, false},
		{`{"embedding":[0.1],"truncated":false}`, true},
	} {
		cli.run = func(_ context.Context, args []string, _ []byte) ([]byte, error) {
			if !slices.Contains(args, "--reject-overflow") {
				t.Fatalf("strict recipe omitted overflow rejection: %q", args)
			}
			return []byte(tc.body), nil
		}
		vector, err := cli.EmbedDocument(t.Context(), "document")
		if (err == nil) != tc.want || (len(vector) > 0) != tc.want {
			t.Fatalf("response %s returned vector %v, error %v", tc.body, vector, err)
		}
	}
}
