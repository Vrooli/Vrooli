package artifacts

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/scopecatalog"
)

// FolderState is what a person or another app is told about a transfer.
type FolderState string

const (
	FolderSending   FolderState = "sending"
	FolderSent      FolderState = "sent"
	FolderReturning FolderState = "returning"
	FolderHome      FolderState = "home"
	FolderWaiting   FolderState = "waiting"
	FolderFailed    FolderState = "failed"
)

func (s FolderState) Settled() bool {
	return s == FolderSent || s == FolderHome || s == FolderFailed
}

type FolderDirection string

const (
	FolderSend   FolderDirection = "send"
	FolderReturn FolderDirection = "return"
)

// Reasons that only the control plane gives. The others come from
// api-core/folders.
const (
	// ReasonPrepared: the node knows the folder has to leave later.
	ReasonPrepared folders.Reason = "prepared"
	// ReasonHeld: another computer keeps the files until they are fetched.
	ReasonHeld folders.Reason = "held"
	// ReasonLost: the node is gone and nobody has the files.
	ReasonLost folders.Reason = "lost"

	reasonPreparing   folders.Reason = "preparing"
	reasonCannotReach folders.Reason = "cannot_reach"
	reasonNoneChosen  folders.Reason = "none_chosen"
)

// FolderTransfer is one folder on its way. Exported JSON fields are stored.
type FolderTransfer struct {
	ID        string          `json:"-"`
	Key       string          `json:"-"`
	NodeID    string          `json:"-"`
	Direction FolderDirection `json:"-"`
	State     FolderState     `json:"-"`
	StandbyID string          `json:"-"`
	CreatedAt time.Time       `json:"-"`
	UpdatedAt time.Time       `json:"-"`

	Reason  folders.Reason  `json:"reason,omitempty"`
	Detail  string          `json:"reason_detail,omitempty"`
	Here    string          `json:"here"`
	There   string          `json:"there"`
	IfThere folders.IfThere `json:"if_there"`
	// Arrived is the path it really has at its destination.
	Arrived     string               `json:"arrived,omitempty"`
	Description *folders.Description `json:"description,omitempty"`
	LeftOut     folders.LeftOutList  `json:"left_out"`
	Done        int64                `json:"done,omitempty"`
	FinishedAt  time.Time            `json:"finished_at,omitzero"`
	// Rescans counts how often the folder changed while it was being sent.
	Rescans int `json:"rescans,omitempty"`

	// NodeKey proves whose files another computer holds. The node itself may
	// be deleted before they get home, so its key is kept here.
	NodeKey     []byte    `json:"node_key,omitempty"`
	LeaveAt     time.Time `json:"leave_at,omitzero"`
	ExpectBytes int64     `json:"expect_bytes,omitempty"`
	// Size is what the folder that has to leave was last measured at.
	Size       int64     `json:"size,omitempty"`
	MeasuredAt time.Time `json:"measured_at,omitzero"`
	Asked      bool      `json:"asked,omitempty"`
	// LeaveOutHome lets the node leave out what it has sent home before.
	LeaveOutHome bool `json:"leave_out_home,omitempty"`
	// Settings rises whenever either side has to learn something new.
	Settings int64 `json:"settings,omitempty"`
	// NodeSide and StandbySide are the last standings of the two computers.
	NodeSide    *Standing `json:"node_side,omitempty"`
	StandbySide *Standing `json:"standby_side,omitempty"`
	// HeldBy is the node that has read the files back and keeps them.
	HeldBy string `json:"held_by,omitempty"`
	// Forget lists nodes that still keep something of a settled transfer.
	Forget []string `json:"forget,omitempty"`
	// RemoveAskedAt is when the folder it made on the node was no longer
	// wanted, RemovedAt when it was gone. StaysBecause is why it is not.
	RemoveAskedAt time.Time      `json:"remove_asked_at,omitzero"`
	RemovedAt     time.Time      `json:"removed_at,omitzero"`
	StaysBecause  folders.Reason `json:"stays_because,omitempty"`
}

// Standing is what one computer last said about an order for later.
type Standing struct {
	At        time.Time     `json:"at"`
	Settings  int64         `json:"settings"`
	Addresses []string      `json:"addresses,omitempty"`
	Reaches   bool          `json:"reaches,omitempty"`
	Room      *folders.Room `json:"room,omitempty"`
	// Refused is why the computer takes no files. Settings is then zero unless
	// it had agreed to an order before.
	Refused folders.Reason `json:"refused,omitempty"`
	Detail  string         `json:"detail,omitempty"`
}

func (t FolderTransfer) open() bool { return !t.State.Settled() || len(t.Forget) > 0 || t.removing() }

