// Package carrier is how an app sends a folder to a joined computer, brings
// one back, keeps a copy for some days and restores it.
//
// Bridge moves files between computers and Data Backup Manager keeps copies.
// Every call that starts something takes a key and answers at once. Calling
// again with that key reads the same work and never starts it twice, so a
// caller that crashed just asks again.
package carrier

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/nodereach"
	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
)

const (
	Sending   = artifactsv1.FolderState_FOLDER_STATE_SENDING
	Sent      = artifactsv1.FolderState_FOLDER_STATE_SENT
	Returning = artifactsv1.FolderState_FOLDER_STATE_RETURNING
	Home      = artifactsv1.FolderState_FOLDER_STATE_HOME
	Waiting   = artifactsv1.FolderState_FOLDER_STATE_WAITING
	Failed    = artifactsv1.FolderState_FOLDER_STATE_FAILED

	// Everything names all of a computer's files folder, for a return.
	Everything = "."

	backups = "data-backup-manager"
)

// Error is another app not doing what was asked. Its text is a plain sentence
// for a person. The cause is for a log.
type Error struct {
	Says  string
	Cause error
}

func (e *Error) Error() string { return e.Says }
func (e *Error) Unwrap() error { return e.Cause }

// backupsSay repeats only an answer that is about the request. Anything else
// is a program's own words.
func backupsSay(err error) string {
	var said *connect.Error
	if !errors.As(err, &said) || !connect.IsWireError(err) {
		return "Data Backup Manager does not answer"
	}
	switch said.Code() {
	case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition:
		return "Data Backup Manager refused: " + said.Message()
	}
	return "Data Backup Manager could not do it just now"
}

// ErrDifferent means a folder is not the one that was carried.
var ErrDifferent = errors.New("the folder is not the one that was carried")

// Carrier is safe for concurrent use.
type Carrier struct {
	// Bridge signs in as its owner. It is required for everything but copies.
	Bridge *nodereach.Client
	// Backups finds Data Backup Manager. Nil looks it up on this computer.
	Backups func(context.Context) (string, error)
	HTTP    *http.Client
}

// Send starts sending a folder on this computer to a name in the other one's
// files folder.
func (c *Carrier) Send(ctx context.Context, key, nodeID, here, there string, ifThere folders.IfThere) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.SendFolder(ctx, &artifactsv1.SendFolderRequest{IdempotencyKey: key, NodeId: nodeID, HerePath: here, TherePath: there, IfThere: string(ifThere)})
}

// Return is a folder that has to come back.
type Return struct {
	Key, NodeID, There, Here string
	IfThere                  folders.IfThere
	// LeaveAt prepares the return instead of starting it: the other computer
	// knows it from then on and lets the files leave at that time by itself,
	// also when this computer is off. Then they wait on Standby, a joined
	// computer, if there is one. StartReturn makes them leave earlier.
	LeaveAt     time.Time
	Standby     string
	ExpectBytes int64
	// LeaveOutHome is for Everything: folders a Send made, that a Return has
	// brought home since and that nobody changed after that, stay out of it.
	LeaveOutHome bool
}

func (c *Carrier) Return(ctx context.Context, r Return) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.ReturnFolder(ctx, &artifactsv1.ReturnFolderRequest{
		IdempotencyKey: r.Key, NodeId: r.NodeID, TherePath: r.There, HerePath: r.Here, IfThere: string(r.IfThere),
		LeaveAt: folderTime(r.LeaveAt), StandbyNodeId: r.Standby, ExpectBytes: r.ExpectBytes, LeaveOutHome: r.LeaveOutHome,
	})
}

func (c *Carrier) StartReturn(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.StartFolderReturn(ctx, id)
}

// ChangeReturn changes when a prepared return leaves, and where it may wait.
// It does nothing to one that has left.
func (c *Carrier) ChangeReturn(ctx context.Context, id string, leaveAt time.Time, standby string, expectBytes int64) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.ChangeFolderReturn(ctx, &artifactsv1.ChangeFolderReturnRequest{Id: id, LeaveAt: folderTime(leaveAt), StandbyNodeId: standby, ExpectBytes: expectBytes})
}

// Status reads one send or return.
func (c *Carrier) Status(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.FolderTransfer(ctx, id)
}

// Cancel stops a transfer. Files that arrived stay.
func (c *Carrier) Cancel(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.CancelFolder(ctx, id)
}

// RemoveSent takes the folder a finished Send made away from the other
// computer. Asked once is enough: Bridge goes on until it is gone, or until
// that computer says that it is not that folder any more.
func (c *Carrier) RemoveSent(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return c.Bridge.RemoveSentFolder(ctx, id)
}

