package ffmpeg

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestPinnedArtifactIdentityAndPlatform(t *testing.T) {
	artifact := PinnedArtifact()
	if !SupportedPlatform("windows", "amd64") {
		t.Fatal("windows/amd64 must be supported")
	}
	for _, pair := range [][2]string{{"linux", "amd64"}, {"windows", "arm64"}, {"darwin", "arm64"}} {
		if SupportedPlatform(pair[0], pair[1]) {
			t.Fatalf("%s/%s must not be supported", pair[0], pair[1])
		}
	}
	identity := ArtifactIdentity(artifact)
	if len(identity) != 64 || identity != ArtifactIdentity(PinnedArtifact()) {
		t.Fatalf("unstable artifact identity %q", identity)
	}
	changed := artifact
	changed.FFprobeSHA256 = strings.Repeat("a", 64)
	if ArtifactIdentity(changed) == identity {
		t.Fatal("artifact identity ignored a member digest change")
	}
	if artifact.TreeBytes != artifact.FFmpegSize+artifact.FFprobeSize+artifact.LicenseSize+artifact.ReadmeSize {
		t.Fatalf("tree byte total %d does not equal member sizes", artifact.TreeBytes)
	}
}

func TestPlanRejectsUnsupportedSourcesAndLocalMismatch(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cases := []Source{
		{Kind: "url"},
		{Kind: SourceHTTPS, Path: "https://example.invalid/ffmpeg.zip"},
		{Kind: SourceLocalZip, Path: "relative.zip"},
		{Kind: SourceLocalZip, Path: ""},
	}
	for _, source := range cases {
		if _, err := Plan(ctx, PlanRequest{Home: home, Source: source}); !errors.Is(err, ErrUnsupportedSource) {
			t.Fatalf("source %+v error = %v, want ErrUnsupportedSource", source, err)
		}
	}
	wrong := filepath.Join(t.TempDir(), "wrong.zip")
	if err := os.WriteFile(wrong, []byte("not the archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Plan(ctx, PlanRequest{Home: home, Source: Source{Kind: SourceLocalZip, Path: wrong}}); err == nil || !strings.Contains(err.Error(), "length") {
		t.Fatalf("wrong local zip error = %v, want length refusal", err)
	}
	link := filepath.Join(t.TempDir(), "link.zip")
	if err := os.Symlink(wrong, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Plan(ctx, PlanRequest{Home: home, Source: Source{Kind: SourceLocalZip, Path: link}}); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("symlink local zip error = %v, want regular file refusal", err)
	}

	plan, err := Plan(ctx, PlanRequest{Home: home})
	if err != nil {
		t.Fatalf("pinned HTTPS plan: %v", err)
	}
	if plan.Action != ActionInstall || plan.SourceKind != string(SourceHTTPS) || plan.SourceURL != SourceURL ||
		plan.SystemPathChanges || plan.ElevationRequired || !plan.ExistingPreserved || len(plan.Files) != 4 {
		t.Fatalf("unexpected HTTPS plan: %+v", plan)
	}
	if !validDigest(plan.ReviewedDigest) {
		t.Fatalf("plan digest %q is not a SHA-256 hex digest", plan.ReviewedDigest)
	}
	inspected, err := Inspect(ctx, home)
	if err != nil || inspected.State != StateMissing {
		t.Fatalf("HTTPS plan must not install or download: state=%v err=%v", inspected.State, err)
	}
	if _, err := Recheck(ctx, PlanRequest{Home: home}, plan.ReviewedDigest); err != nil {
		t.Fatalf("Recheck exact digest: %v", err)
	}
	if _, err := Recheck(ctx, PlanRequest{Home: home}, strings.Repeat("0", 64)); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("Recheck wrong digest error = %v, want ErrPlanChanged", err)
	}
	if _, err := Apply(ctx, ApplyRequest{Home: home}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("Apply without approval error = %v, want ErrApprovalRequired", err)
	}
}

