package models

import (
	"context"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestFreezeExplicitPartitions(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_FORGE_TEST") != "1" {
		t.Skip("requires Model Forge")
	}
	t.Setenv("MODEL_FORGE_DATA_ROOT", t.TempDir())
	a := Sample{ID: "spring", SampleFields: SampleFields{Text: "Open the green gate before the market starts.", Author: "Fictional author", Rights: "own", Evidence: "fixture", Local: true, Use: "train"}}
	b := a
	b.ID = "winter"
	b.Text = "When it snows, the shops close before sunset."
	b.Use = "holdout"
	run := newForgeRunner()
	m, e := freeze(t.Context(), func(ctx context.Context, args ...string) ([]byte, error) {
		out, err := run(ctx, args...)
		if err != nil {
			t.Log(err)
		}
		return out, err
	}, Corpus{ID: "market"}, []Sample{a, b})
	require.NoError(t, e)
	data, e := os.ReadFile(m)
	require.NoError(t, e)
	t.Log("manifest sha256", checksum(string(data)))
}
