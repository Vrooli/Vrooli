package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	core "asset-studio/internal/studio"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/provenance"
	studio "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
)

var versionPattern = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,256}$`)

func opaqueVersion(v string) bool { return v == "" || versionPattern.MatchString(v) }

// verifiedAsset is called under the aggregate lock. Only the bytes actually
// served by BlobStore can establish the content pin. A legacy URL or an
// unverified legacy release must go through selection and release again.
func (h *connectHandler) verifiedAsset(ctx context.Context, id string, released bool) (*studio.AssetReference, error) {
	a := h.studio.Assets[id]
	if a == nil || a.Status == core.Discarded {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("asset is unavailable"))
	}
	if released && (a.Status != core.Released || a.ReleaseVersion == "" || a.RightsRef == "" || a.ContentSHA256 == "" || a.ByteLength <= 0) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("asset has no current release with verified bytes and rights"))
	}
	if h.blobs == nil || a.BlobKey == "" {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("asset bytes unavailable"))
	}
	r, _, err := h.blobs.Get(ctx, a.BlobKey)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("asset bytes unavailable"))
	}
	defer r.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, r)
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	if err != nil || n == 0 || (a.ContentSHA256 != "" && (digest != a.ContentSHA256 || n != a.ByteLength)) {
		return nil, connect.NewError(connect.CodeDataLoss, fmt.Errorf("asset bytes do not match the stored digest and length"))
	}
	ref := toProtoAsset(a)
	ref.ContentSha256, ref.ByteLength = digest, n
	// Generation prompts and conditioning details belong to the producer.
	if ref.AiGenerated {
		ref.Disclosure = "AI-generated media"
	}
	return ref, nil
}

func (h *connectHandler) GetAssetCandidate(ctx context.Context, req *connect.Request[studio.GetAssetCandidateRequest]) (*connect.Response[studio.GetAssetCandidateResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a, err := h.verifiedAsset(ctx, req.Msg.AssetId, false)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&studio.GetAssetCandidateResponse{Asset: a}), nil
}

func (h *connectHandler) GetReleasedAssetReference(ctx context.Context, req *connect.Request[studio.GetReleasedAssetReferenceRequest]) (*connect.Response[studio.GetReleasedAssetReferenceResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a, err := h.verifiedAsset(ctx, req.Msg.AssetId, true)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&studio.GetReleasedAssetReferenceResponse{Asset: a}), nil
}

func (h *connectHandler) ReleaseAsset(ctx context.Context, req *connect.Request[studio.ReleaseAssetRequest]) (*connect.Response[studio.ReleaseAssetResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if provenance.FromContext(ctx).IsAgent() {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("asset release requires the operator"))
	}
	msg := req.Msg
	if msg.RightsRef == "" || !opaqueVersion(msg.RightsRef) || msg.ExpectedContentSha256 == "" {
		return nil, invalid(fmt.Errorf("asset release requires the reviewed digest and the rights evidence reference"))
	}
	ref, err := h.verifiedAsset(ctx, msg.AssetId, false)
	if err != nil {
		return nil, err
	}
	if ref.ContentSha256 != msg.ExpectedContentSha256 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("asset changed since inspection"))
	}
	a := h.studio.Assets[msg.AssetId]
	before := *a
	identities := make(map[string]core.Identity)
	for _, id := range a.IdentityVersionIDs {
		identities[id] = h.studio.Identities[id]
	}
	if err := h.studio.Release(a.ID); err != nil {
		return nil, invalid(err)
	}
	a.ContentSHA256, a.ByteLength = ref.ContentSha256, ref.ByteLength
	a.ReleaseVersion, a.RightsRef = uuid.NewString(), msg.RightsRef
	if err := h.persist(ctx); err != nil {
		*a = before
		for id, identity := range identities {
			h.studio.Identities[id] = identity
		}
		return nil, err
	}
	ref.Status, ref.ReleaseVersion, ref.RightsRef = string(a.Status), a.ReleaseVersion, a.RightsRef
	return connect.NewResponse(&studio.ReleaseAssetResponse{Asset: ref}), nil
}

func (h *connectHandler) WithdrawRelease(ctx context.Context, req *connect.Request[studio.WithdrawReleaseRequest]) (*connect.Response[studio.WithdrawReleaseResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if provenance.FromContext(ctx).IsAgent() {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("asset withdrawal requires the operator"))
	}
	msg := req.Msg
	a := h.studio.Assets[msg.AssetId]
	if a == nil || a.Status != core.Released || a.ReleaseVersion != msg.ReleaseVersion || strings.TrimSpace(msg.Reason) == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("withdrawal requires the current release and a reason"))
	}
	before := *a
	a.Withdrawals = append(a.Withdrawals, core.ReleaseWithdrawal{Version: a.ReleaseVersion, RightsRef: a.RightsRef, Reason: msg.Reason, At: time.Now().UTC()})
	a.ReleaseVersion, a.RightsRef, a.Status = "", "", core.InReview
	if err := h.persist(ctx); err != nil {
		*a = before
		return nil, err
	}
	return connect.NewResponse(&studio.WithdrawReleaseResponse{Asset: toProtoAsset(a)}), nil
}
