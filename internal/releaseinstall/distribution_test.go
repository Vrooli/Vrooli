package releaseinstall

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

type distributionFixture struct {
	dir          string
	anchorPath   string
	privateKey   *rsa.PrivateKey
	expected     DistributionExpectation
	release      map[string]distributionReleaseArtifact
	metadata     map[string]distributionArtifactMetadata
	indexRows    map[string]distributionResourceIndexRow
	deferredJSON string
}

type distributionReleaseArtifact struct {
	role       string
	provenance string
	os         string
	arch       string
}

func newDistributionFixture(t *testing.T) *distributionFixture {
	t.Helper()
	fixture := &distributionFixture{
		dir: t.TempDir(),
		expected: DistributionExpectation{
			Version:  "v3.2.0",
			Channel:  ChannelRelease,
			Revision: strings.Repeat("b", 40),
		},
		release:      map[string]distributionReleaseArtifact{},
		metadata:     map[string]distributionArtifactMetadata{},
		indexRows:    map[string]distributionResourceIndexRow{},
		deferredJSON: "[]\n",
	}
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fixture.privateKey = privateKey
	der, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	fixture.anchorPath = filepath.Join(t.TempDir(), PublicKeyAsset)
	writeFixtureFile(t, fixture.anchorPath, publicPEM, 0o644)
	writeFixtureFile(t, filepath.Join(fixture.dir, PublicKeyAsset), publicPEM, 0o644)

	for _, name := range []string{
		"install.sh", "install.ps1",
		"vrooli-install-lib.sh", "vrooli-install-lib.ps1",
		"bridge-node.sh", "bridge-node.ps1",
	} {
		writeFixtureFile(t, filepath.Join(fixture.dir, name), []byte("fixture "+name+"\n"), 0o755)
	}

	fingerprint := strings.Repeat("c", 64)
	for _, target := range publicbundle.Targets() {
		for _, file := range publicbundle.RuntimeFiles(target) {
			body := []byte("node asset " + file.Asset + "\n")
			switch {
			case strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix):
				body = []byte(fingerprint + "\n")
			case strings.HasSuffix(file.Asset, publicbundle.FreshnessManifestSuffix):
				body = []byte(fmt.Sprintf(`{"version":1,"check_type":"go_module","digest":"%s","files":[]}`+"\n", strings.Repeat("d", 64)))
			}
			mode := os.FileMode(0o644)
			if file.Executable {
				mode = 0o755
			}
			writeFixtureFile(t, filepath.Join(fixture.dir, file.Asset), body, mode)
		}
	}
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	runtimeInfo := publicbundle.RuntimeInfo{
		SchemaVersion: publicbundle.RuntimeSchema,
		Target:        target,
		Version:       fixture.expected.Version,
		Profile:       "minimal",
		Assets:        map[string]publicbundle.RuntimeAsset{},
		Documents:     map[string][]byte{},
	}
	for _, file := range publicbundle.RuntimeFiles(target) {
		raw, readErr := os.ReadFile(filepath.Join(fixture.dir, file.Asset))
		if readErr != nil {
			t.Fatal(readErr)
		}
		sum := sha256.Sum256(raw)
		runtimeInfo.Assets[file.Asset] = publicbundle.RuntimeAsset{Bytes: int64(len(raw)), SHA256: fmt.Sprintf("%x", sum)}
	}
	for _, name := range publicbundle.RuntimeDocuments() {
		runtimeInfo.Documents[name] = []byte("{}")
	}
	runtimeRaw, err := json.Marshal(runtimeInfo)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(fixture.dir, publicbundle.RuntimeAssetName(target)), append(runtimeRaw, '\n'), 0o644)

	for _, resource := range []string{"vault", "postgres", "doc-parse"} {
		fixture.addResourceDefinition(t, resource, repoResourceDefinition(t, resource))
	}
	fixture.syncResourceMetadata(t)

	writeSourceArchive(t, filepath.Join(fixture.dir, SourceAsset), []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644},
	})
	sourceDigest, err := fileSHA256(filepath.Join(fixture.dir, SourceAsset))
	if err != nil {
		t.Fatal(err)
	}
	targets := make([]string, 0, len(publicbundle.Targets()))
	for _, item := range publicbundle.Targets() {
		targets = append(targets, item.OS+"/"+item.Arch)
	}
	fixture.writeReleaseInfo(t, ReleaseInfo{
		SchemaVersion: 1,
		Version:       fixture.expected.Version,
		Channel:       fixture.expected.Channel,
		Revision:      fixture.expected.Revision,
		SourceSHA256:  sourceDigest,
		Targets:       targets,
	})
	fixture.rewriteManifestAndSignature(t)
	return fixture
}

