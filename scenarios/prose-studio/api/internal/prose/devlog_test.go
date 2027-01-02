package prose

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

const devlogBrief = "Turn this week's commits into a short devlog for other developers."

func devlogSituation(t *testing.T, studio *Studio) Situation {
	t.Helper()
	list, err := studio.Situations(t.Context())
	require.NoError(t, err)
	for _, situation := range list {
		if situation.ID == "devlog" {
			return situation
		}
	}
	t.Fatal("devlog situation is not listed")
	return Situation{}
}

// repoRoot walks up from the package working directory to the checkout root so
// source paths can be checked without depending on a fixed number of parents.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not find repository root from %s", dir)
		}
		dir = parent
	}
}

func TestDevlogSituationAndSources(t *testing.T) {
	service, _ := newTestService(t)
	devlog := devlogSituation(t, NewStudio(service))
	require.Equal(t, "Development log", devlog.Title)
	require.Equal(t, []string{"x-dev-log", "writing-standards", "creative-pairs"}, devlog.Skills)
	require.NotEmpty(t, devlog.Instructions)
	require.NotEmpty(t, devlog.Examples)
	require.NoError(t, devlog.validate())

	root := repoRoot(t)
	require.NotEmpty(t, devlog.Sources)
	for _, source := range devlog.Sources {
		require.False(t, strings.Contains(source, "://"), "source must be local: %q", source)
		info, err := os.Stat(filepath.Join(root, source))
		require.NoError(t, err, "source %q must exist from repo root %s", source, root)
		require.False(t, info.IsDir(), "source %q must be a file", source)
		require.Positive(t, info.Size(), "source %q must not be empty", source)
	}
}

func TestDevlogNamedRouting(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	service.gateway = unavailableRouter{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE}

	list, err := studio.Situations(t.Context())
	require.NoError(t, err)
	rankSituations(list, devlogBrief)
	require.Equal(t, "devlog", list[0].ID)

	r := Run{Request: Brief{Message: devlogBrief}}
	require.NoError(t, studio.route(t.Context(), &r))
	require.NotNil(t, r.Situation)
	require.Equal(t, "devlog", r.Situation.ID)
	require.Equal(t, "route by catalog name", r.Steps[0].Name)
}

func TestDevlogLocalSkillFallback(t *testing.T) {
	cause := errors.New("offline")
	out, err := checkoutGuidance("../..", []string{"x-dev-log", "writing-standards", "creative-pairs"}, cause)
	require.NoError(t, err)
	require.Len(t, out, 3)

	require.Contains(t, out[0], "Local skill snapshot · x-dev-log\n")
	require.Contains(t, out[0], "Interestingness Scoring")
	require.Contains(t, out[0], "Content Generation")
	require.Contains(t, out[0], "Guardrails")
	require.NotContains(t, out[0], "Focus Statement")

	require.Contains(t, out[1], "Local skill snapshot · writing-standards\n")
	require.Contains(t, out[1], "The shared core")
	require.NotContains(t, out[1], "The placement map")

	require.Contains(t, out[2], "Local skill snapshot · creative-pairs\n")
	require.Contains(t, out[2], "Design the comparison")
	require.NotContains(t, out[2], "Handoff and learning")

	_, err = checkoutGuidance("../..", []string{"../../etc/passwd"}, cause)
	require.ErrorIs(t, err, cause)
}

func TestDevlogGuidanceAssembly(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	devlog := devlogSituation(t, studio)
	cause := errors.New("offline")
	studio.skills = func(_ context.Context, names []string) ([]string, error) {
		return checkoutGuidance("../..", names, cause)
	}

	r := Run{
		Request:   Brief{Message: devlogBrief, Situation: "devlog", CreativeFreedom: "adaptive"},
		Situation: &devlog,
	}
	require.NoError(t, studio.addGuidance(t.Context(), &r))
	require.Equal(t, devlog.Instructions, r.Guidance[0])
	require.Equal(t, creativeDirections["adaptive"], r.Guidance[1])
	require.Contains(t, r.Guidance[2], "Example briefs for this format")

	joined := strings.Join(r.Guidance, "\n")
	for _, want := range []string{
		"Local skill snapshot · x-dev-log",
		"Interestingness Scoring",
		"Local skill snapshot · writing-standards",
		"The shared core",
		"Local skill snapshot · creative-pairs",
		"Design the comparison",
	} {
		require.Contains(t, joined, want)
	}
}
