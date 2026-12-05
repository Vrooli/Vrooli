package communication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

const maxHubBlobBytes int64 = 64 << 20

type HubBlobs interface {
	PutAttachmentBlob(context.Context, *connect.Request[conversations.PutAttachmentBlobRequest]) (*connect.Response[conversations.PutAttachmentBlobResponse], error)
}

var ErrDecisionBlob = errors.New("decision attachment could not be verified or stored")

// UploadBlob verifies the exact bytes before upload and verifies Hub's receipt.
// Callers must authorize access to the source before providing the reader.
// This stores a Hub attachment; it does not create a decision or send email.
func (s HubSubmitter) UploadBlob(ctx context.Context, expectedHash string, expectedSize int64, mediaType string, source io.Reader) error {
	if s.Blobs == nil || s.Authorization == nil || source == nil || !validSHA256(expectedHash) || expectedSize < 0 || expectedSize > maxHubBlobBytes {
		return ErrDecisionBlob
	}
	data, err := io.ReadAll(io.LimitReader(source, expectedSize+1))
	if err != nil || int64(len(data)) != expectedSize {
		return ErrDecisionBlob
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != expectedHash {
		return ErrDecisionBlob
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	auth, err := s.Authorization(ctx)
	if err != nil || auth == "" {
		return ErrDecisionBlob
	}
	req := connect.NewRequest(&conversations.PutAttachmentBlobRequest{Sha256: expectedHash, MediaType: mediaType, Content: data})
	req.Header().Set("Authorization", auth)
	resp, err := s.Blobs.PutAttachmentBlob(ctx, req)
	if err != nil || resp == nil || resp.Msg == nil || resp.Msg.Sha256 != expectedHash || resp.Msg.SizeBytes != expectedSize {
		return ErrDecisionBlob
	}
	return nil
}
