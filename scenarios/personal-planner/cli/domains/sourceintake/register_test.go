package sourceintake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
)

func TestImportRejectsNonRegularAndOversizedInputBeforeRequest(t *testing.T) {
	dir := t.TempDir()
	large := filepath.Join(dir, "oversized.json")
	require.NoError(t, os.WriteFile(large, []byte(strings.Repeat(" ", maxDeliveryBytes+1)), 0600))
	h := handlers{input: strings.NewReader(strings.Repeat(" ", maxDeliveryBytes+1))}
	for _, input := range []struct {
		path string
		want string
	}{
		{dir, "choose a regular file"},
		{large, "source delivery exceeds"},
		{"-", "source delivery exceeds"},
	} {
		op := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Flags:  map[string]string{"file": input.path},
			Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "file"}}},
		})
		_, err := h.importDelivery(op)
		require.ErrorContains(t, err, input.want)
	}
}
