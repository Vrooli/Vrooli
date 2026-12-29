package wintrust

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	fixtureProtectedRoot = `C:\Program Files\WindowsApps`
	fixturePackageRoot   = fixtureProtectedRoot + `\MicrosoftWindows.WindowsSandbox_0.8.114.0_x64__cw5n1h2txyewy`
	fixtureCandidate     = fixturePackageRoot + `\wsb.exe`
	fixtureStoreFileSize = 156160
)

func fixtureStoreFile() []byte {
	content := make([]byte, fixtureStoreFileSize)
	for index := range content {
		content[index] = byte((index*37 + 11) % 251)
	}
	return content
}

func fixtureStoreBlocks(content []byte) []StoreSandboxBlock {
	blocks := make([]StoreSandboxBlock, 0, (len(content)+int(storeSandboxBlockSize)-1)/int(storeSandboxBlockSize))
	for offset := 0; offset < len(content); offset += int(storeSandboxBlockSize) {
		end := offset + int(storeSandboxBlockSize)
		if end > len(content) {
			end = len(content)
		}
		digest := sha256.Sum256(content[offset:end])
		blocks = append(blocks, StoreSandboxBlock{
			Hash:       base64.StdEncoding.EncodeToString(digest[:]),
			StoredSize: int64(end - offset),
		})
	}
	return blocks
}

func validStoreSandboxObservation() StoreSandboxObservation {
	content := fixtureStoreFile()
	return StoreSandboxObservation{
		Schema:  StoreSandboxObservationSchema,
		OK:      true,
		Failure: "",
		Packages: []StoreSandboxPackage{{
			IDName:                  WindowsSandboxStoreIdentity.Name,
			IDFamilyName:            WindowsSandboxStoreIdentity.FamilyName,
			IDFullName:              WindowsSandboxStoreIdentity.Name + "_0.8.114.0_x64__" + WindowsSandboxStoreIdentity.PublisherID,
			IDPublisher:             WindowsSandboxStoreIdentity.Publisher,
			IDPublisherID:           WindowsSandboxStoreIdentity.PublisherID,
			Version:                 "0.8.114.0",
			SignatureKind:           "Store",
			SignatureKindID:         3,
			StatusOK:                true,
			IsDevelopmentMode:       false,
			InstalledLocation:       fixturePackageRoot,
			ContentIntegrityChecked: true,
			ContentIntegrity:        true,
			ContentMetadataRead:     true,
			BlockMapMember:          true,
			BlockMapHashMethod:      storeBlockMapSHA256HashMethod,
			BlockMapSize:            int64(len(content)),
			BlockMapBlocks:          fixtureStoreBlocks(content),
			ManifestExecutable:      true,
			ManifestAlias:           false,
		}},
	}
}

func TestWindowsSandboxStoreIdentityMatchesConfirmedOwnerReport(t *testing.T) {
	want := StorePackageIdentity{
		Name:        "MicrosoftWindows.WindowsSandbox",
		FamilyName:  "MicrosoftWindows.WindowsSandbox_cw5n1h2txyewy",
		Publisher:   "CN=Microsoft Windows, O=Microsoft Corporation, L=Redmond, S=Washington, C=US",
		PublisherID: "cw5n1h2txyewy",
	}
	if WindowsSandboxStoreIdentity != want {
		t.Fatalf("confirmed Store identity changed: %+v", WindowsSandboxStoreIdentity)
	}
}

func TestEvaluateStoreSandboxObservationAcceptsVerifiedStoreFixture(t *testing.T) {
	if err := EvaluateStoreSandboxObservation(validStoreSandboxObservation(), fixtureCandidate, fixtureProtectedRoot, WindowsSandboxStoreIdentity); err != nil {
		t.Fatalf("verified Store fixture rejected: %v", err)
	}
}

