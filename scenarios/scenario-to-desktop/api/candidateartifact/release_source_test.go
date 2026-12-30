package candidateartifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func publisherSourceFixture(t *testing.T, declared, notice string) (*fakeSource, map[string]string) {
	t.Helper()
	archive := sourceArchive(t, map[string]string{
		"scenarios/demo/.vrooli/service.json": fmt.Sprintf(`{"service":{"name":"demo","license":%q}}`, declared),
		"scenarios/demo/LICENSE":              notice,
	})
	bundle := sha256.Sum256(archive)
	release := strings.Repeat("d", 64)
	commit := strings.Repeat("a", 40)
	metadata := ReleaseMetadata{
		Scenario: "demo", GOOS: "linux", GOARCH: "amd64",
		ClosureDigest: "sha256:" + strings.Repeat("e", 64), ReleaseDigest: release,
		Complete: true, SourceCommit: commit, SourceSnapshot: "pinned-git-commit",
		SourceContentManifestSHA: strings.Repeat("b", 64), BundleSHA256: fmt.Sprintf("%x", bundle), BundleSize: int64(len(archive)),
	}
	noticeSum := sha256.Sum256([]byte(notice))
	inputs := map[string]string{
		"desktop.license": declared, "desktop.notice_sha256": fmt.Sprintf("sha256:%x", noticeSum[:]),
		"source.scenario": "demo", "source.commit": commit, "source.release_digest": release, "source.bundle_sha256": metadata.BundleSHA256,
	}
	return &fakeSource{archive: archive, metadata: metadata}, inputs
}

func TestVerifyPublisherNoticeSourceMatchesPinnedSourceAndRejectsChangedEvidence(t *testing.T) {
	provider, inputs := publisherSourceFixture(t, "TEST", testLicenseNotice)
	release, commit := inputs["source.release_digest"], inputs["source.commit"]
	if err := VerifyPublisherNoticeSource(context.Background(), provider, "demo", commit, release, inputs); err != nil {
		t.Fatalf("matched pinned source refused: %v", err)
	}
	for name, tc := range map[string]struct {
		mutate func(map[string]string)
		want   string
	}{
		"license declaration": {func(v map[string]string) { v["desktop.license"] = "OTHER" }, "license declaration differs from the pinned source release"},
		"notice digest":       {func(v map[string]string) { v["desktop.notice_sha256"] = "sha256:" + strings.Repeat("f", 64) }, "publisher notice differs from the pinned source release"},
		"source bundle":       {func(v map[string]string) { v["source.bundle_sha256"] = strings.Repeat("f", 64) }, "source bundle differs from the pinned source release"},
		"source scenario":     {func(v map[string]string) { v["source.scenario"] = "other" }, "source provenance differs from the approved candidate"},
	} {
		t.Run(name, func(t *testing.T) {
			changed := cloneStringMap(inputs)
			tc.mutate(changed)
			if err := VerifyPublisherNoticeSource(context.Background(), provider, "demo", commit, release, changed); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("changed evidence result = %v, want %q", err, tc.want)
			}
		})
	}
	if err := VerifyPublisherNoticeSource(context.Background(), nil, "demo", commit, release, inputs); err == nil || !strings.Contains(err.Error(), "source verifier is unavailable") {
		t.Fatalf("missing provider result = %v", err)
	}
	t.Run("changed archive bytes", func(t *testing.T) {
		changed := *provider
		changed.archive = sourceArchive(t, map[string]string{
			"scenarios/demo/.vrooli/service.json": `{"service":{"name":"demo","license":"TEST"}}`,
			"scenarios/demo/LICENSE":              "Changed publisher terms.\n",
		})
		if err := VerifyPublisherNoticeSource(context.Background(), &changed, "demo", commit, release, inputs); err == nil || !strings.Contains(err.Error(), "do not match the pinned release") {
			t.Fatalf("changed archive result = %v", err)
		}
	})
	t.Run("pinned source declaration differs", func(t *testing.T) {
		other, otherInputs := publisherSourceFixture(t, "OTHER", testLicenseNotice)
		changed := cloneStringMap(otherInputs)
		changed["desktop.license"] = "TEST"
		if err := VerifyPublisherNoticeSource(context.Background(), other, "demo", changed["source.commit"], changed["source.release_digest"], changed); err == nil || !strings.Contains(err.Error(), "license declaration differs from the pinned source release") {
			t.Fatalf("changed source declaration result = %v", err)
		}
	})
}

func cloneStringMap(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
