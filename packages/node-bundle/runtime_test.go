package nodebundle

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestManagedRuntimeIndexHasClosedSelection(t *testing.T) {
	target := Target{OS: "windows", Arch: "amd64"}
	signed := map[string]string{}
	info := RuntimeInfo{
		SchemaVersion: RuntimeSchema, Target: target, Version: "v1.0.0", Profile: "minimal",
		Assets: map[string]RuntimeAsset{}, Documents: map[string][]byte{},
	}
	for _, file := range RuntimeFiles(target) {
		signed[file.Asset] = strings.Repeat("f", 64)
		info.Assets[file.Asset] = RuntimeAsset{Bytes: 13, SHA256: signed[file.Asset]}
	}
	for _, doc := range RuntimeDocuments() {
		info.Documents[doc] = []byte("{}")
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
