package permissionowners

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.RunApart(m, filepath.Join("..", "..", "..", "..", "..")))
}
