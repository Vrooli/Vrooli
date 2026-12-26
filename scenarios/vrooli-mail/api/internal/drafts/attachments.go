package drafts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
)

const MaxAttachmentBytes = 64 << 20

var ErrAttachmentUnavailable = errors.New("draft attachment unavailable")

// Attachment is an immutable, account-scoped reference to outbound bytes.
type Attachment struct {
	Ref, Filename, MediaType, SHA256 string
	SizeBytes                        int64
}

type AttachmentRepository interface {
	PutAttachment(context.Context, Scope, Attachment, string) error
	GetAttachment(context.Context, Scope, string) (Attachment, string, error)
}

// AttachmentStore is resolved per request so test leases cannot fall through
// to the primary filesystem. Repository and blob stores remain replaceable.
type AttachmentStore struct {
	Repository  AttachmentRepository
	Blobs       func(context.Context) (blobstore.BlobStore, error)
	RecordWrite func(context.Context)
}

func validAttachmentScope(scope Scope) bool {
	return strings.TrimSpace(scope.OwnerSubject) != "" && validAccount(scope.AccountID)
}

// Put stores immutable bytes under an identity derived from content and name.
// A failed metadata write can leave an unreferenced blob for later collection.
func (s AttachmentStore) Put(ctx context.Context, scope Scope, filename, mediaType string, data []byte) (Attachment, error) {
	if s.Repository == nil || s.Blobs == nil || !validAttachmentScope(scope) || len(data) > MaxAttachmentBytes || !utf8.ValidString(filename) || strings.TrimSpace(filename) == "" || len(filename) > 255 || strings.ContainsAny(filename, "/\\\r\n\x00") {
		return Attachment{}, ErrAttachmentUnavailable
	}
	if _, _, err := mime.ParseMediaType(mediaType); err != nil || len(mediaType) > 255 || strings.ContainsAny(mediaType, "\r\n\x00") {
		return Attachment{}, ErrAttachmentUnavailable
	}
	sum := sha256.Sum256(data)
	item := Attachment{Filename: filename, MediaType: mediaType, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))}
	identityBytes, err := json.Marshal(item)
	if err != nil {
		return Attachment{}, ErrAttachmentUnavailable
	}
	id := sha256.Sum256(identityBytes)
	item.Ref = hex.EncodeToString(id[:])
	namespace, err := json.Marshal([]string{scope.OwnerSubject, scope.AccountID, item.Ref})
	if err != nil {
		return Attachment{}, ErrAttachmentUnavailable
	}
	keyHash := sha256.Sum256(namespace)
	key := "draft-attachments/" + hex.EncodeToString(keyHash[:])
	store, err := s.Blobs(ctx)
	if err != nil || store == nil {
		return Attachment{}, ErrAttachmentUnavailable
	}
	if err = store.Put(ctx, key, bytes.NewReader(data), mediaType); err != nil {
		return Attachment{}, ErrAttachmentUnavailable
	}
	if s.RecordWrite != nil {
		s.RecordWrite(ctx)
	}
	if err = s.Repository.PutAttachment(ctx, scope, item, key); err != nil {
		return Attachment{}, ErrAttachmentUnavailable
	}
	return item, nil
}

// Read verifies the retrieved bytes even if the underlying store is damaged.
// Callers must independently authorize scope and recheck before disclosure.
func (s AttachmentStore) Read(ctx context.Context, scope Scope, ref string) (Attachment, []byte, error) {
	if s.Repository == nil || s.Blobs == nil || !validAttachmentScope(scope) {
		return Attachment{}, nil, ErrAttachmentUnavailable
	}
	item, key, err := s.Repository.GetAttachment(ctx, scope, ref)
	if err != nil || item.Ref != ref || item.SizeBytes < 0 || item.SizeBytes > MaxAttachmentBytes {
		return Attachment{}, nil, ErrAttachmentUnavailable
	}
	store, err := s.Blobs(ctx)
	if err != nil || store == nil {
		return Attachment{}, nil, ErrAttachmentUnavailable
	}
	reader, _, err := store.Get(ctx, key)
	if err != nil || reader == nil {
		return Attachment{}, nil, ErrAttachmentUnavailable
	}
	data, readErr := io.ReadAll(io.LimitReader(reader, item.SizeBytes+1))
	closeErr := reader.Close()
	sum := sha256.Sum256(data)
	if readErr != nil || closeErr != nil || int64(len(data)) != item.SizeBytes || hex.EncodeToString(sum[:]) != item.SHA256 {
		return Attachment{}, nil, ErrAttachmentUnavailable
	}
	return item, data, nil
}

func (s AttachmentStore) CanUseDraftAttachments(ctx context.Context, p identity.Principal, account string, refs []string) (bool, error) {
	scope := Scope{OwnerSubject: p.OwnerSubject(), AccountID: account}
	if !p.IsVerified() || !validAttachmentScope(scope) || s.Repository == nil {
		return false, nil
	}
	for _, ref := range refs {
		item, _, err := s.Repository.GetAttachment(ctx, scope, ref)
		if err != nil || item.Ref != ref {
			return false, nil
		}
	}
	return true, nil
}
