package pairing

import (
	"context"
	"crypto/ed25519"
)

// Repository is the persistence seam the pairing service depends on. Production
// wires the sqlite implementation. Enrollment authority claim, durable saga,
// and encryption-key methods are part of the same contract: an enrollment
// cannot claim a code/request without its saga, and a node identity cannot be
// enrolled without its credentials.
type Repository interface {
	// CreateCode persists a new (hashed) pairing code. The implementation
	// populates ID/CreatedAt.
	CreateCode(ctx context.Context, c PairingCode) (PairingCode, error)

	// GetCodeByHash returns the code with the given hash, or ErrCodeNotFound.
	GetCodeByHash(ctx context.Context, codeHash string) (PairingCode, error)

	// BurnCode marks the code redeemed by nodeID at the current time. It is the
	// single-use guard: it MUST atomically fail (ErrCodeUsed) if the code was
	// already burned, so two concurrent redeems cannot both succeed.
	BurnCode(ctx context.Context, id, nodeID string) error

	// StoreCredential persists (or replaces) a node's Ed25519 public key.
	StoreCredential(ctx context.Context, c Credential) error

	// RecoverCredential completes an interrupted first insert. A restart may
	// never replace an existing key or reactivate a revoked credential.
	RecoverCredential(ctx context.Context, c Credential) error

	// ActiveNodeByPublicKey returns the existing node identity for an active
	// credential. It lets a re-run of Bridge-owned onboarding converge an
	// interrupted local install without registering a duplicate node.
	ActiveNodeByPublicKey(ctx context.Context, publicKey string) (nodeID string, ok bool, err error)

	// RevokeCredential severs a node's credential (idempotent). A no-op when no
	// credential exists.
	RevokeCredential(ctx context.Context, nodeID string) error

	// ActivePublicKey returns the node's public key iff it has a non-revoked
	// credential. This satisfies nodeauth.CredentialStore.
	ActivePublicKey(ctx context.Context, nodeID string) (ed25519.PublicKey, bool, error)

	// CreateRequest persists a pending pairing request.
	CreateRequest(ctx context.Context, r PairingRequest) (PairingRequest, error)

	// GetRequest returns the request by id, or ErrRequestNotFound.
	GetRequest(ctx context.Context, id string) (PairingRequest, error)

	// DecideRequest records an approve/reject decision (and the minted node id
	// on approval). It MUST fail (ErrRequestDecided) if already decided or
	// claimed by an in-progress approval.
	DecideRequest(ctx context.Context, id string, status RequestStatus, nodeID string) error

	// ListRequests returns pending requests (newest-first); includeDecided adds
	// approved/rejected ones.
	ListRequests(ctx context.Context, includeDecided bool) ([]PairingRequest, error)

	// ClaimCode/ClaimRequest atomically reserve the owner-issued authority for
	// one enrollment before any node or credential is created. A second claim
	// fails closed, while a retry finds the durable EnrollmentSaga and resumes.
	ClaimCode(context.Context, string) error
	ClaimRequest(context.Context, string) error

	// EnrollmentSaga persistence for replay-safe, correlation-keyed enrollment.
	PrepareEnrollmentSaga(context.Context, EnrollmentSaga) (EnrollmentSaga, error)
	GetEnrollmentSaga(context.Context, string) (EnrollmentSaga, error)
	UpdateEnrollmentSaga(context.Context, EnrollmentSaga) error
	ListIncompleteEnrollmentSagas(context.Context) ([]EnrollmentSaga, error)
	FinalizeClaimedCode(context.Context, string, string) error
	FinalizeClaimedRequest(context.Context, string, string) error

	// StoreEncryptionPublicKey stores the independently generated X25519 key.
	StoreEncryptionPublicKey(context.Context, EncryptionKey) error
	ActiveEncryptionPublicKey(context.Context, string) ([]byte, bool, error)
	RevokeEncryptionKey(context.Context, string) error
}
