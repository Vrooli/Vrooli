//go:build unix

package modelinventory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAllocatedRootsDeduplicateAliasesAndHardlinks(t *testing.T) {
	base := t.TempDir()
	cache := filepath.Join(base, "cache")
	share := filepath.Join(base, "share")
	nested := filepath.Join(cache, "snapshots")
	for _, dir := range []string{nested, share} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	checkpoint := filepath.Join(cache, "model")
	require.NoError(t, os.WriteFile(checkpoint, []byte("model"), 0o600))
	require.NoError(t, os.Link(checkpoint, filepath.Join(share, "shared-weights")))
	sparse := filepath.Join(nested, "sparse")
	f, err := os.Create(sparse)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(1<<34))
	require.NoError(t, f.Close())
	alias := filepath.Join(base, "alias")
	require.NoError(t, os.Symlink(cache, alias))
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.WriteFile(outside, make([]byte, 1<<20), 0o600))
	escape := filepath.Join(cache, "outside-link")
	require.NoError(t, os.Symlink(outside, escape))

	report := Report{Coverage: Coverage{Status: "complete"}, Roots: []Root{
		{ID: "cache", Path: cache}, {ID: "share", Path: share},
		{ID: "nested", Path: nested}, {ID: "alias", Path: alias},
	}}
	measureRoots(context.Background(), &report, 100)

	blockSum := func(paths ...string) int64 {
		var sum int64
		for _, path := range paths {
			info, err := os.Lstat(path)
			require.NoError(t, err)
			_, b, err := allocated(info)
			require.NoError(t, err)
			sum += b
		}
		return sum
	}

	require.Equal(t, "complete", report.Coverage.Status)
	require.Equal(t, blockSum(cache, share, nested, checkpoint, sparse, escape), *report.AllocatedBytes)
	require.Equal(t, blockSum(cache, nested, checkpoint, sparse, escape), *report.Roots[0].AllocatedBytes)
	require.Equal(t, *report.Roots[0].AllocatedBytes, *report.Roots[3].AllocatedBytes)
	require.Equal(t, []string{"alias", "nested", "share"}, report.Roots[0].SharedWith)
	require.Equal(t, []string{"alias", "cache"}, report.Roots[1].SharedWith)
	require.Less(t, *report.AllocatedBytes, int64(1<<34))
}

func TestAllocationCoverageExposesEntryLimitAndBrokenRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "models")
	require.NoError(t, os.Mkdir(root, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "weights"), []byte("weights"), 0o600))
	absent := filepath.Join(base, "absent")
	broken := filepath.Join(base, "broken")
	require.NoError(t, os.Symlink(absent, broken))
	report := Report{Coverage: Coverage{Status: "complete"}, Roots: []Root{
		{Path: root}, {Path: absent}, {Path: broken},
	}}
	measureRoots(context.Background(), &report, 1)
	require.Equal(t, "partial", report.Coverage.Status)
	require.Equal(t, 1, report.Coverage.EntriesScanned)
	require.Equal(t, "partial", report.Roots[0].Status)
	require.Contains(t, report.Roots[0].Evidence, "entry limit")
	require.Equal(t, "absent", report.Roots[1].Status)
	require.Equal(t, "unknown", report.Roots[2].Status)
	require.Nil(t, report.Roots[2].AllocatedBytes)
}

func TestMatchingKnownPathUsesOwnerPolicyButHardlinkDoesNot(t *testing.T) {
	base := t.TempDir()
	weights := filepath.Join(base, "weights")
	hardlink := filepath.Join(base, "hardlink")
	alias := filepath.Join(base, "alias")
	require.NoError(t, os.WriteFile(weights, []byte("weights"), 0o600))
	require.NoError(t, os.Link(weights, hardlink))
	require.NoError(t, os.Symlink(weights, alias))
	report := Report{Coverage: Coverage{Status: "complete"}, Roots: []Root{
		{ID: "owner", Path: weights, Kind: "declared", Policy: Protected},
		{ID: "other", Path: hardlink, Kind: "known_path", Policy: Uncovered},
		{ID: "alias", Path: alias, Kind: "known_path", Policy: Uncovered},
	}}
	measureRoots(context.Background(), &report, 10)
	applyAliasPolicies(report.Roots)
	require.Equal(t, Uncovered, report.Roots[1].Policy)
	require.Equal(t, Protected, report.Roots[2].Policy)
	require.Equal(t, *report.Roots[0].AllocatedBytes, *report.AllocatedBytes)
	gaps := findings(report.Roots)
	require.Len(t, gaps, 1)
	require.Equal(t, "MODEL_RETENTION_UNCOVERED", gaps[0].Code)
	require.Equal(t, hardlink, gaps[0].Path)
}

func TestShareAliasCannotExpandScopeToGeneralHostRoot(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	require.NoError(t, os.Mkdir(home, 0o700))
	alias := filepath.Join(base, "general-tree")
	require.NoError(t, os.Symlink(home, alias))
	report := Report{Coverage: Coverage{Status: "complete"}, Roots: []Root{{Path: alias}}}
	measureRoots(t.Context(), &report, 100, home)

	require.Equal(t, "partial", report.Coverage.Status)
	require.Equal(t, "unknown", report.Roots[0].Status)
	require.Contains(t, report.Roots[0].Evidence, "outside the model inventory scope")
	require.Zero(t, report.Coverage.EntriesScanned)
	require.Nil(t, report.AllocatedBytes)
}

func TestGovernedHuggingFaceHubOnlyProtectsItsOwnCache(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	cache := filepath.Join(home, ".cache")
	hub := filepath.Join(cache, "huggingface", "hub")
	datasets := filepath.Join(cache, "huggingface", "datasets")
	for _, dir := range []string{hub, datasets, filepath.Join(base, ".vrooli")} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	require.NoError(t, os.WriteFile(filepath.Join(base, ".vrooli", "repo-contract.json"), []byte(`{
	  "storage":{"roots":[{
	    "id":"huggingface-cache","root":"$USER_HOME/.cache/huggingface/hub","max_bytes":"20GiB","max_age":"30d",
	    "lease_check":"model_pin","platforms":["linux","macos"],"tier":"regenerable","rationale":"protected model cache",
	    "proof":{"derived":true,"tool_recreates":true,"exact_root":true,"no_lease":true}
	  }]}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(hub, "model"), []byte("weights"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(datasets, "model"), []byte("weights"), 0o600))

	request := rootRequest{repoRoot: base, home: home, cache: cache, getenv: func(string) string { return "" }}
	report := Report{Coverage: Coverage{Status: "complete"}}
	request.appendGovernedModelRoots(&report)
	if len(report.Roots) == 0 {
		t.Skip("the model-pin cache declaration applies to Linux and macOS")
	}
	request.appendKnownRoots(&report)
	measureRoots(t.Context(), &report, 100)
	applyAliasPolicies(report.Roots)
	require.Equal(t, hub, report.Roots[0].Path)
	require.Equal(t, Protected, report.Roots[0].Policy)
	require.Equal(t, int64(20<<30), *report.Roots[0].BudgetBytes)
	require.Equal(t, "30d", report.Roots[0].BudgetMaxAge)

	gaps := findings(report.Roots)
	require.Len(t, gaps, 1)
	require.Equal(t, "MODEL_RETENTION_UNCOVERED", gaps[0].Code)
	require.Equal(t, datasets, gaps[0].Path)
}