func TestEvaluateStoreSandboxObservationAcceptsManifestAliasOrOmittedBlockSizes(t *testing.T) {
	aliasOnly := validStoreSandboxObservation()
	aliasOnly.Packages[0].ManifestExecutable = false
	aliasOnly.Packages[0].ManifestAlias = true
	if err := EvaluateStoreSandboxObservation(aliasOnly, fixtureCandidate, fixtureProtectedRoot, WindowsSandboxStoreIdentity); err != nil {
		t.Fatalf("alias-only manifest declaration rejected: %v", err)
	}
	derivedSizes := validStoreSandboxObservation()
	for index := range derivedSizes.Packages[0].BlockMapBlocks {
		derivedSizes.Packages[0].BlockMapBlocks[index].StoredSize = 0
	}
	if err := EvaluateStoreSandboxObservation(derivedSizes, fixtureCandidate, fixtureProtectedRoot, WindowsSandboxStoreIdentity); err != nil {
		t.Fatalf("block map without explicit block sizes rejected: %v", err)
	}
}

func TestEvaluateStoreSandboxObservationRejectsUnverifiedFixtures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*StoreSandboxObservation)
	}{
		{name: "not ok", mutate: func(o *StoreSandboxObservation) { o.OK = false; o.Failure = "inspection_failed" }},
		{name: "failure marker on success", mutate: func(o *StoreSandboxObservation) { o.Failure = "inspection_failed" }},
		{name: "wrong schema", mutate: func(o *StoreSandboxObservation) { o.Schema = "other/v1" }},
		{name: "no package", mutate: func(o *StoreSandboxObservation) { o.Packages = nil }},
		{name: "multiple versions", mutate: func(o *StoreSandboxObservation) { o.Packages = append(o.Packages, o.Packages[0]) }},
		{name: "substituted package name", mutate: func(o *StoreSandboxObservation) { o.Packages[0].IDName = "MicrosoftWindows.WindowsSandboxFake" }},
		{name: "substituted family", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].IDFamilyName = "MicrosoftWindows.WindowsSandbox_8wekyb3d8bbwe"
		}},
		{name: "substituted publisher", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].IDPublisher = "CN=Microsoft Corporation, O=Microsoft Corporation, L=Redmond, S=Washington, C=US"
		}},
		{name: "substituted publisher id", mutate: func(o *StoreSandboxObservation) { o.Packages[0].IDPublisherID = "8wekyb3d8bbwe" }},
		{name: "missing full name", mutate: func(o *StoreSandboxObservation) { o.Packages[0].IDFullName = "" }},
		{name: "missing version", mutate: func(o *StoreSandboxObservation) { o.Packages[0].Version = "" }},
		{name: "three part version", mutate: func(o *StoreSandboxObservation) { o.Packages[0].Version = "0.8.114" }},
		{name: "non numeric version", mutate: func(o *StoreSandboxObservation) { o.Packages[0].Version = "0.8.114.x" }},
		{name: "version component out of range", mutate: func(o *StoreSandboxObservation) { o.Packages[0].Version = "0.8.65536.0" }},
		{name: "full name wrong version", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].IDFullName = WindowsSandboxStoreIdentity.Name + "_9.9.9.9_x64__" + WindowsSandboxStoreIdentity.PublisherID
		}},
		{name: "full name wrong publisher suffix", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].IDFullName = WindowsSandboxStoreIdentity.Name + "_0.8.114.0_x64__8wekyb3d8bbwe"
		}},
		{name: "full name missing architecture", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].IDFullName = WindowsSandboxStoreIdentity.Name + "_0.8.114.0___" + WindowsSandboxStoreIdentity.PublisherID
		}},
		{name: "signature developer", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].SignatureKind = "Developer"
			o.Packages[0].SignatureKindID = 1
		}},
		{name: "signature enterprise", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].SignatureKind = "Enterprise"
			o.Packages[0].SignatureKindID = 2
		}},
		{name: "signature system", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].SignatureKind = "System"
			o.Packages[0].SignatureKindID = 4
		}},
		{name: "signature store text with wrong id", mutate: func(o *StoreSandboxObservation) { o.Packages[0].SignatureKindID = 0 }},
		{name: "signature store id with wrong text", mutate: func(o *StoreSandboxObservation) { o.Packages[0].SignatureKind = "None" }},
		{name: "status not healthy", mutate: func(o *StoreSandboxObservation) { o.Packages[0].StatusOK = false }},
		{name: "development mode", mutate: func(o *StoreSandboxObservation) { o.Packages[0].IsDevelopmentMode = true }},
		{name: "integrity not checked", mutate: func(o *StoreSandboxObservation) { o.Packages[0].ContentIntegrityChecked = false }},
		{name: "integrity false", mutate: func(o *StoreSandboxObservation) { o.Packages[0].ContentIntegrity = false }},
		{name: "metadata not read", mutate: func(o *StoreSandboxObservation) { o.Packages[0].ContentMetadataRead = false }},
		{name: "block map does not own candidate", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapMember = false }},
		{name: "manifest does not declare candidate", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].ManifestExecutable = false
			o.Packages[0].ManifestAlias = false
		}},
		{name: "unsupported digest method", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapHashMethod = "http://www.w3.org/2000/09/xmldsig#sha1"
		}},
		{name: "missing digest method", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapHashMethod = "" }},
		{name: "missing block map size", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapSize = 0 }},
		{name: "negative block map size", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapSize = -1 }},
		{name: "oversized block map file", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapSize = maxStoreSandboxFileSize + 1 }},
		{name: "missing blocks", mutate: func(o *StoreSandboxObservation) { o.Packages[0].BlockMapBlocks = nil }},
		{name: "too many blocks", mutate: func(o *StoreSandboxObservation) {
			blocks := make([]StoreSandboxBlock, maxStoreSandboxBlocks+1)
			for index := range blocks {
				blocks[index] = o.Packages[0].BlockMapBlocks[0]
			}
			o.Packages[0].BlockMapBlocks = blocks
		}},
		{name: "hash not canonical base64 length", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks[0].Hash = strings.Repeat("A", 43)
		}},
		{name: "hash malformed base64", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks[0].Hash = strings.Repeat("!", 44)
		}},
		{name: "hash wrong decoded size", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks[0].Hash = base64.StdEncoding.EncodeToString(make([]byte, 31))
		}},
		{name: "too few blocks", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks = o.Packages[0].BlockMapBlocks[:2]
		}},
		{name: "surplus block", mutate: func(o *StoreSandboxObservation) {
			p := &o.Packages[0]
			p.BlockMapBlocks = append(p.BlockMapBlocks, p.BlockMapBlocks[0])
		}},
		{name: "invalid stored size", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks[0].StoredSize = 1 << 32
		}},
		{name: "negative block size", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].BlockMapBlocks[0].StoredSize = -1
		}},
		{name: "installed outside WindowsApps", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = `C:\Program Files\Other\MicrosoftWindows.WindowsSandbox_0.8.114.0_x64__cw5n1h2txyewy`
		}},
		{name: "installed nested under WindowsApps", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = fixtureProtectedRoot + `\nested\package`
		}},
		{name: "installed at WindowsApps root", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = fixtureProtectedRoot
		}},
		{name: "installed trailing slash", mutate: func(o *StoreSandboxObservation) { o.Packages[0].InstalledLocation += `\` }},
		{name: "installed forward slash", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = strings.ReplaceAll(fixturePackageRoot, `\`, `/`)
		}},
		{name: "installed traversal", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = fixtureProtectedRoot + `\..\package`
		}},
		{name: "installed relative", mutate: func(o *StoreSandboxObservation) {
			o.Packages[0].InstalledLocation = `WindowsApps\MicrosoftWindows.WindowsSandbox_0.8.114.0_x64__cw5n1h2txyewy`
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observation := validStoreSandboxObservation()
			tc.mutate(&observation)
			if err := EvaluateStoreSandboxObservation(observation, fixtureCandidate, fixtureProtectedRoot, WindowsSandboxStoreIdentity); err == nil {
				t.Fatal("unverified fixture was accepted")
			}
		})
	}
}

func TestEvaluateStoreSandboxObservationRejectsCandidateSubstitutions(t *testing.T) {
	cases := []struct {
		name      string
		candidate string
		root      string
	}{
		{name: "wrong basename", candidate: fixturePackageRoot + `\other.exe`, root: fixtureProtectedRoot},
		{name: "nested candidate", candidate: fixturePackageRoot + `\sub\wsb.exe`, root: fixtureProtectedRoot},
		{name: "other package", candidate: fixtureProtectedRoot + `\MicrosoftWindows.WindowsSandbox_9.9.9.0_x64__cw5n1h2txyewy\wsb.exe`, root: fixtureProtectedRoot},
		{name: "outside root", candidate: `C:\Windows\System32\wsb.exe`, root: fixtureProtectedRoot},
		{name: "relative candidate", candidate: `WindowsApps\MicrosoftWindows.WindowsSandbox_0.8.114.0_x64__cw5n1h2txyewy\wsb.exe`, root: fixtureProtectedRoot},
		{name: "forward slash candidate", candidate: strings.ReplaceAll(fixtureCandidate, `\`, `/`), root: fixtureProtectedRoot},
		{name: "traversal candidate", candidate: fixturePackageRoot + `\..\MicrosoftWindows.WindowsSandbox_0.8.114.0_x64__cw5n1h2txyewy\wsb.exe`, root: fixtureProtectedRoot},
		{name: "trailing slash candidate", candidate: fixtureCandidate + `\`, root: fixtureProtectedRoot},
		{name: "wrong protected root", candidate: fixtureCandidate, root: `C:\Program Files\Other`},
		{name: "relative protected root", candidate: fixtureCandidate, root: `WindowsApps`},
		{name: "trailing slash root", candidate: fixtureCandidate, root: fixtureProtectedRoot + `\`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := EvaluateStoreSandboxObservation(validStoreSandboxObservation(), tc.candidate, tc.root, WindowsSandboxStoreIdentity); err == nil {
				t.Fatal("substituted candidate was accepted")
			}
		})
	}
}

func TestVerifyStoreSandboxBlockMapContentMatchesLockedBytes(t *testing.T) {
	content := fixtureStoreFile()
	pkg := validStoreSandboxObservation().Packages[0]
	read := func(offset int64, buffer []byte) error {
		if offset < 0 || offset+int64(len(buffer)) > int64(len(content)) {
			return errors.New("read out of range")
		}
		copy(buffer, content[offset:offset+int64(len(buffer))])
		return nil
	}
	if err := verifyStoreSandboxBlockMapContent(context.Background(), pkg, read); err != nil {
		t.Fatalf("matching block map content rejected: %v", err)
	}
	altered := append([]byte(nil), content...)
	altered[len(altered)-1] ^= 0xff
	readAltered := func(offset int64, buffer []byte) error {
		copy(buffer, altered[offset:offset+int64(len(buffer))])
		return nil
	}
	if err := verifyStoreSandboxBlockMapContent(context.Background(), pkg, readAltered); err == nil {
		t.Fatal("altered candidate bytes were accepted")
	}
	sizeMismatch := pkg
	sizeMismatch.BlockMapSize++
	if err := verifyStoreSandboxBlockMapContent(context.Background(), sizeMismatch, read); err == nil {
		t.Fatal("size mismatch was accepted")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := verifyStoreSandboxBlockMapContent(cancelled, pkg, read); err == nil {
		t.Fatal("cancelled block verification was accepted")
	}
}

func TestParseStoreSandboxObservationStrict(t *testing.T) {
	valid, err := json.Marshal(validStoreSandboxObservation())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseStoreSandboxObservation(valid)
	if err != nil {
		t.Fatalf("valid observation rejected: %v", err)
	}
	if err := EvaluateStoreSandboxObservation(parsed, fixtureCandidate, fixtureProtectedRoot, WindowsSandboxStoreIdentity); err != nil {
		t.Fatalf("parsed observation rejected: %v", err)
	}
	text := string(valid)
	cases := []struct {
		name string
		data string
	}{
		{name: "empty", data: ""},
		{name: "truncated", data: text[:len(text)-1]},
		{name: "trailing value", data: text + `{}`},
		{name: "unknown package field", data: strings.Replace(text, `"version":"0.8.114.0"`, `"version":"0.8.114.0","extra":true`, 1)},
		{name: "unknown top field", data: strings.Replace(text, `"failure":""`, `"failure":"","extra":true`, 1)},
		{name: "wrong schema", data: strings.Replace(text, StoreSandboxObservationSchema, "other/v1", 1)},
		{name: "failed without recognized marker", data: `{"schema":"vrooli-windows-store-sandbox/v1","ok":false,"failure":"","packages":[]}`},
		{name: "failed with recognized marker", data: `{"schema":"vrooli-windows-store-sandbox/v1","ok":false,"failure":"inspection_failed","packages":[]}`},
		{name: "failure marker with ok", data: `{"schema":"vrooli-windows-store-sandbox/v1","ok":true,"failure":"inspection_failed","packages":[]}`},
		{name: "null", data: `null`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseStoreSandboxObservation([]byte(tc.data)); err == nil {
				t.Fatal("invalid observation was accepted")
			}
		})
	}
}

func TestStoreBlockMapHashesInstalledBytesEvenForCompressedMSIX(t *testing.T) {
	pkg := validStoreSandboxObservation().Packages[0]
	content := fixtureStoreFile()
	for i, n := range []int64{32768, 65548, 1753} {
		pkg.BlockMapBlocks[i].StoredSize = n
	}
	read := func(offset int64, b []byte) error {
		copy(b, content[offset:])
		return nil
	}
	if err := verifyStoreSandboxBlockMapContent(t.Context(), pkg, read); err != nil {
		t.Fatal(err)
	}
	content[len(content)-1] ^= 1
	if err := verifyStoreSandboxBlockMapContent(t.Context(), pkg, read); err == nil {
		t.Fatal("modified byte in final partial block was accepted")
	}
}

func TestSandboxLauncherLocationOwnership(t *testing.T) {
	const system = `C:\Windows\System32`
	for _, tc := range []struct {
		path string
		want sandboxOrigin
	}{
		{system + `\wsb.exe`, systemOrigin},
		{fixtureCandidate, storeOrigin},
		{strings.ToUpper(fixtureCandidate), storeOrigin},
		{`C:\Users\private\wsb.exe`, unknownOrigin},
		{fixtureProtectedRoot + `\wsb.exe`, unknownOrigin},
		{fixturePackageRoot + `\nested\wsb.exe`, unknownOrigin},
		{fixturePackageRoot + `\..\wsb.exe`, unknownOrigin},
		{system + `\folder\wsb.exe`, unknownOrigin},
		{system + `\wsb.exe:other`, unknownOrigin},
		{fixturePackageRoot + `\other.exe`, unknownOrigin},
	} {
		got, err := sandboxOriginAt(tc.path, system, fixtureProtectedRoot)
		if tc.want != got || (err != nil) != (got == unknownOrigin) {
			t.Errorf("origin for %q: %v, %v", tc.path, got, err)
		}
		if err != nil && strings.Contains(err.Error(), tc.path) {
			t.Fatal("path returned in diagnostic")
		}
	}
}

func TestStoreInspectionNamesOnlyRecognizedFailureStages(t *testing.T) {
	for _, stage := range []string{"assembly", "identity", "async-binding", "package-query", "package-status", "block-map", "manifest", "metadata", "serialization", "private-path-text"} {
		msg, err := json.Marshal(StoreSandboxObservation{Schema: StoreSandboxObservationSchema, Failure: stage})
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParseStoreSandboxObservation(msg)
		if err == nil || strings.Contains(err.Error(), stage) != (stage != "private-path-text") {
			t.Fatalf("stage %q: %v", stage, err)
		}
	}
}
