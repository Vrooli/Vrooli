// Package artifacts is the domain-scoped home for non-git artifact distribution
// (OT-P1-003): shipping a built desktop installer or a large test fixture to a
// fleet node. Bridge does not own byte storage: it delegates delivery through
// the DirectedDelivery seam, which may transiently stream a source into
// device-sync-hub, and records a durable Distribution that tracks the
// delivery's reference + status. The artifact bytes never enter Bridge's
// SQLite store (DATA.md); only the reference + metadata do.
//
// Every outside-world dependency is a narrow seam declared HERE (seams.go) over
// proto-free DTOs, so the domain imports no sibling domain and no proto: the
// handler module is the single translation point to the registry (revocation)
// and the device-sync-hub directed-delivery client.
package artifacts

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DeliveryStatus is a distribution's lifecycle state.
type DeliveryStatus int

const (
	// StatusUnspecified is the zero value; a persisted distribution never holds it.
	StatusUnspecified DeliveryStatus = 0
	// StatusPending — the directed delivery was accepted by device-sync-hub and
	// is in flight; the node has not yet confirmed receipt.
	StatusPending DeliveryStatus = 1
	// StatusDelivered — terminal: device-sync-hub reports the artifact reached
	// the node and is available to the job at destination_path.
	StatusDelivered DeliveryStatus = 2
	// StatusFailed — terminal: the directed delivery failed.
	StatusFailed DeliveryStatus = 3
)

// String renders the status as a short lowercase label.
func (s DeliveryStatus) String() string {
	switch s {
	case StatusPending:
		return "pending"
	case StatusDelivered:
		return "delivered"
	case StatusFailed:
		return "failed"
	default:
		return "unspecified"
	}
}

// Distribution is the durable, server-owned record of one artifact delivery. It
// holds only the reference + metadata — never the bytes.
type Distribution struct {
	ID              string
	NodeID          string
	Name            string
	SourceRef       string
	DestinationPath string
	Status          DeliveryStatus
	DeliveryRef     string
	Detail          string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// MaxProducedArtifactBytes bounds node-produced evidence retained by bridge.
// Large input/distribution artifacts continue to use device-sync-hub; this
// bounded path exists for small, directly reviewable evidence such as PNGs.
const MaxProducedArtifactBytes int64 = 32 << 20

// ProducedArtifact is one bounded file emitted by a dispatched run.
type ProducedArtifact struct {
	RunID       string
	Name        string
	MediaType   string
	Data        []byte
	SizeBytes   int64
	ArtifactRef string
	CreatedAt   time.Time
}

// RunTarget is the node ownership projection needed by the produced-artifact
// write path. The artifacts domain does not import the runs domain.
type RunTarget struct {
	ID     string
	NodeID string
	// A nil limit preserves the existing owner path. A non-nil limit
	// permits only the exact live case output it describes.
	Limit *RunOutputLimit
}

type RunOutputLimit struct {
	Name, MediaType string
	MaxBytes        int64
	Until           time.Time
}

// TargetNode is the minimal node shape distribution needs: its id and whether it
// is revoked.
type TargetNode struct {
	ID                   string
	EnrollmentGeneration int64
	Revoked              bool
}

// DistributeInput is what Service.Distribute accepts.
type DistributeInput struct {
	Actor           string
	NodeID          string
	Name            string
	SourceRef       string
	DestinationPath string
	DryRun          bool
}

// Decision is the result of a Distribute.
type Decision struct {
	DistributionID string
	DryRun         bool
	Status         DeliveryStatus
	DeliveryRef    string
}

// DeliveryReceipt is the authenticated target-node result for a directed
// placement instruction. It carries placement metadata only; artifact bytes
// remain on device-sync-hub and the target node.
type DeliveryReceipt struct {
	DistributionID  string
	NodeID          string
	ItemID          string
	DestinationPath string
	Accepted        bool
	Reason          string
	SHA256          string
	SizeBytes       int64
}

// ListFilter narrows ListDistributions.
type ListFilter struct {
	NodeID string
	Limit  int
}

// ProducedArtifactRepository persists bounded run evidence.
type ProducedArtifactRepository interface {
	Put(ctx context.Context, artifact ProducedArtifact) (ProducedArtifact, error)
	Get(ctx context.Context, runID, name string) (ProducedArtifact, error)
}

// ---- Typed error sentinels (translated to Connect codes at the handler) ----

// ErrInvalidDistribution — a structural validation failure (empty required field).
type ErrInvalidDistribution struct {
	Field  string
	Reason string
}

func (e ErrInvalidDistribution) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

// ErrDistributionNotFound — no distribution matches the id.
type ErrDistributionNotFound struct{ ID string }

func (e ErrDistributionNotFound) Error() string {
	return fmt.Sprintf("distribution %q not found", e.ID)
}

// ErrNodeNotFound — the target node id is unknown.
type ErrNodeNotFound struct{ ID string }

func (e ErrNodeNotFound) Error() string { return fmt.Sprintf("node %q not found", e.ID) }

// ErrNodeRevoked — the target node has been revoked; nothing can be delivered.
type ErrNodeRevoked struct{ ID string }

func (e ErrNodeRevoked) Error() string { return fmt.Sprintf("node %q is revoked", e.ID) }

// ErrDeliveryFailed — device-sync-hub could not accept the directed delivery.
type ErrDeliveryFailed struct{ NodeID string }

func (e ErrDeliveryFailed) Error() string {
	return fmt.Sprintf("directed delivery to node %q failed", e.NodeID)
}

// ErrReceiptMismatch rejects a receipt that does not refer to the item Bridge
// queued for the distribution.
type ErrReceiptMismatch struct{ DistributionID string }

func (e ErrReceiptMismatch) Error() string {
	return fmt.Sprintf("artifact receipt does not match distribution %q", e.DistributionID)
}

// ErrReceiptNodeMismatch rejects a receipt from a different registered node.
type ErrReceiptNodeMismatch struct{ DistributionID string }

func (e ErrReceiptNodeMismatch) Error() string {
	return fmt.Sprintf("artifact receipt node does not match distribution %q", e.DistributionID)
}

// ErrInvalidProducedArtifact is a node-upload validation failure.
type ErrInvalidProducedArtifact struct {
	Field  string
	Reason string
}

func (e ErrInvalidProducedArtifact) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

// ErrArtifactNodeMismatch prevents a node from uploading evidence for another
// node's run.
type ErrArtifactNodeMismatch struct{ RunID string }

func (e ErrArtifactNodeMismatch) Error() string {
	return fmt.Sprintf("node does not own run %q", e.RunID)
}

// ErrProducedArtifactNotFound indicates the run has not uploaded this output.
type ErrProducedArtifactNotFound struct {
	RunID string
	Name  string
}

func (e ErrProducedArtifactNotFound) Error() string {
	return fmt.Sprintf("produced artifact %q for run %q not found", e.Name, e.RunID)
}

func trim(s string) string { return strings.TrimSpace(s) }
