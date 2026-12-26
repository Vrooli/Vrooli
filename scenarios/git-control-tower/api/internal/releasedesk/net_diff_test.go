package releasedesk

import (
	"strings"
	"testing"
)

func TestFilePatchUsesPinnedTreesAndSnapshotMembership(t *testing.T) {
	h := newHarness(t)
	_, snap := h.desk(h.open().ID)
	h.repo.write("scenarios/alpha/README.md", "only in working tree\n")
	before := h.repo.state()
	patch, err := h.svc.FilePatch(h.ctx, snap, "scenarios/alpha", "scenarios/alpha/README.md")
	if err != nil || !strings.Contains(patch, "+Compare branches.") || !strings.Contains(patch, "-Alpha tracks deliveries.") || strings.Contains(patch, "working tree") {
		t.Fatalf("pinned patch: %q, %v", patch, err)
	}
	if h.repo.state() != before {
		t.Fatal("reading a patch changed repository state")
	}
	n := len(h.git.argv())
	for _, path := range []string{"packages/kit/index.ts", ":(glob)**", "--output=foo"} {
		if _, err := h.svc.FilePatch(h.ctx, snap, "scenarios/alpha", path); err == nil {
			t.Fatalf("accepted path outside the selected area: %q", path)
		}
	}
	if len(h.git.argv()) != n {
		t.Fatal("an unlisted path reached git")
	}
}