// Places says, before anything is rented or started, whether files of this
// size could come to here, or wait on the standby computer.
func (c *Carrier) Places(ctx context.Context, bytes int64, here, standby string) ([]*artifactsv1.FolderPlace, error) {
	return c.Bridge.FolderPlaces(ctx, &artifactsv1.CheckFolderPlacesRequest{Bytes: bytes, HerePath: here, StandbyNodeId: standby})
}

// Verify reads every file of a folder on this computer and says whether it
// still holds what a transfer or a copy with this digest carried. Sent,
// home and kept already mean that the files were read back once.
func (c *Carrier) Verify(ctx context.Context, folder, digest string) error {
	work, err := os.MkdirTemp("", "vrooli-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	d, _, err := folders.Scan(ctx, folder, work)
	if err != nil {
		return err
	}
	if digest == "" || d.Contents != digest {
		return ErrDifferent
	}
	return nil
}

// Keep copies a folder on this computer to a backup destination for some
// days, 30 when zero. Only the state kept means it was read back.
func (c *Carrier) Keep(ctx context.Context, key, folder, name string, days int) (*keptv1.KeptCopy, error) {
	return copyOf(kept(ctx, c, &keptv1.KeepFolderRequest{IdempotencyKey: key, Folder: folder, Name: name, Days: int32(days)}, keptconnect.KeptServiceClient.KeepFolder))
}

func (c *Carrier) KeptCopy(ctx context.Context, id string) (*keptv1.KeptCopy, error) {
	return copyOf(kept(ctx, c, &keptv1.KeptCopyRequest{Id: id}, keptconnect.KeptServiceClient.GetKeptCopy))
}

// KeptRoom says whether a folder of this size could be kept now.
func (c *Carrier) KeptRoom(ctx context.Context, bytes int64) (*keptv1.CheckKeptRoomResponse, error) {
	return kept(ctx, c, &keptv1.CheckKeptRoomRequest{Bytes: bytes}, keptconnect.KeptServiceClient.CheckKeptRoom)
}

// Restore puts a kept copy into an empty or new folder on this computer. To
// bring it to another one, Send that folder on.
func (c *Carrier) Restore(ctx context.Context, key, copyID, to string) (*keptv1.KeptRestore, error) {
	return restoreOf(kept(ctx, c, &keptv1.RestoreKeptCopyRequest{IdempotencyKey: key, Id: copyID, To: to}, keptconnect.KeptServiceClient.RestoreKeptCopy))
}

func (c *Carrier) KeptRestore(ctx context.Context, id string) (*keptv1.KeptRestore, error) {
	return restoreOf(kept(ctx, c, &keptv1.KeptRestoreRequest{Id: id}, keptconnect.KeptServiceClient.GetKeptRestore))
}

// LetGo deletes a kept copy before its day.
func (c *Carrier) LetGo(ctx context.Context, id string) (*keptv1.KeptCopy, error) {
	return copyOf(kept(ctx, c, &keptv1.KeptCopyRequest{Id: id}, keptconnect.KeptServiceClient.LetGoKeptCopy))
}

func copyOf(reply *keptv1.KeptCopyResponse, err error) (*keptv1.KeptCopy, error) {
	if err == nil && reply.GetCopy().GetId() == "" {
		err = errors.New("Data Backup Manager returned no copy")
	}
	return reply.GetCopy(), err
}

func restoreOf(reply *keptv1.KeptRestoreResponse, err error) (*keptv1.KeptRestore, error) {
	if err == nil && reply.GetRestore().GetId() == "" {
		err = errors.New("Data Backup Manager returned no restore")
	}
	return reply.GetRestore(), err
}

func kept[In, Out any](ctx context.Context, c *Carrier, in *In,
	call func(keptconnect.KeptServiceClient, context.Context, *connect.Request[In]) (*connect.Response[Out], error),
) (*Out, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	find := c.Backups
	if find == nil {
		find = func(ctx context.Context) (string, error) { return discovery.ResolveScenarioURLDefault(ctx, backups) }
	}
	base, err := find(ctx)
	if err != nil {
		return nil, &Error{Says: "Data Backup Manager is not running", Cause: err}
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	reply, err := call(keptconnect.NewKeptServiceClient(client, strings.TrimRight(base, "/")), ctx, connect.NewRequest(in))
	if err != nil {
		return nil, &Error{Says: backupsSay(err), Cause: err}
	}
	return reply.Msg, nil
}
