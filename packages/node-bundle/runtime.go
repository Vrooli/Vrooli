package nodebundle

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

const (
	// RuntimeSchemaV1 is the original signed metadata selection without the
	// Windows Desktop Companion. Existing signed v1 generations remain valid.
	RuntimeSchemaV1 = 1
	// RuntimeSchema is the current signed metadata selection. For Windows x64
	// it includes the Desktop Companion executable and its freshness sidecar.
	RuntimeSchema       = 2
	MaxRuntimeInfoBytes = 4 << 20
)

// RuntimeTarget is the currently implemented managed Windows connection.
// Other profiles and targets continue to use their existing distributions.
func RuntimeTarget(t Target) bool { return t.OS == "windows" && t.Arch == "amd64" }

func RuntimeAssetName(t Target) string {
	return fmt.Sprintf("vrooli-runtime-%s-%s-v1.json", t.OS, t.Arch)
}

// RuntimeFile names the public asset and its installed name. These names
// belong to the platform, never to an untrusted downloaded index.
type RuntimeFile struct {
	Asset, Name string
	Executable  bool
}

// RuntimeFiles is the current complete binary selection for a managed
// connection. It has neither developer tools nor workload, database or model
// assets.
func RuntimeFiles(t Target) []RuntimeFile {
	return RuntimeFilesForSchema(RuntimeSchema, t)
}

// RuntimeFilesForSchema returns the closed binary selection for one signed
// runtime metadata schema. Schema v1 has no companion; schema v2 adds the
// Windows x64 Desktop Companion and its sidecar.
func RuntimeFilesForSchema(schema int, t Target) []RuntimeFile {
	files := runtimeBaseFiles(t)
	if schema == RuntimeSchema && RuntimeTarget(t) {
		asset := CompanionAssetName(t)
		files = append(files,
			RuntimeFile{Asset: asset, Name: WindowsCompanion, Executable: true},
			RuntimeFile{Asset: asset + SidecarSuffix, Name: WindowsCompanion + SidecarSuffix, Executable: false},
		)
	}
	return files
}

func runtimeBaseFiles(t Target) []RuntimeFile {
	cli, bridge, agent := Paths(t, false)
	watchdog, loop, manifest := SupportPaths(t, false)
	files := make([]RuntimeFile, 0, 9)
	for _, f := range []RuntimeFile{{CLIAssetName(t), cli, true}, {BridgeCLIAssetName(t), bridge, true}, {AgentAssetName(t), agent, true}} {
		files = append(files, f, RuntimeFile{f.Asset + SidecarSuffix, f.Name + SidecarSuffix, false})
	}
	return append(files, RuntimeFile{WatchdogAssetName(t), watchdog, true}, RuntimeFile{AutohealLoopAssetName(t), loop, true}, RuntimeFile{AutohealLoopManifestAssetName(t), manifest, false})
}

// RuntimeDocuments lists only the public contracts needed to validate
// available commands, plan the host and operate the connection. This is a
// closed list. No paths from downloaded metadata select files to write.
func RuntimeDocuments() []string {
	// The empty root asks for the canonical locations. Never consult an
	// ambient checkout when deciding which names an index may install.
	cli, _ := repocontract.ScenarioCLIManifestRel("")
	service, _ := repocontract.ScenarioServiceManifestRel("")
	bridgeService, _ := repocontract.ScenarioWellKnownRepoRel("", "vrooli-bridge", repocontract.ScenarioPathService)
	bridgeCLI, _ := repocontract.ScenarioCLIManifestRepoRel("", "vrooli-bridge")
	return []string{
		".vrooli/repo-contract.json", ".vrooli/schemas/cli-manifest.schema.json",
		service, cli, bridgeService, bridgeCLI,
	}
}

type RuntimeAsset struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// RuntimeInfo is signed as a normal release asset. Document bytes are
// preserved exactly. The same release manifest must authenticate the index
// and each binary. Never use an index as its own trust root.
type RuntimeInfo struct {
	SchemaVersion int                     `json:"schema_version"`
	Target        Target                  `json:"target"`
	Version       string                  `json:"version"`
	Profile       string                  `json:"profile"`
	Assets        map[string]RuntimeAsset `json:"assets"`
	Documents     map[string][]byte       `json:"documents"`
}

// Files returns the closed binary selection authenticated by this metadata.
func (i RuntimeInfo) Files() []RuntimeFile {
	return RuntimeFilesForSchema(i.SchemaVersion, i.Target)
}

// ReadRuntimeInfo accepts only a complete, minimal, matched selection.
func ReadRuntimeInfo(raw []byte, t Target, version string, signed map[string]string) (RuntimeInfo, error) {
	var info RuntimeInfo
	if !RuntimeTarget(t) || len(raw) > MaxRuntimeInfoBytes || strings.TrimSpace(version) == "" {
		return info, errors.New("invalid managed runtime target or metadata")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&info); err != nil || decoder.Decode(new(any)) != io.EOF {
		return RuntimeInfo{}, errors.New("invalid managed runtime metadata")
	}
	if (info.SchemaVersion != RuntimeSchemaV1 && info.SchemaVersion != RuntimeSchema) || info.Target != t || info.Version != version || info.Profile != setupcontract.ProfileMinimal {
		return RuntimeInfo{}, errors.New("the runtime does not match the selected profile, platform and release")
	}
	files, docs := RuntimeFilesForSchema(info.SchemaVersion, t), RuntimeDocuments()
	if len(info.Assets) != len(files) || len(info.Documents) != len(docs) {
		return RuntimeInfo{}, errors.New("incomplete or unexpected managed runtime contents")
	}
	for _, f := range files {
		asset, ok := info.Assets[f.Asset]
		digest, err := hex.DecodeString(asset.SHA256)
		if !ok || asset.Bytes <= 0 || asset.Bytes > 1<<30 || err != nil || len(digest) != 32 || signed[f.Asset] != asset.SHA256 {
			return RuntimeInfo{}, fmt.Errorf("the release does not authenticate a matching %s", f.Asset)
		}
	}
	for _, path := range docs {
		data := bytes.TrimSpace(info.Documents[path])
		if len(data) == 0 || data[0] != '{' || !json.Valid(data) {
			return RuntimeInfo{}, fmt.Errorf("missing or malformed runtime document %s", path)
		}
	}
	return info, nil
}