func repoResourceDefinition(t *testing.T, name string) []byte {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate distribution test source")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "resources", name, "resource.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read representative resource definition %s: %v", name, err)
	}
	return raw
}

func (f *distributionFixture) addResourceDefinition(t *testing.T, name string, raw []byte) {
	t.Helper()
	var definition distributionResourceDefinition
	if err := json.Unmarshal(raw, &definition); err != nil {
		t.Fatalf("parse resource definition %s: %v", name, err)
	}
	targets, err := distributionResourceTargets(definition)
	if err != nil {
		t.Fatalf("resource targets for %s: %v", name, err)
	}
	for _, target := range targets {
		controller, err := resourcedeployment.ArtifactName(definition.CLI.Distribution.ArtifactName, target.platform.OS, target.arch)
		if err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, filepath.Join(f.dir, controller), []byte("controller "+controller+"\n"), 0o755)
		writeFixtureFile(t, filepath.Join(f.dir, controller+".manifest.json"), raw, 0o644)
		build, err := json.Marshal(struct {
			SchemaVersion string `json:"schema_version"`
			Resource      string `json:"resource"`
			Artifact      string `json:"artifact"`
			OS            string `json:"os"`
			Arch          string `json:"arch"`
		}{SchemaVersion: "v1", Resource: definition.Name, Artifact: controller, OS: target.fileOS, Arch: target.arch})
		if err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, filepath.Join(f.dir, controller+".build.json"), append(build, '\n'), 0o644)
		f.release[controller] = distributionReleaseArtifact{
			role: distributionResourceControllerRole, provenance: distributionDefaultProvenance,
			os: target.fileOS, arch: target.arch,
		}
		f.release[controller+".manifest.json"] = distributionReleaseArtifact{
			role: distributionResourceControllerRole, provenance: distributionDefaultProvenance,
			os: target.fileOS, arch: target.arch,
		}
		f.release[controller+".build.json"] = distributionReleaseArtifact{
			role: distributionResourceControllerRole, provenance: distributionDefaultProvenance,
			os: target.fileOS, arch: target.arch,
		}
	}
	if definition.Driver == distributionManagedServiceRole {
		for _, target := range targets {
			service, err := resourcedeployment.ArtifactName(definition.ManagedService.Artifact.BundleArtifact, target.platform.OS, target.arch)
			if err != nil {
				t.Fatal(err)
			}
			role := definition.ManagedService.ArtifactRole
			if role == "" {
				role = distributionManagedServiceRole
			}
			provenance := definition.ManagedService.ProvenanceClass
			if provenance == "" {
				provenance = distributionDefaultProvenance
			}
			writeFixtureFile(t, filepath.Join(f.dir, service), []byte("service "+service+"\n"), 0o755)
			f.release[service] = distributionReleaseArtifact{role: role, provenance: provenance, os: target.fileOS, arch: target.arch}
			f.metadata[service] = distributionArtifactMetadata{Role: role, Provenance: provenance}
			f.indexRows[service] = distributionResourceIndexRow{
				Resource: definition.Name, Version: definition.ManagedService.Artifact.Version,
				OS: target.fileOS, Arch: target.arch, Asset: service,
			}
		}
	}
	if definition.Name == "doc-parse" {
		wasm := []byte("wasm fixture\n")
		writeFixtureFile(t, filepath.Join(f.dir, distributionDocParseAsset), wasm, 0o755)
		sum := sha256.Sum256(wasm)
		writeFixtureFile(t, filepath.Join(f.dir, distributionDocParseChecksumAsset),
			[]byte(hex.EncodeToString(sum[:])+"  "+distributionDocParseAsset+"\n"), 0o644)
		f.release[distributionDocParseAsset] = distributionReleaseArtifact{
			role: distributionResourceDataRole, provenance: "vrooli-rust-build",
		}
		f.release[distributionDocParseChecksumAsset] = distributionReleaseArtifact{
			role: "vendored-tool", provenance: distributionDefaultProvenance,
		}
		f.metadata[distributionDocParseAsset] = distributionArtifactMetadata{
			Role: distributionResourceDataRole, Provenance: "vrooli-rust-build",
		}
		f.indexRows[distributionDocParseAsset] = distributionResourceIndexRow{
			Resource: "doc-parse", Version: "declared", OS: "all", Arch: "all", Asset: distributionDocParseAsset,
		}
	}
}

