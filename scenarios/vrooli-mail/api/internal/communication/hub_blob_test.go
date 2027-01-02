package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"connectrpc.com/connect"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

type blobFixture struct {
	calls      int
	badReceipt bool
}

func (f *blobFixture) PutAttachmentBlob(_ context.Context, req *connect.Request[conversations.PutAttachmentBlobRequest]) (*connect.Response[conversations.PutAttachmentBlobResponse], error) {
	f.calls++
	if req.Header().Get("Authorization") != "Bearer fixture" {
		return nil, ErrDecisionBlob
	}
	size := int64(len(req.Msg.Content))
	if f.badReceipt {
		size++
	}
	return connect.NewResponse(&conversations.PutAttachmentBlobResponse{Sha256: req.Msg.Sha256, SizeBytes: size}), nil
}

func TestUploadBlobVerifiesBytesAndReceipt(t *testing.T) {
	data := []byte("fictional attachment")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	fixture := &blobFixture{}
	s := HubSubmitter{Blobs: fixture, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	if err := s.UploadBlob(context.Background(), hash, int64(len(data)), "text/plain", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if fixture.calls != 1 {
		t.Fatalf("calls=%d", fixture.calls)
	}
	if err := s.UploadBlob(context.Background(), hash, int64(len(data)), "text/plain", bytes.NewReader([]byte("different bytes"))); err == nil {
		t.Fatal("changed bytes accepted")
	}
	if err := s.UploadBlob(context.Background(), hash, int64(len(data))-1, "text/plain", bytes.NewReader(data)); err == nil {
		t.Fatal("wrong size accepted")
	}
	if fixture.calls != 1 {
		t.Fatal("unverified bytes reached Hub")
	}
	fixture.badReceipt = true
	if err := s.UploadBlob(context.Background(), hash, int64(len(data)), "text/plain", bytes.NewReader(data)); err == nil {
		t.Fatal("invalid receipt accepted")
	}
	if err := s.UploadBlob(context.Background(), hash, maxHubBlobBytes+1, "text/plain", bytes.NewReader(nil)); err == nil {
		t.Fatal("oversized blob accepted")
	}
}
