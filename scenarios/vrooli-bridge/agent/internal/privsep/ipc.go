package privsep

// This file is the narrow local boundary between the ordinary node agent and
// the privileged provisioning service. The runner can request only the typed
// ProvisionCommand already authorized by Bridge; it cannot send an argv or a
// shell string. The helper owns the StepRunner and streams typed
// ProvisionEvents back over the same connection.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"

	nodestate "github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	cleanupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/cleanup"
	provisionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/provision"
	"github.com/vrooli/vrooli/packages/proto/privilegedops"
	"google.golang.org/protobuf/encoding/protojson"
)

const ipcProtocolVersion = 1

type ipcRequest struct {
	Version   int             `json:"version"`
	Operation string          `json:"operation"`
	Command   json.RawMessage `json:"command,omitempty"`
}

type ipcResponse struct {
	Version   int             `json:"version"`
	Event     json.RawMessage `json:"event,omitempty"`
	EventType string          `json:"event_type,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// SupportedOperations is the executable subset of the versioned privileged
// operation vocabulary. Keep this declaration next to the IPC admission
// check: a wire operation is not safe merely because it exists in a proto
// enum. New destructive operations must be implemented and tested here before
// they become executable.
var SupportedOperations = privilegedops.Accepted()

// ErrUnsupportedOperation is returned with the exact operation name so an
// operator can distinguish a stale agent from a malformed request.
type ErrUnsupportedOperation struct{ Operation string }

func (e ErrUnsupportedOperation) Error() string {
	return fmt.Sprintf("unsupported privileged operation %q", e.Operation)
}

// ValidateOperationName is the pure admission gate used by IPC and tests.
func ValidateOperationName(name string) error {
	if _, ok := SupportedOperations[name]; !ok {
		return ErrUnsupportedOperation{Operation: name}
	}
	return nil
}

// Serve starts the privileged helper on the platform-native local IPC
// endpoint and blocks until ctx is cancelled. Unix uses a socket; Windows uses
// a named pipe with an account ACL. The endpoint is removed only when it is the
// endpoint this process created; an existing non-socket path is never
// overwritten.
func Serve(ctx context.Context, socket, vrooliBin, workDir string, allowedClientUID int, stateDirs ...string) error {
	return ServeWithShutdown(ctx, socket, vrooliBin, workDir, allowedClientUID, nil, stateDirs...)
}

// ServeWithShutdown is the long-lived helper entrypoint. shutdown is invoked
// only after a successful frozen cleanup has emitted its terminal receipt, so
// a paired helper can remove its own service unit without orphaning the
// control-plane operation. A nil callback preserves the ordinary test/daemon
// behavior.
func ServeWithShutdown(ctx context.Context, socket, vrooliBin, workDir string, allowedClientUID int, shutdown func(), stateDirs ...string) error {
	return serveWithShutdown(ctx, socket, vrooliBin, workDir, allowedClientUID, "", shutdown, stateDirs...)
}

// ServeWithShutdownPrincipal is the Windows-aware variant of
// ServeWithShutdown. Unix callers continue to use the numeric peer UID; the
// Windows endpoint uses an account principal to construct the named-pipe ACL.
func ServeWithShutdownPrincipal(ctx context.Context, socket, vrooliBin, workDir string, allowedClientUID int, allowedClientPrincipal string, shutdown func(), stateDirs ...string) error {
	return serveWithShutdown(ctx, socket, vrooliBin, workDir, allowedClientUID, allowedClientPrincipal, shutdown, stateDirs...)
}

func serveWithShutdown(ctx context.Context, socket, vrooliBin, workDir string, allowedClientUID int, allowedClientPrincipal string, shutdown func(), stateDirs ...string) error {
	if !filepath.IsAbs(socket) {
		return fmt.Errorf("provision IPC socket must be absolute: %q", socket)
	}
	if err := prepareSocketPath(socket); err != nil {
		return err
	}
	listener, err := listenIPC(socket, allowedClientPrincipal)
	if err != nil {
		return fmt.Errorf("listen on provisioning IPC socket: %w", err)
	}
	defer func() {
		_ = listener.Close()
		_ = removeIPC(socket)
	}()

	var provisionMu sync.Mutex
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()
	for {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept provisioning IPC client: %w", acceptErr)
		}
		stateDir := ""
		if len(stateDirs) > 0 {
			stateDir = stateDirs[0]
		}
		go serveConn(ctx, conn, vrooliBin, workDir, allowedClientUID, stateDir, &provisionMu, shutdown)
	}
}

func prepareSocketPath(socket string) error {
	return prepareIPCPath(socket)
}

func serveConn(ctx context.Context, conn net.Conn, vrooliBin, workDir string, allowedClientUID int, stateDir string, provisionMu *sync.Mutex, shutdown func()) {
	defer conn.Close()
	if allowedClientUID >= 0 {
		uid, err := peerUID(conn)
		if err != nil || uid != allowedClientUID {
			_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "provisioning IPC caller is not the configured runner principal"})
			return
		}
	}
	dec := json.NewDecoder(bufio.NewReader(conn))
	var req ipcRequest
	if err := dec.Decode(&req); err != nil {
		_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "invalid provisioning IPC request"})
		return
	}
	if req.Version != ipcProtocolVersion || len(req.Command) == 0 {
		_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "unsupported privileged IPC request"})
		return
	}
	if err := ValidateOperationName(req.Operation); err != nil {
		_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: err.Error()})
		return
	}
	// Git checkout/setup mutates one working tree. Serialize calls even if a
	// buggy or malicious runner opens multiple IPC connections.
	provisionMu.Lock()
	defer provisionMu.Unlock()
	if req.Operation == "provision" {
		var command channelv1.ProvisionCommand
		if err := protojson.Unmarshal(req.Command, &command); err != nil {
			_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "invalid typed provision command"})
			return
		}
		reporter := &ipcReporter{conn: conn}
		// Steps run as the checkout owner, and a successful provision restarts
		// scenarios left running on the previous revision.
		helper := NewHelper(vrooliBin, workDir, reporter, WithClientUID(allowedClientUID), WithStaleScenarioRestart())
		if err := helper.Provision(ctx, &command); err != nil && ctx.Err() == nil {
			_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "provisioning event transport failed"})
		}
		return
	}
	var command channelv1.CleanupCommand
	if err := protojson.Unmarshal(req.Command, &command); err != nil {
		_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: "invalid typed cleanup command"})
		return
	}
	// Both Bridge services stay alive until their terminal cleanup receipt has
	// crossed the agent/control-plane channel. Removing either service first
	// would destroy that reporting path or kill this helper mid-apply.
	opts := []Option{WithDeferredServiceNames(nodestate.AgentServiceName, nodestate.ProvisionerServiceName)}
	if stateDir != "" {
		opts = append(opts, WithSealingSeedPath(nodestate.EncryptionKeyPath(stateDir)))
	}
	opts = append(opts, WithClientUID(allowedClientUID))
	helper := NewHelper(vrooliBin, workDir, nil, opts...)
	cleanupErr := helper.Cleanup(ctx, &command, func(event *cleanupv1.CleanupEvent) error {
		b, err := protojson.Marshal(event)
		if err != nil {
			return err
		}
		return writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, EventType: "cleanup", Event: b})
	})
	if cleanupErr != nil && ctx.Err() == nil {
		_ = writeIPC(conn, ipcResponse{Version: ipcProtocolVersion, Error: cleanupErr.Error()})
		return
	}
	if cleanupErr == nil && shutdown != nil && privilegedops.Name(command.GetOperation()) == privilegedops.ApplyFrozenPlan {
		shutdown()
	}
}

type ipcReporter struct{ conn net.Conn }

func (r *ipcReporter) Report(_ context.Context, event *provisionv1.ProvisionEvent) error {
	b, err := protojson.Marshal(event)
	if err != nil {
		return err
	}
	return writeIPC(r.conn, ipcResponse{Version: ipcProtocolVersion, Event: b})
}

// Run calls the privileged helper and forwards each typed event to report. A
// missing helper, a peer mismatch, a malformed response, or an EOF before the
// terminal event is an error; callers must turn it into a typed failed
// provisioning operation rather than silently dropping the operation.
func Run(ctx context.Context, socket string, expectedHelperUID int, command *channelv1.ProvisionCommand, report func(*provisionv1.ProvisionEvent) error) error {
	if !filepath.IsAbs(socket) {
		return fmt.Errorf("provision IPC socket must be absolute: %q", socket)
	}
	conn, err := dialIPC(ctx, socket)
	if err != nil {
		return fmt.Errorf("connect to provisioning helper: %w", err)
	}
	defer conn.Close()
	if expectedHelperUID >= 0 {
		uid, peerErr := peerUID(conn)
		if peerErr != nil || uid != expectedHelperUID {
			return fmt.Errorf("provisioning helper peer uid %d is not expected uid %d", uid, expectedHelperUID)
		}
	}
	commandJSON, err := protojson.Marshal(command)
	if err != nil {
		return fmt.Errorf("marshal provision command: %w", err)
	}
	if err := writeIPC(conn, ipcRequest{Version: ipcProtocolVersion, Operation: "provision", Command: commandJSON}); err != nil {
		return err
	}
	dec := json.NewDecoder(bufio.NewReader(conn))
	for {
		var response ipcResponse
		if err := dec.Decode(&response); err != nil {
			return fmt.Errorf("read provisioning IPC response: %w", err)
		}
		if response.Error != "" {
			return errors.New(response.Error)
		}
		if response.Version != ipcProtocolVersion || len(response.Event) == 0 {
			return errors.New("invalid provisioning IPC response")
		}
		var event provisionv1.ProvisionEvent
		if err := protojson.Unmarshal(response.Event, &event); err != nil {
			return fmt.Errorf("unmarshal provision event: %w", err)
		}
		if err := report(&event); err != nil {
			return err
		}
		if event.GetKind() == provisionv1.ProvisionEventKind_PROVISION_EVENT_KIND_EXIT {
			return nil
		}
	}
}

// RunCleanup calls the same helper socket with a typed CleanupCommand. It is
// intentionally separate from Run so a provisioning caller cannot accidentally
// reinterpret cleanup events as provisioning state.
func RunCleanup(ctx context.Context, socket string, expectedHelperUID int, command *channelv1.CleanupCommand, report func(*cleanupv1.CleanupEvent) error) error {
	conn, err := dialHelper(ctx, socket, expectedHelperUID)
	if err != nil {
		return err
	}
	defer conn.Close()
	commandJSON, err := protojson.Marshal(command)
	if err != nil {
		return fmt.Errorf("marshal cleanup command: %w", err)
	}
	if err := writeIPC(conn, ipcRequest{Version: ipcProtocolVersion, Operation: privilegedops.Name(command.GetOperation()), Command: commandJSON}); err != nil {
		return err
	}
	dec := json.NewDecoder(bufio.NewReader(conn))
	for {
		var response ipcResponse
		if err := dec.Decode(&response); err != nil {
			return fmt.Errorf("read cleanup IPC response: %w", err)
		}
		if response.Error != "" {
			return errors.New(response.Error)
		}
		if response.Version != ipcProtocolVersion || response.EventType != "cleanup" || len(response.Event) == 0 {
			return errors.New("invalid cleanup IPC response")
		}
		var event cleanupv1.CleanupEvent
		if err := protojson.Unmarshal(response.Event, &event); err != nil {
			return fmt.Errorf("unmarshal cleanup event: %w", err)
		}
		if err := report(&event); err != nil {
			return err
		}
		if event.GetKind() == cleanupv1.CleanupEventKind_CLEANUP_EVENT_KIND_EXIT {
			return nil
		}
	}
}

func dialHelper(ctx context.Context, socket string, expectedHelperUID int) (net.Conn, error) {
	if !filepath.IsAbs(socket) {
		return nil, fmt.Errorf("provision IPC socket must be absolute: %q", socket)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("connect to provisioning helper: %w", err)
	}
	if expectedHelperUID >= 0 {
		uid, peerErr := peerUID(conn)
		if peerErr != nil || uid != expectedHelperUID {
			_ = conn.Close()
			return nil, fmt.Errorf("provisioning helper peer uid %d is not expected uid %d", uid, expectedHelperUID)
		}
	}
	return conn, nil
}

var ipcWriteMu sync.Mutex

func writeIPC(conn net.Conn, value any) error {
	// A helper connection has one reporter, but keeping writes serialized makes
	// the framing invariant explicit if future helpers multiplex events.
	ipcWriteMu.Lock()
	defer ipcWriteMu.Unlock()
	return json.NewEncoder(conn).Encode(value)
}
