package installgateway

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ytDlpReleaseCases are requests the route must follow: the release that was
// current when the route was written, a newer one spelled the way agents type
// it, and that same newer one as PyPI normalizes it.
var ytDlpReleaseCases = []struct{ requested, release string }{
	{"2026.10.26", "2026.10.26"},
	{"2026.12.01", "2026.12.1"},
	{"2026.12.1", "2026.12.1"},
}

func ytDlpSurface(t *testing.T) (repo, root string) {
	t.Helper()
	repo = t.TempDir()
	root = filepath.Join(repo, "scenarios", "demo", "api")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "requirements.txt"), []byte("# research surface\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return repo, root
}

func stubYtDlpProbe(t *testing.T, metadata func(release string) ytDlpWheelMetadata, python string) *[]string {
	t.Helper()
	var probed []string
	previous := ytDlpWheelMetadataProbe
	ytDlpWheelMetadataProbe = func(_ context.Context, release string) (ytDlpWheelMetadata, string, error) {
		probed = append(probed, release)
		return metadata(release), python, nil
	}
	t.Cleanup(func() { ytDlpWheelMetadataProbe = previous })
	return &probed
}

type ytDlpRoundTrip func(*http.Request) (*http.Response, error)

func (f ytDlpRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubYtDlpTransport(t *testing.T, serve func(*http.Request) (int, []byte)) *[]string {
	t.Helper()
	var requested []string
	previous := ytDlpHTTPTransport
	ytDlpHTTPTransport = ytDlpRoundTrip(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.String())
		status, body := serve(r)
		return &http.Response{StatusCode: status, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	t.Cleanup(func() { ytDlpHTTPTransport = previous })
	return &requested
}

func requirePython3Pip(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	if err := exec.Command(python, "-m", "pip", "--version").Run(); err != nil {
		t.Skip("python3 has no pip module")
	}
	python, err = filepath.Abs(python)
	if err != nil {
		t.Fatal(err)
	}
	return python
}

// testYtDlpWheel builds a minimal pure-Python wheel with the dist-info pip
// needs, so the install step runs the real pip against the requested release.
func testYtDlpWheel(t *testing.T, release string) []byte {
	t.Helper()
	distInfo := "yt_dlp-" + release + ".dist-info/"
	files := []struct{ name, content string }{
		{"yt_dlp/__init__.py", "VERSION = '" + release + "'\n"},
		{"yt_dlp/__main__.py", "print('yt-dlp " + release + "')\n"},
		{distInfo + "METADATA", "Metadata-Version: 2.1\nName: yt-dlp\nVersion: " + release + "\n"},
		{distInfo + "WHEEL", "Wheel-Version: 1.0\nGenerator: sda-test\nRoot-Is-Purelib: true\nTag: py3-none-any\n"},
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	var record strings.Builder
	for _, file := range files {
		entry, err := writer.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
		record.WriteString(file.name + ",,\n")
	}
	record.WriteString(distInfo + "RECORD,,\n")
	entry, err := writer.Create(distInfo + "RECORD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(record.String())); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func TestResolveRoutesYtDlpToTheRequestedRelease(t *testing.T) {
	for _, tc := range ytDlpReleaseCases {
		t.Run(tc.requested, func(t *testing.T) {
			repo, root := ytDlpSurface(t)
			r, err := Resolve(repo, "demo", "api", "pip", "yt-dlp", tc.requested)
			if err != nil {
				t.Fatal(err)
			}
			if r.PackageManager != "pip-local-wheel" || !r.ExactVersion || r.Argv[len(r.Argv)-1] != "yt-dlp=="+tc.release || !strings.Contains(strings.Join(r.Argv, " "), "--no-deps") {
				t.Fatalf("local wheel route = %+v", r)
			}
			if want := ytDlpTargetPath(root, tc.release); !strings.Contains(r.Command(), want) || !strings.Contains(r.Command(), tc.release) {
				t.Fatalf("command %q does not name %s", r.Command(), want)
			}
			if err := ApplyExactVersion(&r, tc.requested); err != nil {
				t.Fatalf("exact version for the resolved release refused: %v", err)
			}
			other := r
			if err := ApplyExactVersion(&other, "2025.1.1"); err == nil {
				t.Fatal("exact version for a different release was accepted")
			}
		})
	}
}

func TestResolveKeepsNonReleaseYtDlpRequestsOffTheLocalWheelRoute(t *testing.T) {
	repo, _ := ytDlpSurface(t)
	for _, version := range []string{"", "latest", "2026.12.01.dev0", "2026.12.1+local", "../../etc", ">=2026.10.26"} {
		r, err := Resolve(repo, "demo", "api", "pip", "yt-dlp", version)
		if err != nil {
			continue
		}
		if r.PackageManager == "pip-local-wheel" {
			t.Fatalf("version %q reached the local wheel route: %+v", version, r)
		}
	}
	generic, err := Resolve(repo, "demo", "api", "pip", "another-package", "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if generic.PackageManager != "pip" {
		t.Fatalf("generic pip install escaped its profile: %+v", generic)
	}
}

func TestPlanDiskAdmissionBoundsTheRequestedYtDlpWheel(t *testing.T) {
	for _, tc := range ytDlpReleaseCases {
		t.Run(tc.requested, func(t *testing.T) {
			probed := stubYtDlpProbe(t, func(release string) ytDlpWheelMetadata {
				return ytDlpWheelMetadata{URL: "https://files.pythonhosted.org/packages/" + ytDlpWheelName(release), SHA256: strings.Repeat("a", 64), Bytes: 8 << 20}
			}, "/usr/bin/python3")
			repo, root := ytDlpSurface(t)
			r, err := Resolve(repo, "demo", "api", "pip", "yt-dlp", tc.requested)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := PlanDiskAdmission(context.Background(), r)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Unsupported != "" || plan.PythonWheelBytes != 8<<20 || plan.PythonWheelSHA256 != strings.Repeat("a", 64) || len(plan.Paths) != 2 {
				t.Fatalf("bounded local wheel plan = %+v", plan)
			}
			if len(*probed) != 1 || (*probed)[0] != tc.release {
				t.Fatalf("probe asked for %v, want %s", *probed, tc.release)
			}
			if plan.PythonTarget != ytDlpTargetPath(root, tc.release) || plan.PythonStage != ytDlpStagePath(root, tc.release) {
				t.Fatalf("plan paths %s, %s do not follow release %s", plan.PythonTarget, plan.PythonStage, tc.release)
			}
			var total int64
			for _, path := range plan.Paths {
				if !filepath.IsAbs(path.Path) || path.PeakBytes <= 0 {
					t.Fatalf("invalid disk path requirement: %+v", path)
				}
				total += path.PeakBytes
			}
			if total > DiskJobPlanningCeilingBytes {
				t.Fatalf("plan peak %d exceeds the per-job ceiling", total)
			}

			if err := os.MkdirAll(plan.PythonTarget, 0o700); err != nil {
				t.Fatal(err)
			}
			again, err := PlanDiskAdmission(context.Background(), r)
			if err != nil || !strings.Contains(again.Unsupported, "requires inspection before replacement") {
				t.Fatalf("existing target was not refused: %+v, %v", again, err)
			}
		})
	}
}

func TestProbeYtDlpWheelReadsTheRequestedReleaseMetadata(t *testing.T) {
	requirePython3Pip(t)
	const release = "2026.12.1"
	metadata := func(version, filename string) []byte {
		document := map[string]any{
			"info": map[string]any{"name": "yt-dlp", "version": version, "requires_python": ">=3.9", "requires_dist": []string{}},
			"urls": []map[string]any{{
				"filename": filename, "packagetype": "bdist_wheel", "python_version": "py3", "size": 1234,
				"digests": map[string]string{"sha256": strings.Repeat("b", 64)}, "url": "https://files.pythonhosted.org/packages/" + filename,
			}},
		}
		body, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}

	requested := stubYtDlpTransport(t, func(*http.Request) (int, []byte) { return http.StatusOK, metadata(release, ytDlpWheelName(release)) })
	probe, python, err := probeYtDlpWheel(context.Background(), release)
	if err != nil {
		t.Fatal(err)
	}
	if len(*requested) != 1 || (*requested)[0] != "https://pypi.org/pypi/yt-dlp/"+release+"/json" {
		t.Fatalf("probe requested %v", *requested)
	}
	if probe.URL != "https://files.pythonhosted.org/packages/"+ytDlpWheelName(release) || probe.Bytes != 1234 || python == "" {
		t.Fatalf("probe = %+v, python %q", probe, python)
	}

	stubYtDlpTransport(t, func(*http.Request) (int, []byte) {
		return http.StatusOK, metadata("2026.10.26", ytDlpWheelName(release))
	})
	if _, _, err := probeYtDlpWheel(context.Background(), release); err == nil || !strings.Contains(err.Error(), "did not match the requested yt-dlp release") {
		t.Fatalf("metadata for another release was accepted: %v", err)
	}
	stubYtDlpTransport(t, func(*http.Request) (int, []byte) {
		return http.StatusOK, metadata(release, ytDlpWheelName("2026.10.26"))
	})
	if _, _, err := probeYtDlpWheel(context.Background(), release); err == nil {
		t.Fatal("a wheel for another release was accepted")
	}
	if _, _, err := probeYtDlpWheel(context.Background(), "2026.12.01"); err == nil {
		t.Fatal("probe accepted a non-canonical release spelling")
	}
}

func TestExecInstallerInstallsTheRequestedYtDlpRelease(t *testing.T) {
	python := requirePython3Pip(t)
	for _, tc := range ytDlpReleaseCases[:2] {
		t.Run(tc.requested, func(t *testing.T) {
			wheel := testYtDlpWheel(t, tc.release)
			digest := sha256.Sum256(wheel)
			wheelURL := "https://files.pythonhosted.org/packages/" + ytDlpWheelName(tc.release)
			stubYtDlpProbe(t, func(string) ytDlpWheelMetadata {
				return ytDlpWheelMetadata{URL: wheelURL, SHA256: hex.EncodeToString(digest[:]), Bytes: int64(len(wheel))}
			}, python)
			downloads := stubYtDlpTransport(t, func(*http.Request) (int, []byte) { return http.StatusOK, wheel })

			repo, root := ytDlpSurface(t)
			r, err := Resolve(repo, "demo", "api", "pip", "yt-dlp", tc.requested)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := PlanDiskAdmission(context.Background(), r)
			if err != nil || plan.Unsupported != "" {
				t.Fatalf("plan = %+v, %v", plan, err)
			}
			r.DiskPythonExecutable, r.DiskPythonWheelURL = plan.PythonExecutable, plan.PythonWheelURL
			r.DiskPythonWheelSHA256, r.DiskPythonWheelBytes = plan.PythonWheelSHA256, plan.PythonWheelBytes
			r.DiskPythonTarget, r.DiskPythonStage = plan.PythonTarget, plan.PythonStage

			if output, err := (ExecInstaller{}).Install(context.Background(), r); err != nil {
				t.Fatalf("install: %v\n%s", err, output)
			}
			if len(*downloads) != 1 || (*downloads)[0] != wheelURL {
				t.Fatalf("downloads = %v", *downloads)
			}
			target := ytDlpTargetPath(root, tc.release)
			var receipt ytDlpInstallReceipt
			raw, err := os.ReadFile(filepath.Join(target, "sda-install-receipt.json"))
			if err != nil || json.Unmarshal(raw, &receipt) != nil {
				t.Fatalf("receipt unreadable: %q, %v", raw, err)
			}
			if receipt != (ytDlpInstallReceipt{Package: "yt-dlp", Version: tc.release, SHA256: hex.EncodeToString(digest[:]), Wheel: ytDlpWheelName(tc.release)}) {
				t.Fatalf("receipt = %+v", receipt)
			}
			if _, err := os.Stat(filepath.Join(target, "yt_dlp", "__init__.py")); err != nil {
				t.Fatalf("package not installed into the release target: %v", err)
			}
			if err := VerifyDiskAdmissionCleanup(r, true); err != nil {
				t.Fatalf("staging cleanup: %v", err)
			}
			if _, err := (ExecInstaller{}).Install(context.Background(), r); err == nil || !strings.Contains(err.Error(), "refusing replacement") {
				t.Fatalf("second install did not refuse replacement: %v", err)
			}
		})
	}
}

func TestExecInstallerRefusesAYtDlpWheelWhoseDigestDiffers(t *testing.T) {
	python := requirePython3Pip(t)
	const release = "2026.12.1"
	wheel := testYtDlpWheel(t, release)
	stubYtDlpTransport(t, func(*http.Request) (int, []byte) { return http.StatusOK, wheel })
	repo, root := ytDlpSurface(t)
	r, err := Resolve(repo, "demo", "api", "pip", "yt-dlp", release)
	if err != nil {
		t.Fatal(err)
	}
	r.DiskPythonExecutable, r.DiskPythonWheelURL = python, "https://files.pythonhosted.org/packages/"+ytDlpWheelName(release)
	r.DiskPythonWheelSHA256, r.DiskPythonWheelBytes = strings.Repeat("c", 64), int64(len(wheel))
	r.DiskPythonTarget, r.DiskPythonStage = ytDlpTargetPath(root, release), ytDlpStagePath(root, release)
	if _, err := (ExecInstaller{}).Install(context.Background(), r); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("digest mismatch was not refused: %v", err)
	}
	if err := VerifyDiskAdmissionCleanup(r, false); err != nil {
		t.Fatalf("refused install left files behind: %v", err)
	}

	mismatched := r
	mismatched.DiskPythonTarget = ytDlpTargetPath(root, "2026.10.26")
	if _, err := (ExecInstaller{}).Install(context.Background(), mismatched); err == nil || !strings.Contains(err.Error(), "differ from the planned release") {
		t.Fatalf("target for another release was accepted: %v", err)
	}
}