func (f *distributionFixture) syncResourceMetadata(t *testing.T) {
	t.Helper()
	artifactNames := make([]string, 0, len(f.release))
	for name := range f.release {
		artifactNames = append(artifactNames, name)
	}
	sort.Strings(artifactNames)
	artifacts := make([]resourcedeployment.ReleaseArtifact, 0, len(artifactNames))
	for _, name := range artifactNames {
		entry := f.release[name]
		sum, err := fixtureAssetDigest(filepath.Join(f.dir, name))
		if err != nil {
			t.Fatalf("hash fixture release artifact %s: %v", name, err)
		}
		artifacts = append(artifacts, resourcedeployment.ReleaseArtifact{
			Name: name, SHA256: sum, Role: entry.role, OS: entry.os, Arch: entry.arch, UpstreamProvenance: entry.provenance,
		})
	}
	canonical, err := (resourcedeployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: artifacts}).CanonicalBytes()
	if err != nil {
		t.Fatalf("canonical release manifest: %v", err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, distributionReleaseManifestAsset), append(canonical, '\n'), 0o644)

	metadataRaw, err := json.MarshalIndent(f.metadata, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, distributionArtifactMetadataAsset), append(metadataRaw, '\n'), 0o644)

	indexNames := make([]string, 0, len(f.indexRows))
	for name := range f.indexRows {
		indexNames = append(indexNames, name)
	}
	sort.Strings(indexNames)
	lines := make([]string, 0, len(indexNames))
	for _, name := range indexNames {
		row := f.indexRows[name]
		lines = append(lines, strings.Join([]string{row.Resource, row.Version, row.OS, row.Arch, row.Asset}, "\t"))
	}
	writeFixtureFile(t, filepath.Join(f.dir, ResourceIndexAsset), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	writeFixtureFile(t, filepath.Join(f.dir, distributionDeferredTargetsAsset), []byte(f.deferredJSON), 0o644)
}

func fixtureAssetDigest(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return binaryfetch.TreeDigest(path)
	}
	return fileSHA256(path)
}

func (f *distributionFixture) removeAsset(t *testing.T, name string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(f.dir, name)); err != nil {
		t.Fatal(err)
	}
	delete(f.release, name)
	delete(f.metadata, name)
	delete(f.indexRows, name)
}

func (f *distributionFixture) writeReleaseInfo(t *testing.T, info ReleaseInfo) {
	t.Helper()
	encoded, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, InfoAsset), append(encoded, '\n'), 0o644)
}

func (f *distributionFixture) rewriteManifestAndSignature(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.Name() == ManifestAsset || entry.Name() == SignatureAsset {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	var manifest strings.Builder
	for _, name := range names {
		digest, digestErr := fixtureAssetDigest(filepath.Join(f.dir, name))
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		fmt.Fprintf(&manifest, "%s  %s\n", digest, name)
	}
	manifestBytes := []byte(manifest.String())
	writeFixtureFile(t, filepath.Join(f.dir, ManifestAsset), manifestBytes, 0o644)
	f.signManifest(t)
}

func (f *distributionFixture) signManifest(t *testing.T) {
	t.Helper()
	manifestBytes, err := os.ReadFile(filepath.Join(f.dir, ManifestAsset))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(manifestBytes)
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, SignatureAsset), []byte(base64.StdEncoding.EncodeToString(signature)), 0o644)
}

