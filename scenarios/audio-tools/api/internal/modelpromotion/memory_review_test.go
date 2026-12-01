package modelpromotion

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

var memoryLinuxCPU = modelcatalog.Platform{OS: "linux", Arch: "amd64"}

func memoryReviewFixture(t *testing.T, item trustfloor.QualificationEvidence) fs.FS {
	t.Helper()
	var receipt trustfloor.ModelMemoryReceipt
	if err := json.Unmarshal(item.MachineJSON, &receipt); err != nil {
		t.Fatal(err)
	}
	return memoryRegisterFixture(t, reviewedMeasurement{
		ReleaseRef: item.ID, ReceiptID: item.ID, ArtifactRef: memoryMeasurementArtifactRef(receipt, item.ObservedAt), ObservedAt: item.ObservedAt,
		MachineJSON: string(item.MachineJSON), MachineSHA256: fmt.Sprintf("%x", sha256.Sum256(item.MachineJSON)),
		ReviewRef: "isolated-test-reviewed-observation",
	})
}

func memoryRegisterFixture(t *testing.T, review reviewedMeasurement) fs.FS {
	t.Helper()
	data, err := json.Marshal(map[string]any{"schema_version": 1, "reviews": []reviewedMeasurement{review}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, modelMemoryReviewFile), data, 0600); err != nil {
		t.Fatal(err)
	}
	return os.DirFS(dir)
}

func TestMemoryRegisterRejectsUnreviewedOrAlteredContent(t *testing.T) {
	ctx := context.Background()
	catalog := modelcatalog.Default()
	model, _ := catalog.ByID("whisper-small")
	review := reviewedMeasurement{
		ReleaseRef: "memory-slot-linux", ReceiptID: "original", ArtifactRef: "audio-tools:model-memory:fixture", ReviewRef: "isolated-review",
		MachineJSON: `{"peak":900}`, ObservedAt: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
	}
	review.MachineSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(review.MachineJSON)))
	resolver := MemoryResolver{Register: memoryRegisterFixture(t, review), Catalog: catalog, Platform: memoryLinuxCPU}
	if _, err := resolver.ResolvePromotionReceipt(ctx, FacetMemory, "caller-replay", model); err == nil || !strings.Contains(err.Error(), "entry is missing") {
		t.Fatalf("a different reference inherited reviewed content: %v", err)
	}
	review.MachineJSON = `{"peak":1}`
	resolver.Register = memoryRegisterFixture(t, review)
	if _, err := resolver.ResolvePromotionReceipt(ctx, FacetMemory, review.ReleaseRef, model); err == nil || !strings.Contains(err.Error(), "does not match the reviewed receipt") {
		t.Fatalf("altered reviewed content was not caught: %v", err)
	}
	resolver.Register = ScenarioQualificationRegisterFS()
	if _, err := resolver.ResolvePromotionReceipt(ctx, FacetMemory, review.ReleaseRef, model); err == nil || !strings.Contains(err.Error(), "entry is missing") {
		t.Fatalf("actual review register accepted hypothetical evidence: %v", err)
	}
}
