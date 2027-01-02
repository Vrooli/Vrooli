package prose

import (
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type reqsessionCaptureInference struct {
	inferenceconnect.UnimplementedInferenceServiceHandler
	request *inferencev1.RunRequest
}

func (f *reqsessionCaptureInference) Run(_ context.Context, request *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	f.request = request.Msg
	return connect.NewResponse(&inferencev1.RunResponse{ValueJson: `"Measured gateway draft."`, Provider: "fixture", Model: "fixture-model"}), nil
}

func TestGatewayOnlyInference(t *testing.T) {
	t.Run("derives max output tokens from profile and routes only through ai-gateway [REQ:PS-P0-023]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "cap-sampler", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 1, MaxOutputTokens: 321},
			Budget:  Budget{MaxOutputTokens: 900}, GatewayRole: "write.human",
		})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{
			Key: "cap-budget", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 1}, Budget: Budget{MaxOutputTokens: 654},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cap-sampler", Query: "write", IncludeCandidates: true})
		require.NoError(t, err)
		require.Equal(t, 321, gw.calls[0].MaxOutputTokens)
		require.Equal(t, "write.human", gw.calls[0].Role)
		require.Equal(t, "profile", first.Candidates[0].Provenance.MaxOutputTokensSource)
		require.Equal(t, 321, first.Candidates[0].Provenance.MaxOutputTokensEffective)
		_, err = s.Generate(ctx, GenerateRequest{ProfileKey: "cap-budget", Query: "write", IncludeCandidates: true})
		require.NoError(t, err)
		require.Equal(t, 654, gw.calls[1].MaxOutputTokens)

		fixture := &reqsessionCaptureInference{}
		path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
		mux := http.NewServeMux()
		mux.Handle(path, handler)
		server := httptest.NewServer(mux)
		defer server.Close()
		httpService := newReqsessionService(t, HTTPGateway{BaseURL: server.URL})
		_, err = httpService.CreateProfile(ctx, Profile{
			Key: "gateway-profile", Mode: "agent", SelectionPolicy: "take_first",
			Locality: "local_only", GatewayRole: "write.human",
			Sampler: Sampler{Kind: "direct", K: 1, MaxOutputTokens: 432},
			Budget:  Budget{MaxOutputTokens: 900},
		})
		require.NoError(t, err)
		_, err = httpService.Generate(ctx, GenerateRequest{ProfileKey: "gateway-profile", Query: "sysnthetic gateway source", IncludeCandidates: true})
		require.NoError(t, err)
		require.NotNil(t, fixture.request)
		require.Equal(t, "write.human", fixture.request.GetRole())
		require.Equal(t, int32(432), fixture.request.GetMaxOutputTokens())
		require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fixture.request.GetProfile())
		require.Nil(t, (&inferencev1.RunRequest{}).ProtoReflect().Descriptor().Fields().ByName("model"), "the gateway request names no model")
		reqsessionNoVendorImports(t)
	})
}

func reqsessionNoVendorImports(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	forbidden := []string{"openai", "anthropic", "openrouter", "genai", "ollama"}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, entry.Name(), nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, spec := range file.Imports {
			path := strings.ToLower(strings.Trim(spec.Path.Value, `"`))
			for _, vendor := range forbidden {
				require.NotContains(t, path, vendor, entry.Name()+" must not call a vendor directly")
			}
		}
	}
}