func TestApplyHTTPSRefusesWrongResponseWithoutTouchingRoot(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	plan, err := Plan(ctx, PlanRequest{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != SourceURL {
			t.Fatalf("requested URL %q, want pinned source", r.URL.String())
		}
		return &http.Response{StatusCode: http.StatusBadGateway, Status: "502 Bad Gateway", Body: io.NopCloser(strings.NewReader("")), Request: &http.Request{URL: r.URL}}, nil
	})}
	if _, err := Apply(ctx, ApplyRequest{
		Home: home, Source: Source{}, Approval: Approval{ReviewedDigest: plan.ReviewedDigest}, HTTPClient: client,
	}); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("HTTPS apply error = %v, want HTTP status refusal", err)
	}
	inspected, err := Inspect(ctx, home)
	if err != nil || inspected.State != StateMissing {
		t.Fatalf("failed HTTPS apply changed root: state=%v err=%v", inspected.State, err)
	}
	_, _, root, err := resolveRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(root))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+VersionDir+".stage-") {
			t.Fatalf("failed apply left staging entry %q", entry.Name())
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadArchiveBoundsAndHTTPS(t *testing.T) {
	ctx := context.Background()
	body := []byte("bounded-archive-bytes")
	okClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Status: "200 OK", ContentLength: int64(len(body)),
			Body: io.NopCloser(bytes.NewReader(body)), Request: &http.Request{URL: r.URL},
		}, nil
	})}
	dest := filepath.Join(t.TempDir(), "archive.zip")
	if err := downloadArchive(ctx, okClient, SourceURL, dest, int64(len(body))); err != nil {
		t.Fatalf("bounded HTTPS download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("downloaded bytes = %q err=%v", got, err)
	}

	for _, tc := range []struct {
		name    string
		body    []byte
		length  int64
		status  int
		wantErr string
	}{
		{name: "oversize", body: []byte(strings.Repeat("x", 32)), length: -1, status: http.StatusOK, wantErr: "exceeds"},
		{name: "short", body: []byte("short"), length: -1, status: http.StatusOK, wantErr: "length"},
		{name: "content-length", body: body, length: int64(len(body)) + 1, status: http.StatusOK, wantErr: "content length"},
		{name: "status", body: body, length: int64(len(body)), status: http.StatusNotFound, wantErr: "404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tc.status, Status: fmt.Sprintf("%d %s", tc.status, http.StatusText(tc.status)), ContentLength: tc.length,
					Body: io.NopCloser(bytes.NewReader(tc.body)), Request: &http.Request{URL: r.URL},
				}, nil
			})}
			target := filepath.Join(t.TempDir(), "archive.zip")
			err := downloadArchive(ctx, client, SourceURL, target, int64(len(body)))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("download error = %v, want %q", err, tc.wantErr)
			}
			if _, statErr := os.Lstat(target); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("failed download left %s: %v", target, statErr)
			}
		})
	}

	redirectClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		header := make(http.Header)
		header.Set("Location", SourceURL)
		return &http.Response{
			StatusCode: http.StatusFound, Status: "302 Found", Header: header,
			Body: io.NopCloser(strings.NewReader("")), Request: &http.Request{URL: r.URL},
		}, nil
	})}
	if err := downloadArchive(ctx, redirectClient, SourceURL, filepath.Join(t.TempDir(), "archive.zip"), int64(len(body))); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect refusal error = %v", err)
	}
	if err := downloadArchive(ctx, okClient, "https://example.invalid/ffmpeg.zip", filepath.Join(t.TempDir(), "archive.zip"), int64(len(body))); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("non-pinned URL error = %v, want ErrUnsupportedSource", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := downloadArchive(canceled, okClient, SourceURL, filepath.Join(t.TempDir(), "archive.zip"), int64(len(body))); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled download error = %v, want context.Canceled", err)
	}
}

