package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/ops"
	"image-tools/internal/storage"
)

func TestPrintPrepStagesIdenticalBytesIndependently(t *testing.T) {
	ctx := context.Background()
	_, store, _ := newTestServer(t)
	dispatcher := jobrunner.New()
	RegisterPrintPrepRunner(dispatcher, store, storage.DefaultGuard())
	raw := pngBytes(t, 256, 256)
	ref, err := store.Write(ctx, storage.OutputTarget{BlobKey: "in/print.png"}, bytes.NewReader(raw), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	payload, err := json.Marshal(storedPrintPrepPayload{InputRef: ref, InputSHA256: hex.EncodeToString(hash[:]), Params: &ops.Settings{WidthIn: 1, HeightIn: 1, DPI: 72, InkMode: "1bit"}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(id string) string {
		result, err := dispatcher.Run(ctx, jobs.Job{ID: id, Operation: opid.PrintPrep, Payload: payload}, func(int, string) {})
		if err != nil {
			t.Fatal(err)
		}
		return result.Ref
	}
	if run("first") == run("second") {
		t.Fatal("Independent print jobs share a release key")
	}
}