// removing means that the node still has to take the folder away. It is asked
// again when it could not, for example because a program had a file open.
func (t FolderTransfer) removing() bool {
	return !t.RemoveAskedAt.IsZero() && t.RemovedAt.IsZero() && (t.StaysBecause == "" || t.StaysBecause == folders.ReasonCannotWrite)
}

func (t *FolderTransfer) set(state FolderState, reason folders.Reason, detail string) {
	t.State, t.Reason, t.Detail = state, reason, detail
}

// refuseStandby keeps why the other computer takes no files. The computer that
// has them gets new settings, so that it no longer counts on it.
func (t *FolderTransfer) refuseStandby(reason folders.Reason, detail string) {
	side := Standing{}
	if t.StandbySide != nil {
		side = *t.StandbySide
	}
	if side.Refused == "" {
		t.Settings++
	}
	side.Refused, side.Detail, side.Addresses, side.Reaches = reason, detail, nil, false
	t.StandbySide = &side
}

// settle ends the transfer and names everyone who has to clean up.
func (t *FolderTransfer) settle(state FolderState, reason folders.Reason, detail string, at time.Time) {
	t.set(state, reason, detail)
	t.FinishedAt = at
	t.Asked = false
	for _, node := range []string{t.NodeID, t.StandbyID, t.HeldBy} {
		t.mustForget(node)
	}
	t.HeldBy = ""
}

func (t *FolderTransfer) mustForget(node string) {
	if node != "" && !slices.Contains(t.Forget, node) {
		t.Forget = append(t.Forget, node)
	}
}

// FolderNode is what the transfer needs to know about a computer.
type FolderNode struct {
	ID, Name  string
	Scopes    []string
	Revoked   bool
	RevokedAt time.Time
	Online    bool
	FreeBytes int64
	PublicKey ed25519.PublicKey
	// ReadingsOnly is what the agent says of itself.
	ReadingsOnly bool
	// OwnLimit is the limit a person set at that computer, or empty.
	OwnLimit string
}

// takesFiles is false where a person allowed readings only.
func (n FolderNode) takesFiles() bool {
	return !n.ReadingsOnly && scopecatalog.Resolve(n.Scopes, scopeFiles)
}

type FolderNodes interface {
	// FolderNode returns ErrNodeNotFound for one that is not joined.
	FolderNode(ctx context.Context, id string) (FolderNode, error)
}

type FolderAction int

const (
	FolderTake FolderAction = iota + 1
	FolderGive
	FolderGiveLater
	FolderHold
	FolderForget
	FolderRemove
)

// FolderOrder is one signed command to a node.
type FolderOrder struct {
	Action      FolderAction
	TransferID  string
	Path        string
	IfThere     folders.IfThere
	Description *folders.Description
	Settings    int64
	LeaveAt     time.Time
	ExpectBytes int64
	Peer        *FolderPeer
	// LeaveOutHome is for giving everything in the files folder.
	LeaveOutHome bool
}

type FolderPeer struct {
	NodeID    string
	PublicKey []byte
	Addresses []string
}

// FolderCommander sends orders. An order that reaches nobody is not an error:
// it is repeated.
type FolderCommander interface {
	Command(ctx context.Context, nodeID string, order FolderOrder) error
}

type FolderRepository interface {
	// Create stores a new transfer, or returns the one its key already made.
	Create(ctx context.Context, t FolderTransfer) (stored FolderTransfer, created bool, err error)
	// Get and ByKey return ErrFolderTransferNotFound for one that is not there.
	Get(ctx context.Context, id string) (FolderTransfer, error)
	ByKey(ctx context.Context, key string) (FolderTransfer, error)
	Save(ctx context.Context, t FolderTransfer) error
	List(ctx context.Context, filter FolderFilter) ([]FolderTransfer, error)
}

type FolderFilter struct {
	NodeID string
	// Unfinished keeps those not yet sent, home or failed. Open also keeps
	// settled ones some node has not cleaned up after.
	Unfinished, Open bool
	Limit            int
}

var (
	ErrFolderTransferNotFound = errors.New("there is no such folder transfer")
	ErrFolderKeyReused        = errors.New("this key was already used for another folder")
)

// ErrInvalidFolder is a request that can never work as it is.
type ErrInvalidFolder struct{ Field, Why string }

func (e ErrInvalidFolder) Error() string { return e.Field + ": " + e.Why }

// ErrFolderNotAllowed names the missing grant.
type ErrFolderNotAllowed struct{ Node, Why string }

func (e ErrFolderNotAllowed) Error() string { return e.Node + ": " + e.Why }