func TestSafeArchiveCheckRejectsUnsafePathsAndDuplicates(t *testing.T) {
	accept := []struct {
		name string
		dir  bool
	}{
		{"root/", true}, {"root/bin/", true}, {"root/bin/ffmpeg.exe", false},
	}
	check := safeArchiveCheck("root")
	for _, item := range accept {
		if err := check(item.name, item.dir); err != nil {
			t.Fatalf("safe path %q rejected: %v", item.name, err)
		}
	}
	for _, name := range []string{"../evil", "/abs", `root\evil`, "C:/evil", "root/../evil", "root//x", "other/file"} {
		fresh := safeArchiveCheck("root")
		if err := fresh(name, false); err == nil {
			t.Fatalf("unsafe archive path %q accepted", name)
		}
	}
	dup := safeArchiveCheck("root")
	if err := dup("root/file", false); err != nil {
		t.Fatal(err)
	}
	if err := dup("root/file", false); err == nil {
		t.Fatal("duplicate archive path accepted")
	}
}

func syntheticArtifact(t *testing.T) (Artifact, map[string]string) {
	t.Helper()
	contents := map[string]string{
		"bin/ffmpeg.exe":  "fixture-ffmpeg",
		"bin/ffprobe.exe": "fixture-ffprobe",
		"LICENSE":         "fixture-license",
		"README.txt":      "fixture-readme",
	}
	root := t.TempDir()
	for rel, value := range contents {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := binaryfetch.TreeDigestContext(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	artifact := PinnedArtifact()
	artifact.FFmpegSHA256 = sha256Hex([]byte(contents["bin/ffmpeg.exe"]))
	artifact.FFmpegSize = int64(len(contents["bin/ffmpeg.exe"]))
	artifact.FFprobeSHA256 = sha256Hex([]byte(contents["bin/ffprobe.exe"]))
	artifact.FFprobeSize = int64(len(contents["bin/ffprobe.exe"]))
	artifact.LicenseSHA256 = sha256Hex([]byte(contents["LICENSE"]))
	artifact.LicenseSize = int64(len(contents["LICENSE"]))
	artifact.ReadmeSHA256 = sha256Hex([]byte(contents["README.txt"]))
	artifact.ReadmeSize = int64(len(contents["README.txt"]))
	artifact.TreeSHA256 = tree
	artifact.TreeBytes = int64(len(contents["bin/ffmpeg.exe"]) + len(contents["bin/ffprobe.exe"]) + len(contents["LICENSE"]) + len(contents["README.txt"]))
	return artifact, contents
}

func writeSyntheticPayload(t *testing.T, contents map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, value := range contents {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestVerifyPayloadRefusesDriftExtraAndLinks(t *testing.T) {
	ctx := context.Background()
	artifact, contents := syntheticArtifact(t)
	valid := writeSyntheticPayload(t, contents)
	if err := verifyPayload(ctx, valid, artifact); err != nil {
		t.Fatalf("valid synthetic payload rejected: %v", err)
	}

	tampered := writeSyntheticPayload(t, contents)
	if err := os.WriteFile(filepath.Join(tampered, "bin", "ffprobe.exe"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyPayload(ctx, tampered, artifact); err == nil {
		t.Fatal("tampered payload accepted")
	}

	extra := writeSyntheticPayload(t, contents)
	if err := os.WriteFile(filepath.Join(extra, "extra.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyPayload(ctx, extra, artifact); err == nil {
		t.Fatal("payload with an extra file accepted")
	}

	missing := writeSyntheticPayload(t, contents)
	if err := os.Remove(filepath.Join(missing, "LICENSE")); err != nil {
		t.Fatal(err)
	}
	if err := verifyPayload(ctx, missing, artifact); err == nil {
		t.Fatal("payload missing the retained license accepted")
	}

	linked := writeSyntheticPayload(t, contents)
	if err := os.Remove(filepath.Join(linked, "README.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(linked, "LICENSE"), filepath.Join(linked, "README.txt")); err != nil {
		t.Fatal(err)
	}
	if err := verifyPayload(ctx, linked, artifact); err == nil {
		t.Fatal("payload containing a symlink accepted")
	}
}

func TestExtractSelectedRefusesSyntheticWrongLength(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "bad.zip")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(FFmpegMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("too small")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extractSelected(context.Background(), archivePath, t.TempDir(), PinnedArtifact()); err == nil || !strings.Contains(err.Error(), "length") {
		t.Fatalf("synthetic wrong-length archive error = %v", err)
	}
}

func TestUnmanagedExistingRootPreservedAndRefused(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	_, _, root, err := resolveRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(keep, []byte("preserve me"), 0o600); err != nil {
		t.Fatal(err)
	}
	inspected, err := Inspect(ctx, home)
	if err != nil || inspected.State != StateUnmanaged || inspected.Owned {
		t.Fatalf("unmanaged inspection = %+v err=%v", inspected, err)
	}
	if _, err := Lookup(ctx, home); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("Lookup unmanaged error = %v, want ErrUnmanaged", err)
	}
	if _, err := Plan(ctx, PlanRequest{Home: home}); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("Plan unmanaged error = %v, want ErrUnmanaged", err)
	}
	if _, err := Apply(ctx, ApplyRequest{Home: home, Approval: Approval{ReviewedDigest: strings.Repeat("a", 64)}}); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("Apply unmanaged error = %v, want ErrUnmanaged", err)
	}
	if _, err := PlanRemoval(ctx, home); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("PlanRemoval unmanaged error = %v, want ErrUnmanaged", err)
	}
	data, err := os.ReadFile(keep)
	if err != nil || string(data) != "preserve me" {
		t.Fatalf("unmanaged root was modified: %q err=%v", data, err)
	}
}

func TestRemovalRefusesSymlinkRootAndPreservesTarget(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	_, _, root, err := resolveRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(root)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("preserve me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, root); err != nil {
		t.Fatal(err)
	}
	inspected, err := Inspect(ctx, home)
	if err != nil || inspected.State != StateUnmanaged || inspected.Owned {
		t.Fatalf("symlink root inspection = %+v err=%v", inspected, err)
	}
	if _, err := PlanRemoval(ctx, home); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("PlanRemoval symlink root error = %v, want ErrUnmanaged", err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: strings.Repeat("b", 64)}}); err == nil {
		t.Fatal("ApplyRemoval accepted a symlink root")
	}
	if _, err := os.Stat(filepath.Join(target, "keep.txt")); err != nil {
		t.Fatalf("symlink target was modified: %v", err)
	}
}

func copyFile(t *testing.T, source, destination string, mode os.FileMode) {
	t.Helper()
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertNoLedgerEntriesUnder(t *testing.T, home, root string) {
	t.Helper()
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Clean(root)
	for _, entry := range record.Entries {
		path := filepath.Clean(entry.Path)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			t.Fatalf("cliinstall ledger retains coarse entry %s under %s", path, root)
		}
	}
}

func writeSyntheticRoot(t *testing.T, artifact Artifact, contents map[string]string) string {
	t.Helper()
	root := t.TempDir()
	payload := filepath.Join(root, "payload")
	for rel, value := range contents {
		path := filepath.Join(payload, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(rel, ".exe") {
			mode = 0o755
		}
		if err := os.WriteFile(path, []byte(value), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeReceipt(filepath.Join(root, "receipt.json"), newReceipt(artifact, string(SourceLocalZip))); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRemoveExactInstalledRootRefusesPlantedDataAndPreserves(t *testing.T) {
	ctx := context.Background()
	artifact, contents := syntheticArtifact(t)

	clean := writeSyntheticRoot(t, artifact, contents)
	if err := removeExactInstalledRoot(ctx, clean, artifact); err != nil {
		t.Fatalf("remove exact synthetic root: %v", err)
	}
	if _, err := os.Lstat(clean); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clean root still exists after exact removal: %v", err)
	}

	planted := writeSyntheticRoot(t, artifact, contents)
	extra := filepath.Join(planted, "payload", "planted.txt")
	if err := os.WriteFile(extra, []byte("arbitrary user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeExactInstalledRoot(ctx, planted, artifact); !errors.Is(err, ErrDrift) {
		t.Fatalf("planted extra removal error = %v, want ErrDrift", err)
	}
	if data, err := os.ReadFile(extra); err != nil || string(data) != "arbitrary user data" {
		t.Fatalf("planted extra file was modified: %q err=%v", data, err)
	}

	modified := writeSyntheticRoot(t, artifact, contents)
	ffprobe := filepath.Join(modified, "payload", "bin", "ffprobe.exe")
	if err := os.WriteFile(ffprobe, []byte("modified bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeExactInstalledRoot(ctx, modified, artifact); !errors.Is(err, ErrDrift) {
		t.Fatalf("modified pinned file removal error = %v, want ErrDrift", err)
	}
	if data, err := os.ReadFile(ffprobe); err != nil || string(data) != "modified bytes" {
		t.Fatalf("modified pinned file was altered: %q err=%v", data, err)
	}
}

func TestActualArchivePlanApplyInspectLookupDriftAndRemoval(t *testing.T) {
	archive := strings.TrimSpace(os.Getenv("VROOLI_FFMPEG_PORTABLE_ARCHIVE"))
	if archive == "" {
		t.Skip("set VROOLI_FFMPEG_PORTABLE_ARCHIVE to the pinned offline archive")
	}
	if info, err := os.Stat(archive); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("offline archive %q is not readable: %v", archive, err)
	}
	ctx := context.Background()
	home := t.TempDir()
	pathBefore := os.Getenv("PATH")
	source := Source{Kind: SourceLocalZip, Path: archive}

	if err := verifyArchiveFile(ctx, archive, ArchiveSize, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("wrong archive digest error = %v", err)
	}

	inspected, err := Inspect(ctx, home)
	if err != nil || inspected.State != StateMissing {
		t.Fatalf("fresh inspection = %+v err=%v", inspected, err)
	}
	plan, err := Plan(ctx, PlanRequest{Home: home, Source: source})
	if err != nil {
		t.Fatalf("local archive plan: %v", err)
	}
	if plan.Action != ActionInstall || plan.SourceKind != string(SourceLocalZip) || plan.SourcePath != archive ||
		len(plan.Files) != 4 || plan.Bounds.MaxArchiveBytes != ArchiveSize ||
		plan.Bounds.MaxExpandedBytes != ArchiveExpandedBytes || !plan.ExistingPreserved {
		t.Fatalf("unexpected local plan: %+v", plan)
	}
	if _, err := Recheck(ctx, PlanRequest{Home: home, Source: source}, plan.ReviewedDigest); err != nil {
		t.Fatalf("Recheck exact plan: %v", err)
	}
	if _, err := Apply(ctx, ApplyRequest{Home: home, Source: source, Approval: Approval{ReviewedDigest: strings.Repeat("f", 64)}}); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("Apply stale approval error = %v, want ErrPlanChanged", err)
	}
	receipt, err := Apply(ctx, ApplyRequest{Home: home, Source: source, Approval: Approval{ReviewedDigest: plan.ReviewedDigest}})
	if err != nil {
		t.Fatalf("Apply local archive: %v", err)
	}
	if receipt.Action != ActionInstalled || !receipt.Verified || receipt.Root != plan.Root ||
		receipt.FFmpegPath == "" || receipt.FFprobePath == "" || receipt.TreeSHA256 != TreeSHA256 {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	for _, path := range []string{receipt.FFmpegPath, receipt.FFprobePath, receipt.LicensePath, filepath.Join(plan.Root, "receipt.json")} {
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("installed member %s: info=%v err=%v", path, info, err)
		}
	}
	assertNoLedgerEntriesUnder(t, home, plan.Root)
	inspected, err = Inspect(ctx, home)
	if err != nil || inspected.State != StateInstalled || !inspected.Owned ||
		inspected.FFmpegPath != receipt.FFmpegPath || inspected.FFprobePath != receipt.FFprobePath {
		t.Fatalf("installed inspection = %+v err=%v", inspected, err)
	}
	lookup, err := Lookup(ctx, home)
	if err != nil || lookup.FFmpegPath != receipt.FFmpegPath || lookup.FFprobePath != receipt.FFprobePath {
		t.Fatalf("installed lookup = %+v err=%v", lookup, err)
	}
	if os.Getenv("PATH") != pathBefore {
		t.Fatal("portable media install changed PATH")
	}
	parent := filepath.Dir(plan.Root)
	keepSibling := filepath.Join(parent, "keep.txt")
	if err := os.WriteFile(keepSibling, []byte("keep sibling"), 0o600); err != nil {
		t.Fatal(err)
	}

	secondPlan, err := Plan(ctx, PlanRequest{Home: home, Source: source})
	if err != nil || secondPlan.Action != ActionAlreadyPresent {
		t.Fatalf("installed plan = %+v err=%v", secondPlan, err)
	}
	before, err := rootFingerprint(ctx, plan.Root)
	if err != nil {
		t.Fatal(err)
	}
	secondReceipt, err := Apply(ctx, ApplyRequest{Home: home, Source: source, Approval: Approval{ReviewedDigest: secondPlan.ReviewedDigest}})
	if err != nil || secondReceipt.Action != ActionAlreadyPresent || !secondReceipt.Verified {
		t.Fatalf("already-present apply = %+v err=%v", secondReceipt, err)
	}
	after, err := rootFingerprint(ctx, plan.Root)
	if err != nil || after != before {
		t.Fatalf("already-present apply changed root: before=%s after=%s err=%v", before, after, err)
	}

	// Planted arbitrary data in the live root must be preserved and block every
	// plan, lookup, apply, and removal path.
	planted := filepath.Join(plan.Root, "payload", "user-note.txt")
	if err := os.WriteFile(planted, []byte("personal note"), 0o600); err != nil {
		t.Fatal(err)
	}
	drifted, err := Inspect(ctx, home)
	if err != nil || drifted.State != StateDrift || !drifted.Owned {
		t.Fatalf("planted-data inspection = %+v err=%v", drifted, err)
	}
	if _, err := Lookup(ctx, home); !errors.Is(err, ErrDrift) {
		t.Fatalf("Lookup planted-data error = %v, want ErrDrift", err)
	}
	if _, err := Plan(ctx, PlanRequest{Home: home, Source: source}); !errors.Is(err, ErrDrift) {
		t.Fatalf("Plan planted-data error = %v, want ErrDrift", err)
	}
	if _, err := Apply(ctx, ApplyRequest{Home: home, Source: source, Approval: Approval{ReviewedDigest: secondPlan.ReviewedDigest}}); !errors.Is(err, ErrDrift) {
		t.Fatalf("Apply planted-data error = %v, want ErrDrift", err)
	}
	if _, err := PlanRemoval(ctx, home); !errors.Is(err, ErrDrift) {
		t.Fatalf("PlanRemoval planted-data error = %v, want ErrDrift", err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: strings.Repeat("3", 64)}}); !errors.Is(err, ErrDrift) {
		t.Fatalf("ApplyRemoval planted-data error = %v, want ErrDrift", err)
	}
	if data, err := os.ReadFile(planted); err != nil || string(data) != "personal note" {
		t.Fatalf("planted data was touched: %q err=%v", data, err)
	}
	if err := os.Remove(planted); err != nil {
		t.Fatal(err)
	}
	if inspected, err := Inspect(ctx, home); err != nil || inspected.State != StateInstalled {
		t.Fatalf("restored inspection = %+v err=%v", inspected, err)
	}

	// Review a removal, then mutate the root before apply: the mutation is
	// preserved and the apply is refused.
	removalPlan, err := PlanRemoval(ctx, home)
	if err != nil || removalPlan.State != string(StateInstalled) || removalPlan.Root != plan.Root || !validDigest(removalPlan.ReviewedDigest) {
		t.Fatalf("removal plan = %+v err=%v", removalPlan, err)
	}
	if _, err := RecheckRemoval(ctx, home, removalPlan.ReviewedDigest); err != nil {
		t.Fatalf("RecheckRemoval exact: %v", err)
	}
	if _, err := RecheckRemoval(ctx, home, strings.Repeat("1", 64)); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("RecheckRemoval wrong digest error = %v", err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("ApplyRemoval without approval error = %v, want ErrApprovalRequired", err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: strings.Repeat("2", 64)}}); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("ApplyRemoval stale approval error = %v, want ErrPlanChanged", err)
	}
	mutatedAfterReview := filepath.Join(plan.Root, "planted-after-review.txt")
	if err := os.WriteFile(mutatedAfterReview, []byte("new data after review"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: removalPlan.ReviewedDigest}}); !errors.Is(err, ErrDrift) {
		t.Fatalf("ApplyRemoval mutation-before-apply error = %v, want ErrDrift", err)
	}
	if data, err := os.ReadFile(mutatedAfterReview); err != nil || string(data) != "new data after review" {
		t.Fatalf("mutation before apply was not preserved: %q err=%v", data, err)
	}
	if _, err := RecheckRemoval(ctx, home, removalPlan.ReviewedDigest); !errors.Is(err, ErrDrift) {
		t.Fatalf("RecheckRemoval mutation error = %v, want ErrDrift", err)
	}
	if err := os.Remove(mutatedAfterReview); err != nil {
		t.Fatal(err)
	}
	if inspected, err := Inspect(ctx, home); err != nil || inspected.State != StateInstalled {
		t.Fatalf("restored inspection after mutation = %+v err=%v", inspected, err)
	}

	// A modified pinned file is also preserved and blocks removal.
	original := filepath.Join(t.TempDir(), "ffprobe.original")
	copyFile(t, receipt.FFprobePath, original, 0o755)
	if err := os.WriteFile(receipt.FFprobePath, []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	if drifted, err := Inspect(ctx, home); err != nil || drifted.State != StateDrift {
		t.Fatalf("modified pinned file inspection = %+v err=%v", drifted, err)
	}
	if _, err := PlanRemoval(ctx, home); !errors.Is(err, ErrDrift) {
		t.Fatalf("PlanRemoval modified-file error = %v, want ErrDrift", err)
	}
	if _, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: strings.Repeat("4", 64)}}); !errors.Is(err, ErrDrift) {
		t.Fatalf("ApplyRemoval modified-file error = %v, want ErrDrift", err)
	}
	if data, err := os.ReadFile(receipt.FFprobePath); err != nil || string(data) != "tampered" {
		t.Fatalf("modified pinned file was altered: %q err=%v", data, err)
	}
	if err := os.Remove(receipt.FFprobePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, receipt.FFprobePath); err != nil {
		t.Fatal(err)
	}
	if inspected, err := Inspect(ctx, home); err != nil || inspected.State != StateInstalled {
		t.Fatalf("restored inspection after pinned-file change = %+v err=%v", inspected, err)
	}

	finalPlan, err := PlanRemoval(ctx, home)
	if err != nil || finalPlan.State != string(StateInstalled) || finalPlan.Root != plan.Root {
		t.Fatalf("final removal plan = %+v err=%v", finalPlan, err)
	}
	removalReceipt, err := ApplyRemoval(ctx, RemovalRequest{Home: home, Approval: RemovalApproval{ReviewedDigest: finalPlan.ReviewedDigest}})
	if err != nil || !removalReceipt.Removed || removalReceipt.Action != ActionRemoved || removalReceipt.Root != plan.Root {
		t.Fatalf("removal receipt = %+v err=%v", removalReceipt, err)
	}
	if _, err := os.Lstat(plan.Root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("managed root still exists after removal: %v", err)
	}
	if data, err := os.ReadFile(keepSibling); err != nil || string(data) != "keep sibling" {
		t.Fatalf("removal touched a sibling: %q err=%v", data, err)
	}
	assertNoLedgerEntriesUnder(t, home, plan.Root)
	finalInspection, err := Inspect(ctx, home)
	if err != nil || finalInspection.State != StateMissing {
		t.Fatalf("inspection after removal = %+v err=%v", finalInspection, err)
	}
	if _, err := Lookup(ctx, home); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("Lookup after removal error = %v, want ErrNotInstalled", err)
	}
}
