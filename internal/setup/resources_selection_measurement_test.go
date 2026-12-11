package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
)

func BenchmarkDefaultSetupResourceSelection(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	manifest, err := scenario.LoadServiceManifest(filepath.Join(root, ".vrooli", "service.json"))
	if err != nil {
		b.Fatal(err)
	}
	choices := map[string]any{}
	for name, dependency := range manifest.Dependencies.Resources {
		if dependency.Enabled && !dependency.Required {
			choices[name] = map[string]bool{"enabled": true}
		}
	}
	if len(choices) == 0 {
		b.Fatal("current project has no enabled optional resources to measure")
	}

	for _, tc := range []struct {
		name        string
		withChoices bool
	}{
		{name: "clean_default"},
		{name: "explicit_optional", withChoices: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.Setenv("VROOLI_STORAGE_ROOT", b.TempDir())
			home := b.TempDir()
			b.Setenv("HOME", home)
			if tc.withChoices {
				patch, marshalErr := json.Marshal(map[string]any{"resources": choices})
				if marshalErr != nil {
					b.Fatal(marshalErr)
				}
				state := operatorstate.New(operatorstate.ConfigForOperator(root, home))
				if _, applyErr := state.Apply(context.Background(), patch); applyErr != nil {
					b.Fatal(fmt.Errorf("seed explicit optional resource choices: %w", applyErr))
				}
			}
			selection, selectErr := defaultSetupResourceSelection(context.Background(), root, home)
			if selectErr != nil {
				b.Fatal(selectErr)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, selectErr := defaultSetupResourceSelection(context.Background(), root, home); selectErr != nil {
					b.Fatal(selectErr)
				}
			}
			b.ReportMetric(float64(len(selection.names)), "selected/op")
		})
	}
}