func TestDistributionNodeAssetsMatchActualReleaseLayout(t *testing.T) {
	tests := []struct {
		target publicbundle.Target
		want   []string
	}{
		{
			target: publicbundle.Target{OS: "linux", Arch: "amd64"},
			want: []string{
				"vrooli-autoheal-loop_linux_amd64", "vrooli-autoheal-loop_linux_amd64.freshness.json",
				"vrooli-bridge-agent_linux_amd64", "vrooli-bridge-agent_linux_amd64.fp",
				"vrooli-bridge-cli_linux_amd64", "vrooli-bridge-cli_linux_amd64.fp",
				"vrooli-watchdog_linux_amd64", "vrooli_linux_amd64", "vrooli_linux_amd64.fp",
			},
		},
		{
			target: publicbundle.Target{OS: "windows", Arch: "amd64"},
			want: []string{
				"device-control-companion_windows_amd64.exe", "device-control-companion_windows_amd64.exe.fp",
				"vrooli-autoheal-loop_windows_amd64.exe", "vrooli-autoheal-loop_windows_amd64.exe.freshness.json",
				"vrooli-bridge-agent_windows_amd64.exe", "vrooli-bridge-agent_windows_amd64.exe.fp",
				"vrooli-bridge-cli_windows_amd64.exe", "vrooli-bridge-cli_windows_amd64.exe.fp",
				"vrooli-watchdog_windows_amd64.exe", "vrooli_windows_amd64.exe", "vrooli_windows_amd64.exe.fp",
			},
		},
	}
	for _, tc := range tests {
		var got []string
		for _, file := range publicbundle.RuntimeFiles(tc.target) {
			got = append(got, file.Asset)
		}
		sort.Strings(got)
		sort.Strings(tc.want)
		if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Fatalf("%s/%s RuntimeFiles = %v, want %v", tc.target.OS, tc.target.Arch, got, tc.want)
		}
	}
}

func TestDistributionResourceMappingsMatchProducerContract(t *testing.T) {
	cases := []struct {
		name        string
		controllers []string
		services    []string
	}{
		{
			name: "vault",
			controllers: []string{
				"resource-vault_darwin_amd64", "resource-vault_darwin_arm64",
				"resource-vault_linux_amd64", "resource-vault_linux_arm64",
				"resource-vault_windows_amd64.exe",
			},
			services: []string{
				"vault_darwin_amd64", "vault_darwin_arm64", "vault_linux_amd64",
				"vault_linux_arm64", "vault_windows_amd64.exe",
			},
		},
		{
			name: "postgres",
			controllers: []string{
				"resource-postgres_darwin_amd64", "resource-postgres_darwin_arm64",
				"resource-postgres_linux_amd64", "resource-postgres_linux_arm64",
				"resource-postgres_windows_amd64.exe",
			},
			services: []string{
				"postgres_darwin_amd64", "postgres_darwin_arm64", "postgres_linux_amd64",
				"postgres_linux_arm64", "postgres_windows_amd64.exe",
			},
		},
		{
			name: "doc-parse",
			controllers: []string{
				"resource-doc-parse_darwin_amd64", "resource-doc-parse_darwin_arm64",
				"resource-doc-parse_linux_amd64", "resource-doc-parse_linux_arm64",
				"resource-doc-parse_windows_amd64.exe",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var definition distributionResourceDefinition
			if err := json.Unmarshal(repoResourceDefinition(t, tc.name), &definition); err != nil {
				t.Fatal(err)
			}
			targets, err := distributionResourceTargets(definition)
			if err != nil {
				t.Fatal(err)
			}
			var controllers, services []string
			for _, target := range targets {
				artifact, err := resourcedeployment.ArtifactName(definition.CLI.Distribution.ArtifactName, target.platform.OS, target.arch)
				if err != nil {
					t.Fatal(err)
				}
				controllers = append(controllers, artifact)
				if definition.Driver == distributionManagedServiceRole {
					service, err := resourcedeployment.ArtifactName(definition.ManagedService.Artifact.BundleArtifact, target.platform.OS, target.arch)
					if err != nil {
						t.Fatal(err)
					}
					services = append(services, service)
				}
			}
			sort.Strings(controllers)
			sort.Strings(services)
			if strings.Join(controllers, "\n") != strings.Join(tc.controllers, "\n") {
				t.Fatalf("controllers = %v, want %v", controllers, tc.controllers)
			}
			if strings.Join(services, "\n") != strings.Join(tc.services, "\n") {
				t.Fatalf("services = %v, want %v", services, tc.services)
			}
		})
	}
}

