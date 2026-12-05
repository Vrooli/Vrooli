package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"vrooli-mail/internal/drafts"
)

// FileSource grants access in the original caller context; IDs, hashes and
// proposal permissions are not substitutes for document-specific authority.
// Version is an opaque source revision and Recheck must fail on revocation or
// content replacement. Implementations must enforce bounded reads themselves.
type FileSource interface {
	ReadReviewFile(context.Context, ProposalScope, string) (ReviewSource, error)
	RecheckReviewFile(context.Context, ProposalScope, string, string) error
}
type ReviewSource struct {
	Content            []byte
	MediaType, Version string
}
type BlobUploader interface {
	UploadBlob(context.Context, string, int64, string, io.Reader) error
}
type SealedPacket struct {
	Attachments []*conversations.AskAttachment
	Recheck     func(context.Context) error
}
type AuthorizedPacketResolver struct {
	Source           FileSource
	Uploader         BlobUploader
	DraftAttachments DraftAttachmentReader
}

func packetName(value string) bool {
	if len(value) < 1 || len(value) > 96 {
		return false
	}
	for i, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || i > 0 && (c == '.' || c == '_' || c == '-')) {
			return false
		}
	}
	return true
}

// ResolveDecisionPacket seals both review evidence and the exact outgoing
// attachment bytes. The two sets retain distinct references in template data.
func (r AuthorizedPacketResolver) ResolveDecisionPacket(ctx context.Context, scope ProposalScope, snapshot Snapshot, review DecisionContext) (SealedPacket, error) {
	if r.Source == nil || r.Uploader == nil || !scope.valid() || scope.AccountID != snapshot.AccountID || len(review.ReviewFiles) > 16 || len(review.OutgoingRefs) != len(snapshot.Attachments) || len(review.OutgoingSourceRefs) != len(snapshot.Attachments) || (len(snapshot.Attachments) > 0 && r.DraftAttachments == nil) {
		return SealedPacket{}, ErrDecisionFilesUnavailable
	}
	type refVersion struct{ ref, version string }
	versions := make([]refVersion, 0, len(review.ReviewFiles))
	packet := make([]*conversations.AskAttachment, 0, len(review.ReviewFiles))
	seen := map[string]bool{}
	var total int64
	var directHuman *identity.Principal
	for _, file := range review.ReviewFiles {
		if !packetName(file.Ref) || strings.TrimSpace(file.Name) == "" || len(file.Name) > 256 || !validSHA256(file.SHA256) || seen[file.Ref] {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		seen[file.Ref] = true
		var source ReviewSource
		if file.MediaType != "" {
			p, err := authn.RequireIndependentHuman(ctx)
			if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || p.OwnerSubject() != scope.OwnerSubject || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
				return SealedPacket{}, ErrDecisionFilesUnavailable
			}
			directHuman = &p
			source = ReviewSource{Content: file.Content, MediaType: file.MediaType, Version: "direct"}
		} else {
			if len(file.Content) != 0 {
				return SealedPacket{}, ErrDecisionFilesUnavailable
			}
			var err error
			source, err = r.Source.ReadReviewFile(ctx, scope, file.Ref)
			if err != nil || strings.TrimSpace(source.Version) == "" || len(source.Version) > 512 {
				return SealedPacket{}, ErrDecisionFilesUnavailable
			}
		}
		size := int64(len(source.Content))
		total += size
		if size > maxHubBlobBytes || total > maxHubBlobBytes {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		if _, _, err := mime.ParseMediaType(source.MediaType); err != nil {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		digest := sha256.Sum256(source.Content)
		if hex.EncodeToString(digest[:]) != file.SHA256 {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		if err := r.Uploader.UploadBlob(ctx, file.SHA256, size, source.MediaType, bytes.NewReader(source.Content)); err != nil {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		if file.MediaType == "" {
			versions = append(versions, refVersion{file.Ref, source.Version})
		}
		packet = append(packet, &conversations.AskAttachment{Name: file.Ref, Label: file.Name, Kind: conversations.AskAttachment_KIND_FILE, Role: conversations.AskAttachment_ROLE_EVIDENCE, Sha256: file.SHA256, SizeBytes: size, MediaType: source.MediaType})
	}
	for i, expected := range snapshot.Attachments {
		ref, sourceRef := review.OutgoingRefs[i], review.OutgoingSourceRefs[i]
		if !packetName(ref) || seen[ref] {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		seen[ref] = true
		item, content, err := r.DraftAttachments.Read(ctx, drafts.Scope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, sourceRef)
		if err != nil || !matchesDraftAttachment(item, content, sourceRef, expected) {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		total += int64(len(content))
		if total > maxHubBlobBytes {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		if err = r.Uploader.UploadBlob(ctx, expected.SHA256, expected.SizeBytes, expected.MediaType, bytes.NewReader(content)); err != nil {
			return SealedPacket{}, ErrDecisionFilesUnavailable
		}
		packet = append(packet, &conversations.AskAttachment{Name: ref, Label: expected.Filename, Kind: conversations.AskAttachment_KIND_FILE, Role: conversations.AskAttachment_ROLE_EVIDENCE, Sha256: expected.SHA256, SizeBytes: expected.SizeBytes, MediaType: expected.MediaType})
	}
	return SealedPacket{Attachments: packet, Recheck: func(ctx context.Context) error {
		if directHuman != nil {
			p, err := authn.RequireIndependentHuman(ctx)
			if err != nil || !p.IsVerified() || p.Kind != directHuman.Kind || p.Source != directHuman.Source || p.Issuer != directHuman.Issuer || p.Subject != directHuman.Subject || p.OwnerSubject() != scope.OwnerSubject || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
				return ErrDecisionFilesUnavailable
			}
		}
		for _, v := range versions {
			if err := r.Source.RecheckReviewFile(ctx, scope, v.ref, v.version); err != nil {
				return ErrDecisionFilesUnavailable
			}
		}
		for i, expected := range snapshot.Attachments {
			ref := review.OutgoingSourceRefs[i]
			item, content, err := r.DraftAttachments.Read(ctx, drafts.Scope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, ref)
			if err != nil || !matchesDraftAttachment(item, content, ref, expected) {
				return ErrDecisionFilesUnavailable
			}
		}
		return nil
	}}, nil
}

func matchesDraftAttachment(item drafts.Attachment, content []byte, ref string, expected Attachment) bool {
	sum := sha256.Sum256(content)
	return item.Ref == ref && item.Filename == expected.Filename && item.MediaType == expected.MediaType && item.SHA256 == expected.SHA256 && item.SizeBytes == expected.SizeBytes && int64(len(content)) == expected.SizeBytes && hex.EncodeToString(sum[:]) == expected.SHA256
}
