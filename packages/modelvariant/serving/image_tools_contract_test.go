//go:build image_tools_contract

package serving

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// TestOutsideCallers owns an isolated Image Tools registry and temporary CLI.
func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	cli, err := exec.LookPath("image-tools")
	if base == "" || base != os.Getenv("IMAGE_TOOLS_API_URL") || err != nil || cli != filepath.Join(os.Getenv("VROOLI_HOME"), "image-tools") {
		t.Fatal("run through the Image Tools caller test")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture_lora.safetensors")
	header := []byte(`{"lora_down.weight":{"dtype":"F32","shape":[1,1],"data_offsets":[0,4]}}`)
	body := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))
	body = append(body, header...)
	body = append(body, 0, 0, 0, 0)
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	projection := testProjection(path, hex.EncodeToString(sum[:]), int64(len(body)))
	projection.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	projection.Artifact.Format = "safetensors"
	handoff, manifest, err := PlanImageAdapter(projection, ImageAdapterOptions{
		Architecture: "sd15", ID: "fixture-lora", Name: "Fixture LoRA", OutputDir: filepath.Join(dir, "bundle"),
	})
	if err != nil {
		t.Fatal(err)
	}
	command := handoff.Import.Command
	out, err := exec.CommandContext(t.Context(), command[0], command[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("import bundle: %v %s", err, out)
	}
	record, err := os.ReadFile(manifest + ".import-receipt.json")
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Registered, Ready, Attested bool
		ID                          string `json:"adapter_id"`
	}
	if err := json.Unmarshal(record, &receipt); err != nil || !receipt.Registered || receipt.Ready || receipt.Attested || receipt.ID != handoff.Adapter.ID {
		t.Fatalf("unexpected registration: %s, %v", record, err)
	}
}