func TestVerifyReleaseDistributionAcceptsCompleteSignedInventory(t *testing.T) {
	fixture := newDistributionFixture(t)
	verified, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustProduction)
	if err != nil {
		t.Fatalf("VerifyReleaseDistribution: %v", err)
	}
	if verified.Info.Version != fixture.expected.Version || verified.Info.Revision != fixture.expected.Revision ||
		verified.Info.Channel != fixture.expected.Channel || verified.ManifestSHA256 == "" {
		t.Fatalf("verified distribution = %+v", verified)
	}
	for _, name := range []string{
		"resource-vault_linux_amd64", "resource-vault_linux_amd64.manifest.json", "resource-vault_linux_amd64.build.json",
		"vault_linux_amd64", "resource-postgres_windows_amd64.exe", "postgres_windows_amd64.exe",
		"doc-parse.wasm", "doc-parse.wasm.sha256", publicbundle.CompanionAssetName(publicbundle.Target{OS: "windows", Arch: "amd64"}),
	} {
		if _, ok := verified.Manifest[name]; !ok {
			t.Fatalf("verified manifest omitted %s", name)
		}
	}
	if _, ok := verified.Manifest["vrooli_linux_amd64.build.json"]; ok {
		t.Fatal("verified manifest admits a private CLI build sidecar")
	}
}

