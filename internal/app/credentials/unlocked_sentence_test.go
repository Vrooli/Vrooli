package credentials

import (
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/securestore"
)

func TestUnlockPromisesOnlyWhatIsRemembered(t *testing.T) {
	const promise = "will not prompt"
	if got := unlockedSentence(securestore.StoreStatus{UnlockCache: "/run/x"}); !strings.Contains(got, promise) {
		t.Errorf("a remembered unlock: %q", got)
	}
	if got := unlockedSentence(securestore.StoreStatus{}); strings.Contains(got, promise) || !strings.Contains(got, "this command only") {
		t.Errorf("an unlock that is not remembered: %q", got)
	}
}
