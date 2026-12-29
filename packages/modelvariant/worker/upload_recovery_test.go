package worker

import (
	"bytes"
	"os"
	"testing"
)

func TestArtifactUploadRequiresProofAndLeavesNoPartialCopy(t *testing.T) {
	root := t.TempDir()
	_, server, client := testServer(t, root)
	other, err := NewClient(server.URL, "pretend-another-coordinator")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("synthetic adapter artifact")
	digest := sha256HexBytes(body)
	for _, attempt := range []struct {
		sender  *Client
		payload []byte
	}{
		{other, body}, {client, body[:5]},
	} {
		if _, err := attempt.sender.PutBlob(t.Context(), digest, int64(len(attempt.payload)), bytes.NewReader(attempt.payload)); err == nil {
			t.Fatal("accepted unauthorized or incomplete upload")
		}
		if HasBlob(root, digest) {
			t.Fatal("unfinished artifact was published")
		}
		if files, err := os.ReadDir(BlobDir(root)); (err != nil && !os.IsNotExist(err)) || len(files) != 0 {
			t.Fatalf("leftover transfer files: %v, %v", files, err)
		}
	}
	for range 2 {
		receipt, err := client.PutBlob(t.Context(), digest, int64(len(body)), bytes.NewReader(body))
		if err != nil || receipt.SHA256 != digest || receipt.Bytes != int64(len(body)) {
			t.Fatalf("retry: %v, %v", receipt, err)
		}
	}
	files, err := os.ReadDir(BlobDir(root))
	if err != nil || len(files) != 1 || files[0].Name() != digest {
		t.Fatalf("expected one committed copy after replay: %v, %v", files, err)
	}
}