func TestVerifyReleaseDistributionRefusesMissingOrPartialAssets(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, fixture *distributionFixture)
		wantErr string
	}{
		{
			name: "missing signature",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				if err := os.Remove(filepath.Join(fixture.dir, SignatureAsset)); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "SHA256SUMS.sig",
		},
		{
			name: "missing listed asset",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				if err := os.Remove(filepath.Join(fixture.dir, "vault_linux_amd64")); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "vault_linux_amd64",
		},
		{
			name: "partial asset bytes",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				if err := os.WriteFile(filepath.Join(fixture.dir, "vrooli_linux_amd64"), []byte("partial"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "checksum mismatch",
		},
		{
			name: "unsigned extra asset",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "unexpected.bin"), []byte("extra"), 0o644)
			},
			wantErr: "unsigned asset",
		},
		{
			name: "manifest omission",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				raw, err := os.ReadFile(filepath.Join(fixture.dir, ManifestAsset))
				if err != nil {
					t.Fatal(err)
				}
				var kept []string
				for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
					if strings.HasSuffix(line, "  install.sh") {
						continue
					}
					kept = append(kept, line)
				}
				writeFixtureFile(t, filepath.Join(fixture.dir, ManifestAsset), []byte(strings.Join(kept, "\n")+"\n"), 0o644)
				fixture.signManifest(t)
			},
			wantErr: "unsigned asset install.sh",
		},
		{
			name: "missing resource sidecar",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				if err := os.Remove(filepath.Join(fixture.dir, "resource-vault_linux_amd64.build.json")); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "resource-vault_linux_amd64.build.json",
		},
		{
			name: "tampered signature",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, SignatureAsset), []byte("not-a-valid-signature"), 0o644)
			},
			wantErr: "signature",
		},
		{
			name: "wrong version identity",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				fixture.expected.Version = "v9.9.9"
			},
			wantErr: "runtime metadata",
		},
		{
			name: "dirty production provenance",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				raw, err := os.ReadFile(filepath.Join(fixture.dir, InfoAsset))
				if err != nil {
					t.Fatal(err)
				}
				var info ReleaseInfo
				if err := json.Unmarshal(raw, &info); err != nil {
					t.Fatal(err)
				}
				info.Dirty = true
				fixture.writeReleaseInfo(t, info)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "dirty working tree",
		},
		{
			name: "dry-run marker in production",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "DRY-RUN-NOT-RELEASABLE"), []byte("not releasable\n"), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "unexpected asset DRY-RUN-NOT-RELEASABLE",
		},
		{
			name: "signed unexpected file",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "mystery.bin"), []byte("extra"), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "unexpected asset mystery.bin",
		},
		{
			name: "omitted approved controller target",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				for _, name := range []string{
					"resource-vault_darwin_arm64",
					"resource-vault_darwin_arm64.manifest.json",
					"resource-vault_darwin_arm64.build.json",
				} {
					fixture.removeAsset(t, name)
				}
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "missing approved controller target resource-vault_darwin_arm64",
		},
		{
			name: "omitted approved managed-service target",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				fixture.removeAsset(t, "vault_windows_amd64.exe")
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "missing approved managed-service artifact vault_windows_amd64.exe",
		},
		{
			name: "unapproved controller target",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				base := "resource-vault_windows_arm64.exe"
				raw := repoResourceDefinition(t, "vault")
				writeFixtureFile(t, filepath.Join(fixture.dir, base), []byte("controller\n"), 0o755)
				writeFixtureFile(t, filepath.Join(fixture.dir, base+".manifest.json"), raw, 0o644)
				build := []byte(`{"schema_version":"v1","resource":"vault","artifact":"resource-vault_windows_arm64.exe","os":"windows","arch":"arm64"}` + "\n")
				writeFixtureFile(t, filepath.Join(fixture.dir, base+".build.json"), build, 0o644)
				entry := distributionReleaseArtifact{role: distributionResourceControllerRole, provenance: distributionDefaultProvenance, os: "windows", arch: "arm64"}
				for _, name := range []string{base, base + ".manifest.json", base + ".build.json"} {
					fixture.release[name] = entry
				}
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "not approved by its resource definition",
		},
		{
			name: "controller build metadata wrong target",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				build := []byte(`{"schema_version":"v1","resource":"vault","artifact":"resource-vault_linux_amd64","os":"windows","arch":"amd64"}` + "\n")
				writeFixtureFile(t, filepath.Join(fixture.dir, "resource-vault_linux_amd64.build.json"), build, 0o644)
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "build metadata",
		},
		{
			name: "mismatched resource definition sidecars",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				raw := repoResourceDefinition(t, "vault")
				writeFixtureFile(t, filepath.Join(fixture.dir, "resource-vault_linux_amd64.manifest.json"), append(rightTrimNewline(raw), '\n', '\n'), 0o644)
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "different content",
		},
		{
			name: "artifact metadata disagrees with release manifest",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				entry := fixture.metadata["vault_linux_amd64"]
				entry.Role = distributionResourceControllerRole
				fixture.metadata["vault_linux_amd64"] = entry
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "metadata for vault_linux_amd64 disagrees",
		},
		{
			name: "release manifest digest mismatch",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				raw, err := os.ReadFile(filepath.Join(fixture.dir, distributionReleaseManifestAsset))
				if err != nil {
					t.Fatal(err)
				}
				var manifest resourcedeployment.ReleaseManifest
				if err := json.Unmarshal(raw, &manifest); err != nil {
					t.Fatal(err)
				}
				for i := range manifest.Artifacts {
					if manifest.Artifacts[i].Name == "vault_linux_amd64" {
						manifest.Artifacts[i].SHA256 = strings.Repeat("0", 64)
					}
				}
				canonical, err := manifest.CanonicalBytes()
				if err != nil {
					t.Fatal(err)
				}
				writeFixtureFile(t, filepath.Join(fixture.dir, distributionReleaseManifestAsset), append(canonical, '\n'), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "release artifact manifest checksum mismatch for vault_linux_amd64",
		},
		{
			name: "resource index wrong target",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				row := fixture.indexRows["vault_linux_amd64"]
				row.Arch = "arm64"
				fixture.indexRows["vault_linux_amd64"] = row
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "resource artifact index entry for vault_linux_amd64 disagrees",
		},
		{
			name: "resource data checksum mismatch",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, distributionDocParseChecksumAsset),
					[]byte(strings.Repeat("0", 64)+"  "+distributionDocParseAsset+"\n"), 0o644)
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "resource data checksum",
		},
		{
			name: "malformed freshness manifest",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "vrooli-autoheal-loop_linux_amd64.freshness.json"), []byte("{not json"), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "freshness manifest",
		},
		{
			name: "mismatched node fingerprint sidecar",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "vrooli_linux_amd64.fp"), []byte(strings.Repeat("e", 64)+"\n"), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "different build fingerprints",
		},
		{
			name: "managed-service sidecar is unexpected",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				writeFixtureFile(t, filepath.Join(fixture.dir, "vault_linux_amd64.build.json"), []byte("{}\n"), 0o644)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "vault_linux_amd64",
		},
		{
			name: "malformed deferred resource targets",
			mutate: func(t *testing.T, fixture *distributionFixture) {
				fixture.deferredJSON = "{\"resource\":\"vault\"}\n"
				fixture.syncResourceMetadata(t)
				fixture.rewriteManifestAndSignature(t)
			},
			wantErr: "deferred resource targets",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newDistributionFixture(t)
			tc.mutate(t, fixture)
			_, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustProduction)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("VerifyReleaseDistribution error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestVerifyReleaseDistributionAcceptsDirectoryServiceTree(t *testing.T) {
	fixture := newDistributionFixture(t)
	service := filepath.Join(fixture.dir, "postgres_linux_amd64")
	if err := os.Remove(service); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(service, "server", "postgres"), []byte("server tree\n"), 0o755)
	writeFixtureFile(t, filepath.Join(service, "lib", "libpq.so"), []byte("library\n"), 0o644)
	fixture.syncResourceMetadata(t)
	fixture.rewriteManifestAndSignature(t)
	if _, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustProduction); err != nil {
		t.Fatalf("VerifyReleaseDistribution directory service: %v", err)
	}
}