func TestComparabilityEnforcement(t *testing.T) {
	t.Run("refuses candidate sets whose effective sampling keys or output token provenance differ [REQ:PS-P0-024]", func(t *testing.T) {
		base := textmetrics.SamplingKey{K: 2, TemperatureStance: "0.2", MaxOutputTokens: 256, MaxOutputTokenSource: "profile", MeasurementTier: "deterministic"}
		variants := []textmetrics.SamplingKey{
			{K: 3, TemperatureStance: "0.2", MaxOutputTokens: 256, MaxOutputTokenSource: "profile", MeasurementTier: "deterministic"},
			{K: 2, TemperatureStance: "0.5", MaxOutputTokens: 256, MaxOutputTokenSource: "profile", MeasurementTier: "deterministic"},
			{K: 2, TemperatureStance: "0.2", MaxOutputTokens: 128, MaxOutputTokenSource: "profile", MeasurementTier: "deterministic"},
			{K: 2, TemperatureStance: "0.2", MaxOutputTokens: 256, MaxOutputTokenSource: "role_policy", MeasurementTier: "deterministic"},
			{K: 2, TemperatureStance: "0.2", MaxOutputTokens: 256, MaxOutputTokenSource: "profile", MeasurementTier: "deterministic_and_semantic"},
		}
		require.NoError(t, textmetrics.Comparable(base, base))
		for _, variant := range variants {
			require.Error(t, textmetrics.Comparable(base, variant))
		}

		gw := &reqsessionGateway{effective: 256, source: "profile"}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "comparable", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2, TemperatureStance: "0.2", MaxOutputTokens: 256},
			Budget:  Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "comparable", Query: "one", IncludeCandidates: true})
		require.NoError(t, err)
		same, err := s.Generate(ctx, GenerateRequest{ProfileKey: "comparable", Query: "two", IncludeCandidates: true})
		require.NoError(t, err)
		require.NoError(t, s.CompareRounds(ctx, first.Round.ID, same.Round.ID))

		gw.source = "role_policy"
		sourceDiff, err := s.Generate(ctx, GenerateRequest{ProfileKey: "comparable", Query: "three", IncludeCandidates: true})
		require.NoError(t, err)
		require.Error(t, s.CompareRounds(ctx, first.Round.ID, sourceDiff.Round.ID))

		gw.source, gw.effective = "profile", 128
		valueDiff, err := s.Generate(ctx, GenerateRequest{ProfileKey: "comparable", Query: "four", IncludeCandidates: true})
		require.NoError(t, err)
		require.Error(t, s.CompareRounds(ctx, first.Round.ID, valueDiff.Round.ID))
	})
}

func TestSharedMetricsPackage(t *testing.T) {
	t.Run("publishes deterministic metrics as a standalone consumable package [REQ:PS-P0-030]", func(t *testing.T) {
		root, err := filepath.Abs("../../../../..")
		require.NoError(t, err)
		pkgDir := filepath.Join(root, "packages", "textmetrics")
		mod, err := os.ReadFile(filepath.Join(pkgDir, "go.mod"))
		require.NoError(t, err)
		require.Contains(t, string(mod), "module github.com/vrooli/textmetrics")
		require.NotContains(t, string(mod), "prose-studio")
		require.NotContains(t, string(mod), "replace github.com/vrooli/textmetrics")

		fset := token.NewFileSet()
		entries, err := os.ReadDir(pkgDir)
		require.NoError(t, err)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			file, err := parser.ParseFile(fset, filepath.Join(pkgDir, entry.Name()), nil, parser.ImportsOnly)
			require.NoError(t, err)
			for _, spec := range file.Imports {
				path := strings.Trim(spec.Path.Value, `"`)
				require.NotContains(t, path, "prose-studio", entry.Name()+" must not import the scenario API")
				require.NotContains(t, path, "github.com/vrooli/vrooli", entry.Name()+" must be consumable as a standalone module")
			}
		}

		texts := []string{"Concrete proof builds trust.", "A separate claim changes the angle."}
		_, first, err := textmetrics.AnalyzeSetSemantic(texts, [][]float64{{1, 0}, {0, 1}})
		require.NoError(t, err)
		items, second := textmetrics.AnalyzeSet(texts, nil)
		require.Len(t, items, 2)
		require.NotEmpty(t, first.Basis)
		require.NotEmpty(t, second.Basis)
		raw, err := json.Marshal(second)
		require.NoError(t, err)
		_, repeated := textmetrics.AnalyzeSet(texts, nil)
		repeatRaw, err := json.Marshal(repeated)
		require.NoError(t, err)
		require.JSONEq(t, string(raw), string(repeatRaw))
	})
}
