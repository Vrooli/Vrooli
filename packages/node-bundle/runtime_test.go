package nodebundle

import (
	"encoding/json"
	"strings"
	"testing"
)

func runtimeTestInfo(target Target, schema int, version string, signed map[string]string) RuntimeInfo {
	info := RuntimeInfo{
		SchemaVersion: schema, Target: target, Version: version, Profile: "minimal",
		Assets: map[string]RuntimeAsset{}, Documents: map[string][]byte{},
	}
	for _, file := range RuntimeFilesForSchema(schema, target) {
		info.Assets[file.Asset] = RuntimeAsset{Bytes: 13, SHA256: signed[file.Asset]}
	}
	for _, doc := range RuntimeDocuments() {
		info.Documents[doc] = []byte("{}")
	}
	return info
}

func TestManagedRuntimeIndexHasClosedSelection(t *testing.T) {
	target := Target{OS: "windows", Arch: "amd64"}
	signed := map[string]string{}
	for _, file := range RuntimeFiles(target) {
		signed[file.Asset] = strings.Repeat("f", 64)
	}
	info := runtimeTestInfo(target, RuntimeSchema, "v1.0.0", signed)
	companionAsset := CompanionAssetName(target)
	if info.Assets[companionAsset].Bytes == 0 || info.Assets[companionAsset+SidecarSuffix].Bytes == 0 {
		t.Fatalf("schema %d runtime is missing the Windows companion selection", RuntimeSchema)
	}
	original, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRuntimeInfo(original, target, info.Version, signed); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*RuntimeInfo){
		"other platform": func(i *RuntimeInfo) { i.Target.Arch = "arm64" },
		"other release":  func(i *RuntimeInfo) { i.Version = "v1.0.1" },
		"other profile":  func(i *RuntimeInfo) { i.Profile = "standard" },
		"unsigned": func(i *RuntimeInfo) {
			i.Assets[AgentAssetName(target)] = RuntimeAsset{Bytes: 13, SHA256: strings.Repeat("0", 64)}
		},
		"unsigned companion": func(i *RuntimeInfo) {
			i.Assets[companionAsset] = RuntimeAsset{Bytes: 13, SHA256: strings.Repeat("0", 64)}
		},
		"missing companion": func(i *RuntimeInfo) {
			delete(i.Assets, companionAsset)
			delete(i.Assets, companionAsset+SidecarSuffix)
		},
		"missing companion sidecar": func(i *RuntimeInfo) {
			delete(i.Assets, companionAsset+SidecarSuffix)
		},
		"extra": func(i *RuntimeInfo) { i.Documents["../elsewhere"] = []byte("{}") },
		"substitution": func(i *RuntimeInfo) {
			delete(i.Assets, AgentAssetName(target))
			i.Assets["another-agent.exe"] = i.Assets[CLIAssetName(target)]
		},
		"schema": func(i *RuntimeInfo) { i.Documents[".vrooli/schemas/cli-manifest.schema.json"] = []byte("invalid") },
	} {
		t.Run(name, func(t *testing.T) {
			var candidate RuntimeInfo
			if err := json.Unmarshal(original, &candidate); err != nil {
				t.Fatal(err)
			}
			edit(&candidate)
			raw, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ReadRuntimeInfo(raw, target, info.Version, signed); err == nil {
				t.Fatal("accepted changed selection")
			}
		})
	}
}

func TestManagedRuntimeAcceptsSignedLegacyV1WithoutCompanion(t *testing.T) {
	target := Target{OS: "windows", Arch: "amd64"}
	signed := map[string]string{}
	for _, file := range RuntimeFilesForSchema(RuntimeSchemaV1, target) {
		signed[file.Asset] = strings.Repeat("e", 64)
	}
	info := runtimeTestInfo(target, RuntimeSchemaV1, "v1.0.0", signed)
	if _, ok := info.Assets[CompanionAssetName(target)]; ok {
		t.Fatal("legacy runtime unexpectedly carries the companion")
	}
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRuntimeInfo(raw, target, info.Version, signed); err != nil {
		t.Fatal(err)
	}
	// A v1 document that smuggles in a companion is not a legacy selection.
	info.Assets[CompanionAssetName(target)] = RuntimeAsset{Bytes: 13, SHA256: signed[AgentAssetName(target)]}
	info.Assets[CompanionAssetName(target)+SidecarSuffix] = RuntimeAsset{Bytes: 13, SHA256: signed[AgentAssetName(target)+SidecarSuffix]}
	raw, err = json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRuntimeInfo(raw, target, info.Version, signed); err == nil {
		t.Fatal("legacy schema accepted a companion asset")
	}
	// Unknown schemas fail closed instead of silently using either selection.
	info.SchemaVersion = 3
	raw, err = json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRuntimeInfo(raw, target, info.Version, signed); err == nil {
		t.Fatal("accepted an unsupported runtime schema")
	}
}
