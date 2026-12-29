package deliveryramp

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWindowsPackageReportBindsEveryAdmittedCoordinate(t *testing.T) {
	digest := func(letter string) string { return "sha256:" + strings.Repeat(letter, 64) }
	q := ArtifactQualification{
		Scenario: "notes", ProfileID: "notes/package", CandidateCommit: "commit", ArtifactManifestDigest: digest("a"), Target: "win-x64",
		Channel: "candidate", PolicyVersion: 6, CandidateID: "candidate", DestinationRevisionID: "dest", AuthorizationEpoch: 3,
		Package: &CustodyPackage{ObjectID: "retained-key", SourceReleaseDigest: strings.Repeat("a", 64), ArtifactDigest: digest("b"), Platform: "windows", Architecture: "x64", Format: "nsis", InstallationScopes: []string{"all-users", "current-user"}, SizeBytes: 100, SignerRef: "authenticode:" + strings.Repeat("1", 40), SignatureDigest: "sha512:" + strings.Repeat("2", 128), PayloadDigest: digest("c"), InventoryDigest: digest("d")},
	}
	raw, err := WindowsPackageReport(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{q.Package.SignerRef, q.Package.ObjectID, q.CandidateID, q.ProfileID, "platform-delivery-proven", "workflow", "installed"} {
		if strings.Contains(string(raw), hidden) {
			t.Fatalf("report includes unexpected field %q", hidden)
		}
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if err := CheckWindowsPackageReport(q, int64(len(raw)), checksum); err != nil {
		t.Fatal(err)
	}
	if CheckWindowsPackageReport(q, int64(len(raw)+1), checksum) == nil {
		t.Fatal("length mutation")
	}
	launch := []byte("{\"launch\":\"passed\"}\n")
	if CheckWindowsPackageReport(q, int64(len(launch)), fmt.Sprintf("%x", sha256.Sum256(launch))) == nil {
		t.Fatal("renamed launch qualified")
	}
	for name, change := range map[string]func(*ArtifactQualification){
		"scenario": func(c *ArtifactQualification) { c.Scenario = "other" }, "profile": func(c *ArtifactQualification) { c.ProfileID = "other" },
		"commit": func(c *ArtifactQualification) { c.CandidateCommit = "different" }, "manifest": func(c *ArtifactQualification) { c.ArtifactManifestDigest = digest("f") },
		"target": func(c *ArtifactQualification) { c.Target = "windows-x64" }, "channel": func(c *ArtifactQualification) { c.Channel = "other" },
		"policy": func(c *ArtifactQualification) { c.PolicyVersion++ }, "candidate": func(c *ArtifactQualification) { c.CandidateID = "other" },
		"destination": func(c *ArtifactQualification) { c.DestinationRevisionID = "other" }, "authority": func(c *ArtifactQualification) { c.AuthorizationEpoch++ },
		"object": func(c *ArtifactQualification) { c.Package.ObjectID = "other" }, "source": func(c *ArtifactQualification) { c.Package.SourceReleaseDigest = strings.Repeat("b", 64) },
		"installer": func(c *ArtifactQualification) { c.Package.ArtifactDigest = digest("f") }, "platform": func(c *ArtifactQualification) { c.Package.Platform = "linux" },
		"architecture": func(c *ArtifactQualification) { c.Package.Architecture = "arm64" }, "format": func(c *ArtifactQualification) { c.Package.Format = "appimage" },
		"scopes": func(c *ArtifactQualification) { c.Package.InstallationScopes = []string{"current-user"} }, "size": func(c *ArtifactQualification) { c.Package.SizeBytes++ },
		"signer":    func(c *ArtifactQualification) { c.Package.SignerRef = "authenticode:" + strings.Repeat("C", 40) },
		"signature": func(c *ArtifactQualification) { c.Package.SignatureDigest = "sha512:" + strings.Repeat("d", 128) },
		"payload":   func(c *ArtifactQualification) { c.Package.PayloadDigest = digest("f") },
		"inventory": func(c *ArtifactQualification) { c.Package.InventoryDigest = digest("f") },
	} {
		t.Run(name, func(t *testing.T) {
			c := q
			p := *q.Package
			p.InstallationScopes = slices.Clone(q.Package.InstallationScopes)
			c.Package = &p
			change(&c)
			if CheckWindowsPackageReport(c, int64(len(raw)), checksum) == nil {
				t.Fatal("unbound field")
			}
		})
	}
}