func TestVerifyReleaseDistributionRefusesChangedDirectoryServiceTree(t *testing.T) {
	fixture := newDistributionFixture(t)
	service := filepath.Join(fixture.dir, "postgres_linux_amd64")
	if err := os.Remove(service); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(service, "server", "postgres"), []byte("server tree\n"), 0o755)
	fixture.syncResourceMetadata(t)
	fixture.rewriteManifestAndSignature(t)
	writeFixtureFile(t, filepath.Join(service, "extra.txt"), []byte("extra\n"), 0o644)
	_, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustProduction)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch for postgres_linux_amd64") {
		t.Fatalf("VerifyReleaseDistribution changed service tree error = %v", err)
	}
}

func rightTrimNewline(raw []byte) []byte {
	return []byte(strings.TrimRight(string(raw), "\n"))
}

func TestVerifyReleaseDistributionDevelopmentLocalAcceptsUnsignedDryRun(t *testing.T) {
	fixture := newDistributionFixture(t)
	writeFixtureFile(t, filepath.Join(fixture.dir, "DRY-RUN-NOT-RELEASABLE"), []byte("not releasable\n"), 0o644)
	fixture.rewriteManifestAndSignature(t)
	if err := os.Remove(filepath.Join(fixture.dir, SignatureAsset)); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustDevelopmentLocal); err != nil {
		t.Fatalf("development-local dry-run rejected: %v", err)
	}
	if _, err := VerifyReleaseDistribution(fixture.dir, fixture.anchorPath, fixture.expected, DistributionTrustProduction); err == nil || !strings.Contains(err.Error(), "SHA256SUMS.sig") {
		t.Fatalf("production accepted unsigned dry-run: %v", err)
	}
}
