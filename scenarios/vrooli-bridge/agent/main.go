// Command vrooli-bridge-agent is the cross-compiled node-agent that runs on
// each trusted Vrooli node (OT-P0-007). It holds a persistent dial-out channel
// to the control plane, validates typed jobs against the local CLI manifest,
// and shells to the node's own `vrooli` CLI as a non-privileged runner — a
// separate privileged helper performs provisioning (DECISIONS.md two trust
// tiers).
//
// The agent parses configuration, reports the build fingerprint and the channel
// handshake it presents, then holds the live dial-out channel (SSE stream +
// heartbeat loop with reconnect/backoff) until it is signalled to stop. An
// unpaired agent reports that and exits cleanly. The binary cross-compiles
// CGO_ENABLED=0 for linux/darwin/windows × amd64/arm64 (see Makefile and
// build/crosscompile_test.sh). Mutual auth (Phase 2), the non-privileged job
// runner (Phase 3, internal/exec), and the structurally separate privileged
// provisioning helper (Phase 4, internal/privsep) are all wired; --print-public-key
// and --print-service-unit are the two bootstrap helpers the installer drives.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	cleanupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/cleanup"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/vrooli/api-core/nodereach/lantls"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/buildinfo"
	"vrooli-bridge/agent/internal/channel"
	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/cpverify"
	"vrooli-bridge/agent/internal/credentialgrant"
	"vrooli-bridge/agent/internal/credentialpush"
	"vrooli-bridge/agent/internal/discovery"
	"vrooli-bridge/agent/internal/limit"
	"vrooli-bridge/agent/internal/logging"
	"vrooli-bridge/agent/internal/managed"
	"vrooli-bridge/agent/internal/nodecred"
	"vrooli-bridge/agent/internal/pairingclient"
	"vrooli-bridge/agent/internal/platform"
	"vrooli-bridge/agent/internal/privsep"
	"vrooli-bridge/agent/internal/service"
	"vrooli-bridge/agent/internal/storeunlock"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatalf("vrooli-bridge-agent: %v", err)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWithContext(ctx, args)
}

func runWithContext(ctx context.Context, args []string) (returnErr error) {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	cleanupLog := func() {}
	agentLogActive := false
	defer func() {
		if returnErr != nil && agentLogActive {
			logger.Printf("vrooli-bridge-agent: %v", returnErr)
		}
		cleanupLog()
	}()

	if runtime.GOOS == "darwin" && len(args) == 1 && args[0] == "desktop-link" {
		return desktopLink(ctx)
	}
	if runtime.GOOS == "darwin" && len(args) == 1 && args[0] == "update-paired-agent" {
		return service.UpdatePairedAgent(ctx, os.Stdin, os.Stdout)
	}
	if runtime.GOOS == "darwin" && len(args) == 3 && args[0] == "check-connection" {
		return checkLocalNetwork(ctx, args[1], args[2])
	}
	// The OS service installer and --print-service-unit resolve one definition.
	if len(args) > 0 && args[0] == "service" {
		return runService(args[1:])
	}

	cfg, err := config.Load(args)
	if err != nil {
		// flag.ContinueOnError already printed usage for parse errors; treat a
		// help request as a clean exit.
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if cfg.CleanupStdin {
		return runCleanupStdin(cfg)
	}
	// Task Scheduler does not capture stdout/stderr. On Windows the agent owns a
	// bounded log file in the shared state directory so failures remain
	// inspectable; Unix supervisors continue to capture stdout/stderr themselves.
	if cleanup, logErr := configureAgentLogging(cfg, logger); logErr != nil {
		logger.Printf("warning: could not open agent log: %v", logErr)
	} else {
		cleanupLog = cleanup
		agentLogActive = true
	}

	logger.Printf("vrooli-bridge-agent %s (%s service manager, state dir %s)",
		buildinfo.Fingerprint(), platform.NativeServiceManager(), cfg.StateDir)

	if cfg.PrintServiceUnit {
		// Bootstrap helper: render this binary's platform-native service unit and
		// exit. The installer writes it to the OS's unit location (OT-P0-007).
		unit, err := renderServiceUnit(cfg)
		if err != nil {
			return fmt.Errorf("render service unit: %w", err)
		}
		fmt.Println(unit)
		return nil
	}

	if cfg.ProvisionHelper {
		if strings.TrimSpace(cfg.ProvisionSocket) == "" {
			return fmt.Errorf("provision helper requires --provision-socket")
		}
		helperCtx, stopHelper := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stopHelper()
		logger.Printf("provisioning helper socket=%s", cfg.ProvisionSocket)
		if cfg.ProvisionClientPrincipal != "" {
			if err := privsep.ServeWithShutdownPrincipal(helperCtx, cfg.ProvisionSocket, cfg.VrooliBin, cfg.WorkDir, cfg.ProvisionClientUID, cfg.ProvisionClientPrincipal, stopHelper, cfg.StateDir); err != nil {
				return fmt.Errorf("provisioning helper: %w", err)
			}
			return nil
		}
		if err := privsep.ServeWithShutdown(helperCtx, cfg.ProvisionSocket, cfg.VrooliBin, cfg.WorkDir, cfg.ProvisionClientUID, stopHelper, cfg.StateDir); err != nil {
			return fmt.Errorf("provisioning helper: %w", err)
		}
		return nil
	}

	// The node's Ed25519 keypair is generated once (at first run / bootstrap)
	// and held for the node's lifetime; the public key is registered with the
	// control plane at pairing, and every dial/heartbeat is signed with it.
	if cfg.FindControlPlane {
		// Looking changes nothing here, so it comes before a key is made.
		name := discoverControlPlane(ctx, &cfg, logger)
		if cfg.ControlPlaneURL != "" {
			fmt.Println(cfg.ControlPlaneURL + "\t" + name)
		}
		return nil
	}
	cred, err := nodecred.LoadOrCreate(cfg.CredentialPath)
	if err != nil {
		return fmt.Errorf("load node credential: %w", err)
	}
	if cfg.PairRequest {
		if cfg.Discover {
			cfg.Discover = false
		}
		return runPairRequest(ctx, cfg, cred, logger, os.Stdout)
	}
	// A managed inventory connection has only the pairing identity.
	// Do not create a separate encryption identity or open grant storage.
	var encryption *nodecred.EncryptionCredential
	var grants *credentialgrant.FileStore
	if !cfg.ManagedConnection {
		// Encryption identity is deliberately generated and persisted independently
		// of the Ed25519 signing identity. Pairing adds its public half to the
		// control plane; the private half never leaves this state directory.
		encryption, err = nodecred.LoadOrCreateEncryption(nodestate.EncryptionKeyPath(cfg.StateDir))
		if err != nil {
			return fmt.Errorf("load node encryption credential: %w", err)
		}
		grants, err = credentialgrant.LoadFile(nodestate.CredentialGrantsPath(cfg.StateDir))
		if err != nil {
			return fmt.Errorf("load credential grants: %w", err)
		}

	}
	// Bootstrap checks the complete identity before replacing a live service.
	if cfg.PrintPublicKey {
		fmt.Println(cred.PublicKeyBase64())
		return nil
	}
	statusWriter := nodestate.NewWriter(cfg.StateDir, cfg.NodeID, cfg.ControlPlaneURL)
	if runtime.GOOS == "windows" || (runtime.GOOS == "darwin" && cfg.DesktopCompanion) {
		if err := statusWriter.CaptureExecutable(); err != nil {
			logger.Printf("unable to confirm the running agent build: %v", err)
		}
	}
	if cfg.ControlPlaneURL != "" {
		if cfg.NodeID == "" {
			_ = statusWriter.Set(nodestate.StatePairing, "")
		} else {
			_ = statusWriter.Set(nodestate.StateStarting, "")
		}
	}
	defer func() { _ = statusWriter.Disconnected("agent stopped") }()

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	discoverControlPlane(ctx, &cfg, logger)

	// A fresh installed agent has a local key but no node credential or pinned
	// control-plane key. Use the open request/approve flow so an operator can
	// enroll it from a Vrooli UI without a repository, Go toolchain, or terminal.
	if cfg.ControlPlaneURL != "" && cfg.NodeID == "" {
		joined, joinErr := joinPairing(ctx, cfg, cred, logger, func(result pairingclient.Result) {
			logger.Printf("pairing request %s submitted (key fingerprint %s)", result.RequestID, result.KeyFingerprint)
		})
		if joinErr != nil {
			if errors.Is(joinErr, pairingclient.ErrRejected) {
				return fmt.Errorf("pairing rejected: %w", joinErr)
			}
			return fmt.Errorf("request pairing: %w", joinErr)
		}
		if err := persistNodeIdentity(cfg.StateDir, joined.NodeID, joined.ControlPlaneKey); err != nil {
			return err
		}
		cfg.NodeID = joined.NodeID
		statusWriter.SetIdentity(cfg.NodeID)
		_ = statusWriter.Set(nodestate.StateStarting, "")
		logger.Printf("pairing approved: node_id=%s; control-plane key pinned at %s", cfg.NodeID, cfg.ControlPlaneKeyPath)
	}

	// Pin the control-plane key BEFORE dialing (SECURITY.md boundary 2): a paired
	// agent verifies every server push against the key `pair redeem` wrote to
	// <state-dir>/control_plane.pub. A missing pin is a hard, actionable failure —
	// there is deliberately no trust-on-first-frame fallback. An unpaired agent
	// skips this and exits cleanly on ErrNotConfigured below.
	var cpVerifier *cpverify.Verifier
	if cfg.Paired() {
		cpVerifier, err = cpverify.Load(cfg.ControlPlaneKeyPath)
		if err != nil {
			if errors.Is(err, cpverify.ErrNoPin) {
				return fmt.Errorf("%w — run `vrooli-bridge pair redeem` (or the bootstrap installer) to pin the control-plane key before starting the agent", err)
			}
			return fmt.Errorf("load pinned control-plane key: %w", err)
		}
	}
	controlHTTP := channel.NewHTTPClient()
	if cfg.LANTLS {
		if !cfg.Paired() || cpVerifier == nil {
			return errors.New("private Bridge TLS requires a verified controller")
		}
		transport, err := lantls.Transport(ctx, cfg.ControlPlaneURL, cpVerifier.PublicKeyBase64())
		if err != nil {
			return fmt.Errorf("enable private Bridge TLS: %w", err)
		}
		controlHTTP.Transport = transport
		defer controlHTTP.CloseIdleConnections()
		logger.Print("private controller HTTPS required")
	}
	if !cfg.LANTLS && runtime.GOOS == "darwin" && cfg.Paired() && cfg.DesktopCompanion && os.Geteuid() != 0 {
		link := &desktopTransport{}
		if err := link.listen(ctx, cfg.StateDir, cfg.NodeID, cpVerifier, logger); err != nil {
			logger.Printf("desktop link unavailable: %v", err)
		} else {
			controlHTTP.Transport = link
		}
	}
	if !cfg.ManagedConnection && cfg.Paired() {
		if err := prepareChannel(ctx, statusWriter, logger, "encryption", func(attempt context.Context) error {
			return registerEncryptionKey(attempt, cfg, cred, encryption, controlHTTP)
		}); err != nil {
			return err
		}
	}

	opts := []channel.Option{channel.WithControlHTTPClient(controlHTTP), channel.WithLogger(logger), channel.WithCredential(cred), channel.WithCPVerifier(cpVerifier), channel.WithShutdown(stop),
		channel.WithConnectionStatus(func(connected bool, detail string) {
			if connected {
				_ = statusWriter.Connected()
			} else {
				_ = statusWriter.Disconnected(detail)
			}
		})}
	var storeUnlock *storeunlock.Holder
	var services *managed.Host
	if !cfg.ManagedConnection {
		storeUnlock = &storeunlock.Holder{}
		services = newServiceHost(cfg)
		opts = append(opts, channel.WithServices(services), channel.WithEncryptionCredential(encryption), channel.WithCredentialGrants(grants), channel.WithCredentialSink(cliCredentialSink{binary: cfg.VrooliBin, workDir: cfg.WorkDir}), channel.WithStoreUnlock(storeUnlock))
	}
	client := channel.NewClient(cfg, opts...)
	if services != nil {
		services.Read = client.ReadServiceBinary
		startStoreUnlockServer(ctx, logger, storeUnlock)
		if err := prepareChannel(ctx, statusWriter, logger, "grants", client.SyncCredentialGrants); err != nil {
			return err
		}
	}
	hs := client.Handshake()
	logger.Printf("channel handshake: node_id=%q protocol_version=%d os=%s machine_arch=%s binary_arch=%s capabilities=%v",
		hs.GetNodeId(), hs.GetProtocolVersion(), hs.GetOs(), hs.GetMachineArch(), hs.GetBinaryArch(), hs.GetCapabilities())

	logger.Printf("holding dial-out channel to %s (heartbeat every %s); send SIGINT/SIGTERM to stop",
		cfg.ControlPlaneURL, cfg.HeartbeatInterval)

	if err := client.Dial(ctx); err != nil {
		if errors.Is(err, channel.ErrNotConfigured) {
			logger.Printf("not paired yet: %v — run the bootstrap installer to pair this node", err)
			return nil
		}
		return fmt.Errorf("dial control plane: %w", err)
	}

	logger.Printf("channel closed (shutdown signal received)")
	return nil
}

// discoverControlPlane fills a missing control-plane URL from the local
// network when --discover is set, and returns the name that Bridge announces. A
// configured URL always wins, so joining from elsewhere never depends on mDNS,
// and a browse that finds nothing leaves the URL empty.
func discoverControlPlane(ctx context.Context, cfg *config.Config, logger *log.Logger) string {
	if cfg.ControlPlaneURL != "" || !cfg.Discover {
		return ""
	}
	res, err := discovery.Resolve(ctx, cfg.ControlPlaneURL, &discovery.MDNSBrowser{}, 0)
	if err != nil {
		logger.Printf("mDNS discovery error (falling back to a manual control-plane URL): %v", err)
	}
	if !res.Found() {
		return ""
	}
	cfg.ControlPlaneURL = res.URL
	name := strings.Join(strings.Fields(res.Instance.Name), " ")
	logger.Printf("found Bridge %q at %s; %s", name, cfg.ControlPlaneURL, allowed(cfg.StateDir))
	return name
}

// allowed says what a Bridge this computer joins will be able to do on it.
func allowed(stateDir string) string {
	switch level, _ := nodestate.AllowedLevel(stateDir); level {
	case nodestate.LevelFull:
		return "it will have full control of this computer"
	case nodestate.LevelOperate:
		return "it will be able to run jobs on this computer, and may not take it over"
	default:
		return "it will see that this computer is on and how busy it is, and may not run jobs or change it"
	}
}

// configureAgentLogging gives Windows service runs an agent-owned bounded log
// because Task Scheduler does not redirect stdout/stderr. Helper commands that
// print machine output or the privileged helper itself must not create files
// in the paired user's state directory.
func configureAgentLogging(cfg config.Config, logger *log.Logger) (func(), error) {
	if !agentServiceLogEnabled(runtime.GOOS, cfg) {
		return func() {}, nil
	}
	path := nodestate.StdoutLogPath(cfg.StateDir)
	writer, err := logging.OpenBounded(path, logging.DefaultMaxBytes)
	if err != nil {
		return func() {}, err
	}
	// Write the durable log first; on a headless Windows service os.Stderr can
	// be an invalid handle and must never prevent the file write.
	combined := io.MultiWriter(writer, os.Stderr)
	previous := log.Writer()
	log.SetOutput(combined)
	if logger != nil {
		logger.SetOutput(combined)
	}
	return func() {
		log.SetOutput(previous)
		_ = writer.Close()
	}, nil
}

func agentServiceLogEnabled(goos string, cfg config.Config) bool {
	if goos != "windows" || cfg.ProvisionHelper || cfg.PrintPublicKey || cfg.PrintServiceUnit || cfg.CleanupStdin {
		return false
	}
	return strings.TrimSpace(cfg.StateDir) != ""
}

func joinPairing(ctx context.Context, cfg config.Config, cred *nodecred.Credential, logger *log.Logger, onRequest func(pairingclient.Result)) (pairingclient.Result, error) {
	pin, err := os.ReadFile(nodestate.ControlPlaneKeyPath(cfg.StateDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return pairingclient.Result{}, fmt.Errorf("read pinned controller identity: %w", err)
	}
	controllerKey := strings.TrimSpace(string(pin))
	if controllerKey == "" && (err == nil || cfg.NodeID != "") {
		return pairingclient.Result{}, errors.New("existing pairing has no controller key. Check the local pairing before trying again")
	}
	if expected := strings.TrimSpace(cfg.ExpectedControllerKey); expected != "" {
		if controllerKey != "" && controllerKey != expected {
			return pairingclient.Result{}, pairingclient.ErrControllerMismatch
		}
		controllerKey = expected
	}
	hostname, _ := os.Hostname()
	name := strings.TrimSpace(cfg.NodeName)
	if name == "" {
		name = hostname
	}
	client := channel.NewHTTPClient()
	if cfg.LANTLS {
		transport, err := lantls.Transport(ctx, cfg.ControlPlaneURL, controllerKey)
		if err != nil {
			return pairingclient.Result{}, fmt.Errorf("private Bridge TLS enrollment: %w", err)
		}
		client.Transport = transport
		defer client.CloseIdleConnections()
	}
	return (pairingclient.Client{
		HTTPClient:              client,
		BaseURL:                 cfg.ControlPlaneURL,
		OnRequest:               onRequest,
		ExpectedControlPlaneKey: controllerKey,
		ExpectedNodeID:          cfg.NodeID,
		Display: func(words []string) {
			if logger != nil {
				logger.Printf("pairing confirmation words: %s", strings.Join(words, " "))
			}
		},
	}).Join(ctx, cred, pairingclient.Facts{
		Name:         name,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		MachineArch:  channel.MachineArchitecture(),
		BinaryArch:   runtime.GOARCH,
		Endpoint:     pairingEndpoint(cfg.ControlPlaneURL, cfg.NodeEndpoint),
		Capabilities: cfg.Capabilities,
		MachineID:    nodestate.MachineID(),
	})
}

// runPairRequest is the machine-initiated join path. It uses the same
// pairingclient.Join protocol as first startup, but surfaces the request id
// and confirmation words on stdout immediately and exits after persisting the
// approved identity. Bootstrap scripts can therefore pair a node without a
// pre-shared code and then install the native service against the pinned key.
func runPairRequest(ctx context.Context, cfg config.Config, cred *nodecred.Credential, logger *log.Logger, stdout io.Writer) error {
	if strings.TrimSpace(cfg.ControlPlaneURL) == "" {
		return errors.New("--pair-request requires --control-plane-url")
	}
	emit := func(event map[string]any) {
		if !cfg.PairRequestEvents {
			return
		}
		encoded, err := json.Marshal(event)
		if err == nil {
			_, _ = fmt.Fprintln(stdout, string(encoded))
		}
	}
	failed := func(code string, _ error) error {
		emit(map[string]any{"event": "failed", "code": code, "detail": safePairingError(code)})
		_ = nodestate.NewWriter(cfg.StateDir, "", cfg.ControlPlaneURL).Disconnected("pairing request failed")
		return errors.New(safePairingError(code))
	}
	// Publish pairing state before waiting so local `vrooli node status` sees the
	// pending request instead of an unknown node.
	statusWriter := nodestate.NewWriter(cfg.StateDir, "", cfg.ControlPlaneURL)
	_ = statusWriter.Set(nodestate.StatePairing, "waiting for owner approval")
	joined, err := joinPairing(ctx, cfg, cred, logger, func(result pairingclient.Result) {
		if !cfg.PairRequestEvents {
			writePairRequestPrompt(stdout, result)
		}
		emit(map[string]any{
			"event": "requested", "request_id": result.RequestID, "key_fingerprint": result.KeyFingerprint,
			"confirmation_words": result.ConfirmationWords, "expires_at": result.ExpiresAt.UTC().Format(time.RFC3339),
			"control_plane_public_key": result.ControlPlaneKey,
		})
		_ = statusWriter.Set(nodestate.StatePairing, "pairing request "+result.RequestID+" waiting for owner approval")
	})
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return failed("cancelled", err)
		case errors.Is(err, pairingclient.ErrRejected):
			return failed("rejected", err)
		case errors.Is(err, pairingclient.ErrExpired):
			return failed("expired", err)
		case errors.Is(err, pairingclient.ErrControllerMismatch), errors.Is(err, pairingclient.ErrIdentityChanged):
			return failed("mismatch", err)
		case errors.Is(err, pairingclient.ErrLogin):
			return failed("login", err)
		case errors.Is(err, pairingclient.ErrUnreachable):
			return failed("unreachable", err)
		case errors.Is(err, pairingclient.ErrRefused):
			return failed("refused", err)
		case errors.Is(err, pairingclient.ErrUntrusted):
			return failed("untrusted", err)
		default:
			return failed("unavailable", err)
		}
	}
	if err := persistNodeIdentity(cfg.StateDir, joined.NodeID, joined.ControlPlaneKey); err != nil {
		return failed("unavailable", err)
	}
	statusWriter.SetIdentity(joined.NodeID)
	_ = statusWriter.Set(nodestate.StateStarting, "pairing approved; starting agent")
	emit(map[string]any{"event": "approved", "node_id": joined.NodeID, "control_plane_public_key": joined.ControlPlaneKey})
	if !cfg.PairRequestEvents {
		_, _ = fmt.Fprintf(stdout, "Paired as node %s; control-plane key pinned at %s\n", joined.NodeID, cfg.ControlPlaneKeyPath)
	}
	return nil
}

func safePairingError(code string) string {
	switch code {
	case "rejected":
		return "The owner on the other computer said no."
	case "expired":
		return "The request expired before it was approved."
	case "mismatch":
		return "The controller did not match this invitation."
	case "login":
		return "The address opened a browser sign-in page or web page instead of Vrooli Bridge. A browser sign-in page cannot serve as an agent endpoint."
	case "unreachable":
		return "The controller could not be reached in time. Check that both computers are on the same network."
	case "refused":
		return "The connection was refused at that address. Check the controller's Add a machine connection details."
	case "untrusted":
		return "The address could not be trusted or redirected somewhere else. Use the exact connection details from Add a machine on the controller."
	case "cancelled":
		return "The join was stopped."
	default:
		return "The join could not finish. Check the invitation and try again."
	}
}

func writePairRequestPrompt(stdout io.Writer, result pairingclient.Result) {
	_, _ = fmt.Fprintf(stdout, "Pairing request: %s\n", result.RequestID)
	if result.KeyFingerprint != "" {
		_, _ = fmt.Fprintf(stdout, "Key fingerprint: %s\n", result.KeyFingerprint)
	}
	_, _ = fmt.Fprintf(stdout, "Confirmation words: %s\n", strings.Join(result.ConfirmationWords, " "))
	if !result.ExpiresAt.IsZero() {
		_, _ = fmt.Fprintf(stdout, "Approve before: %s\n", result.ExpiresAt.UTC().Format(time.RFC3339))
	}
	_, _ = fmt.Fprintln(stdout, "Waiting for the owner. On the first computer, open Computers or run vrooli-bridge pair list.")
	_, _ = fmt.Fprintln(stdout, "Compare the request ID and all three words before choosing access. Start with look-only inventory.")
}

func persistNodeIdentity(stateDir, nodeID, controlPlaneKey string) error {
	if strings.TrimSpace(nodeID) == "" || strings.TrimSpace(controlPlaneKey) == "" {
		return errors.New("pairing returned incomplete node identity")
	}
	// The node id activates this agent at startup. Publish it last so an
	// interrupted first join can resume only against the same controller.
	if err := writePrivateStateFile(stateDir, nodestate.ControlPlaneKeyFileName, controlPlaneKey); err != nil {
		return fmt.Errorf("persist control-plane public key: %w", err)
	}
	if err := writePrivateStateFile(stateDir, nodestate.NodeIDFileName, nodeID); err != nil {
		return fmt.Errorf("persist paired node id: %w", err)
	}
	return nil
}

func writePrivateStateFile(stateDir, name, value string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	temp, err := os.CreateTemp(stateDir, "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.WriteString(strings.TrimSpace(value)); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	// Publish once, including when two pair requests finish concurrently.
	// A matching pin is an idempotent retry. Changing it needs explicit reset.
	path := filepath.Join(stateDir, name)
	if err := os.Link(tempPath, path); !errors.Is(err, os.ErrExist) {
		return err
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(existing)) != strings.TrimSpace(value) {
		return errors.New("the saved pairing has a different identity")
	}
	return nil
}

const (
	controlPlaneRetryInitial = time.Second
	controlPlaneRetryMaximum = 30 * time.Second
)

// Before the signed channel opens, surface only the named startup phase and
// error category. A hung register or grant RPC must not strand the service.
func prepareChannel(ctx context.Context, status *nodestate.Writer, logger *log.Logger, phase string, fn func(context.Context) error) error {
	report := func(code string) {
		_ = status.Set(nodestate.StateStarting, "channel/"+phase+"/"+code)
	}
	report("pending")
	return retryControlPlane(ctx, logger, phase, func() error {
		attempt, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		err := fn(attempt)
		if err != nil && ctx.Err() == nil {
			code := connect.CodeOf(err).String()
			switch {
			case errors.Is(attempt.Err(), context.DeadlineExceeded):
				code = "timeout"
				err = connect.NewError(connect.CodeUnavailable, errors.New("control plane did not reply"))
			case errors.Is(err, os.ErrPermission):
				code = "local-permission"
			case errors.Is(err, syscall.ECONNREFUSED):
				code = "connection-refused"
			case errors.Is(err, syscall.EHOSTUNREACH):
				code = "host-unreachable"
			case errors.Is(err, syscall.ENETUNREACH):
				code = "network-unreachable"
			}
			report(code)
		}
		return err
	})
}

// retryControlPlane keeps the installed agent resident while the control
// plane is restarting or temporarily unreachable. Both encryption-key
// registration and grant synchronization are startup preflights; failing the
// service on a transport error creates a dead node that cannot reconnect by
// itself. Authentication, validation, and local configuration errors remain
// terminal so a real trust failure is not hidden behind retries.
func retryControlPlane(ctx context.Context, logger *log.Logger, operation string, fn func() error) error {
	backoff := controlPlaneRetryInitial
	for {
		if err := fn(); err == nil {
			return nil
		} else if !transientControlPlaneError(err) {
			return err
		} else {
			logger.Printf("control plane %s failed (%v); retrying in %s", operation, err, backoff)
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
		if backoff > controlPlaneRetryMaximum {
			backoff = controlPlaneRetryMaximum
		}
	}
}

func transientControlPlaneError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeResourceExhausted, connect.CodeAborted:
		return true
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) || errors.Is(err, io.EOF)
}

// newServiceHost keeps other apps' listed programs under this agent's user.
func newServiceHost(cfg config.Config) *managed.Host {
	home, _ := os.UserHomeDir()
	guard := &limit.Guard{StateDir: cfg.StateDir, ManagedConnection: cfg.ManagedConnection}
	return &managed.Host{Home: home, ReadingsOnly: func() bool { return guard.Level() == nodestate.LevelLook }, Services: service.NewManager(),
		StoreStatus: func(ctx context.Context) ([]byte, error) {
			cmd := exec.CommandContext(ctx, cfg.VrooliBin, "credentials", "store", "status", "--format", "json") // #nosec G204 -- fixed arguments; the binary comes from this agent's own configuration.
			cmd.Dir = cfg.WorkDir
			return cmd.Output()
		}}
}

// cliCredentialSink is the node-side authority adapter. It delegates to the
// node's own vrooli credential command, which selects that host's configured
// backend (Keychain, encrypted-file, or another supported authority). The
// value is supplied only on stdin and command output is discarded, so the
// bridge channel never puts it in argv, logs, or receipts.
type cliCredentialSink struct {
	binary  string
	workDir string
}

func (s cliCredentialSink) Put(logicalID, field, value string) error {
	if refusal, ok := s.storeRefusal(); ok {
		return refusal
	}
	cmd := exec.Command(s.binary, "credentials", "provision", "--identity", logicalID, "--field", field)
	cmd.Dir = s.workDir
	cmd.Stdin = strings.NewReader(value)
	cmd.Stdout = io.Discard
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.ToLower(stderr.String())
		if refusal, ok := credentialStoreRefusal(stderr.String()); ok {
			return refusal
		}
		if strings.Contains(message, "unresponsive") || strings.Contains(message, "timed out") {
			return credentialpush.StoreRefusal{State: "unresponsive", Recovery: "run `vrooli credentials keyring repair` on the node and retry"}
		}
		return fmt.Errorf("node credential authority provision: %w", err)
	}
	return nil
}

// Resolve reads one durable credential through the node's authority. The
// returned value is consumed immediately by the caller and is never placed in
// a Bridge frame or log. Ephemeral grants are handled separately in memory.
func (s cliCredentialSink) Resolve(logicalID, field string) (string, error) {
	cmd := exec.Command(s.binary, "credentials", "resolve", "--identity", logicalID, "--field", field)
	cmd.Dir = s.workDir
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("node credential authority resolve: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// storeRefusal reads only metadata from the node authority before attempting a
// write. The provision command intentionally discards its output, and some
// store implementations report only a generic exit status; the status probe
// makes locked/uninitialized recovery deterministic without exposing values.
func (s cliCredentialSink) storeRefusal() (credentialpush.StoreRefusal, bool) {
	cmd := exec.Command(s.binary, "credentials", "store", "status", "--format", "json")
	cmd.Dir = s.workDir
	output, err := cmd.CombinedOutput()
	return storeStatusRefusal(output, err)
}

// storeStatusRefusal reads `credentials store status --format json`. The JSON
// is authoritative; the text heuristics apply only when the command printed
// no status document. Scanning the JSON for "unlock" matched its own
// "unlocked" key, so every durable push was refused as "store locked" even
// with the store open (2026-09-15, vrooli/openrouter on minimouse).
func storeStatusRefusal(output []byte, runErr error) (credentialpush.StoreRefusal, bool) {
	text := string(output)
	var status struct {
		Initialized *bool `json:"initialized"`
		Unlocked    *bool `json:"unlocked"`
	}
	if start, end := strings.Index(text, "{"), strings.LastIndex(text, "}"); start >= 0 && end > start {
		if json.Unmarshal([]byte(text[start:end+1]), &status) == nil && status.Initialized != nil && status.Unlocked != nil {
			switch {
			case !*status.Initialized:
				return credentialpush.StoreRefusal{State: "uninitialized", Recovery: "run `vrooli credentials store init` on the node and retry"}, true
			case !*status.Unlocked:
				return credentialpush.StoreRefusal{State: "locked", Recovery: "run `vrooli credentials store unlock` on the node and retry"}, true
			}
			return credentialpush.StoreRefusal{}, false
		}
	}
	if refusal, ok := credentialStoreRefusal(text); ok {
		return refusal, true
	}
	_ = runErr
	return credentialpush.StoreRefusal{}, false
}

func credentialStoreRefusal(output string) (credentialpush.StoreRefusal, bool) {
	message := strings.ToLower(output)
	if strings.Contains(message, "uninitialized") || strings.Contains(message, "not initialized") {
		return credentialpush.StoreRefusal{State: "uninitialized", Recovery: "run `vrooli credentials store init` on the node and retry"}, true
	}
	if strings.Contains(message, "locked") || strings.Contains(message, "unlock") {
		return credentialpush.StoreRefusal{State: "locked", Recovery: "run `vrooli credentials store unlock` on the node and retry"}, true
	}
	if strings.Contains(message, "unresponsive") || strings.Contains(message, "timed out") {
		return credentialpush.StoreRefusal{State: "unresponsive", Recovery: "run `vrooli credentials keyring repair` on the node and retry"}, true
	}
	return credentialpush.StoreRefusal{}, false
}

func (s cliCredentialSink) Delete(logicalID, field string) error {
	cmd := exec.Command(s.binary, "credentials", "delete", "--identity", logicalID, "--field", field, "--yes")
	cmd.Dir = s.workDir
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("node credential authority delete: %w", err)
	}
	return nil
}

var _ credentialpush.Sink = cliCredentialSink{}

func registerEncryptionKey(ctx context.Context, cfg config.Config, cred *nodecred.Credential, encryption *nodecred.EncryptionCredential, controlHTTP *http.Client) error {
	if encryption == nil || cred == nil || cfg.ControlPlaneURL == "" || cfg.NodeID == "" {
		return fmt.Errorf("register encryption key: paired agent identity is incomplete")
	}
	client := pairing_v1connect.NewPairingServiceClient(controlHTTP, strings.TrimRight(cfg.ControlPlaneURL, "/"))
	req := connect.NewRequest(&pairingv1.RegisterEncryptionKeyRequest{NodeId: cfg.NodeID, EncryptionPublicKey: encryption.PublicKeyBase64(), MachineId: nodestate.MachineID()})
	for k, v := range cred.Headers(cfg.NodeID, time.Now().UTC()) {
		req.Header().Set(k, v)
	}
	if _, err := client.RegisterEncryptionKey(ctx, req); err != nil {
		return fmt.Errorf("register node encryption key: %w", err)
	}
	return nil
}

// runCleanupStdin is the non-interactive SSH transport for the same typed
// helper used by the paired channel. The command arrives as protobuf JSON and
// the helper chooses every executable and argv token. Events leave as protobuf
// JSON lines so Bridge can persist the same event stream as the agent channel.
func runCleanupStdin(cfg config.Config) error {
	payload, err := io.ReadAll(io.LimitReader(os.Stdin, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read typed cleanup command: %w", err)
	}
	var command channelv1.CleanupCommand
	if err := protojson.Unmarshal(payload, &command); err != nil {
		return fmt.Errorf("decode typed cleanup command: %w", err)
	}
	helper := privsep.NewHelper(cfg.VrooliBin, cfg.WorkDir, nil,
		privsep.WithSealingSeedPath(nodestate.EncryptionKeyPath(cfg.StateDir)),
		privsep.WithClientUID(cfg.ProvisionClientUID),
		privsep.WithClientHome(cfg.ProvisionClientHome),
	)
	report := func(event *cleanupv1.CleanupEvent) error {
		encoded, err := protojson.Marshal(event)
		if err != nil {
			return fmt.Errorf("encode cleanup event: %w", err)
		}
		_, err = fmt.Fprintln(os.Stdout, string(encoded))
		return err
	}
	return helper.Cleanup(context.Background(), &command, report)
}

// renderServiceUnit builds this binary's platform-native background-service unit
// from the resolved config.
func renderServiceUnit(cfg config.Config) (string, error) {
	def, err := serviceDefinition(cfg)
	if err != nil {
		return "", err
	}
	return service.NewManager().Render(def)
}

// serviceDefinition builds the service.Definition for THIS binary from the
// resolved config. The argv it embeds re-runs this binary in its long-lived dial
// mode (the same control-plane URL / node id / state dir), so the installed
// service reconnects exactly as the foreground process would. Both
// --print-service-unit and the `service` verbs go through it so the rendered and
// installed unit are byte-for-byte the same argv.
func serviceDefinition(cfg config.Config) (service.Definition, error) {
	exe, err := os.Executable()
	if err != nil {
		return service.Definition{}, fmt.Errorf("resolve agent binary path: %w", err)
	}
	var args []string
	name := nodestate.AgentServiceName
	description := "Vrooli Bridge node agent"
	if cfg.ProvisionHelper {
		name = nodestate.ProvisionerServiceName
		description = "Vrooli Bridge privileged provisioning helper"
		args = []string{"--state-dir", cfg.StateDir, "--provision-helper", "--provision-socket", cfg.ProvisionSocket}
		if cfg.ProvisionClientUID >= 0 {
			args = append(args, "--provision-client-uid", strconv.Itoa(cfg.ProvisionClientUID))
		}
		if cfg.ProvisionClientPrincipal != "" {
			args = append(args, "--provision-client-user", cfg.ProvisionClientPrincipal)
		}
		if cfg.ProvisionClientHome != "" {
			args = append(args, "--provision-client-home", cfg.ProvisionClientHome)
		}
	} else {
		args = []string{"--control-plane-url", cfg.ControlPlaneURL, "--node-id", cfg.NodeID, "--state-dir", cfg.StateDir}
	}
	if cfg.WorkDir != "" {
		args = append(args, "--work-dir", cfg.WorkDir)
	}
	// The service unit names the binary, because the runner would otherwise fall
	// back to PATH, which is not reliable for launchd/systemd services.
	if cfg.VrooliBin != "" {
		args = append(args, "--vrooli-bin", cfg.VrooliBin)
	}
	if cfg.ProvisionSocket != "" && !cfg.ProvisionHelper {
		args = append(args, "--provision-socket", cfg.ProvisionSocket)
		if cfg.ProvisionHelperUID >= 0 {
			args = append(args, "--provision-helper-uid", strconv.Itoa(cfg.ProvisionHelperUID))
		}
	}
	if !cfg.ProvisionHelper && len(cfg.Capabilities) > 0 {
		args = append(args, "--capabilities", strings.Join(cfg.Capabilities, ","))
	}
	if !cfg.ProvisionHelper && cfg.LANTLS {
		args = append(args, "--lan-tls")
	}
	if !cfg.ProvisionHelper && cfg.DesktopCompanion {
		args = append(args, "--desktop-companion")
	}
	if cfg.ManagedConnection {
		args = append([]string{nodestate.ManagedConnectionPrefix + cfg.ApprovedAgentSHA256}, args...)
	}
	stdout, stderr := nodestate.StdoutLogPath(cfg.StateDir), nodestate.StderrLogPath(cfg.StateDir)
	if cfg.ProvisionHelper {
		// A privileged daemon must never create output files in the paired
		// user's state directory or compete for the agent's log files.
		stdout, stderr = "", ""
	}
	return service.Definition{
		Name:              name,
		Description:       description,
		ExecPath:          exe,
		Args:              args,
		WorkingDir:        cfg.WorkDir,
		User:              cfg.ServiceUser,
		StandardOutPath:   stdout,
		StandardErrorPath: stderr,
		System:            cfg.SystemService,
	}, nil
}

// runService dispatches `service install|status|uninstall`. It resolves config
// from the remaining args exactly like the dial path (so the installed unit
// carries the same control-plane URL / node id / state dir), builds this
// binary's service.Definition, and drives the host's Manager. A --json flag on
// any verb prints the machine-readable result (the phase-4 bootstrap script
// parses install/status output); the default is a concise human line.
func runService(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("service: expected a verb (install|status|uninstall)")
	}
	verb := args[0]
	rest, asJSON := extractJSONFlag(args[1:])

	cfg, err := config.Load(rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	def, err := serviceDefinition(cfg)
	if err != nil {
		return err
	}
	mgr := service.NewManager()
	ctx := context.Background()

	switch verb {
	case "install":
		res, err := mgr.Install(ctx, def)
		if err != nil {
			return fmt.Errorf("service install: %w", err)
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("installed %s (%s)\n  unit:    %s\n  enabled: %t\n  running: %t\n",
			res.UnitName, res.Kind, res.UnitPath, res.Enabled, res.Running)
		return nil
	case "status":
		res, err := mgr.Status(ctx, def)
		if err != nil {
			return fmt.Errorf("service status: %w", err)
		}
		if asJSON {
			if jerr := printJSON(res); jerr != nil {
				return jerr
			}
		} else {
			fmt.Printf("%s (%s)\n  unit:       %s\n  installed:  %t\n  configured: %t\n  enabled:    %t\n  running:    %t\n  pid:        %d\n  detail:     %s\n",
				res.UnitName, res.Kind, res.UnitPath, res.Installed, res.Configured, res.Enabled, res.Running, res.PID, res.Detail)
		}
		// Exit non-zero when the service is not running or its native definition
		// has been tampered with so a caller (bootstrap script) can gate on
		// `service status` without parsing output.
		if !res.Configured {
			return errServiceNotConfigured
		}
		if !res.Running {
			return errServiceNotRunning
		}
		return nil
	case "uninstall":
		res, err := mgr.Uninstall(ctx, def)
		if err != nil {
			return fmt.Errorf("service uninstall: %w", err)
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("uninstalled %s (%s)\n  unit:    %s\n  removed: %t\n",
			res.UnitName, res.Kind, res.UnitPath, res.Removed)
		return nil
	default:
		return fmt.Errorf("service: unknown verb %q (want install|status|uninstall)", verb)
	}
}

// errServiceNotRunning is returned by `service status` when the service is not
// active, so the process exits non-zero for scripted gating.
var errServiceNotRunning = errors.New("service is not running")

var errServiceNotConfigured = errors.New("service definition does not match the requested configuration")

// extractJSONFlag removes a --json / -json token from args, returning the
// remaining args and whether the flag was present. The service verbs hand the
// remainder to config.Load, which owns the rest of the flag surface.
func extractJSONFlag(args []string) ([]string, bool) {
	out := make([]string, 0, len(args))
	asJSON := false
	for _, a := range args {
		if a == "--json" || a == "-json" {
			asJSON = true
			continue
		}
		out = append(out, a)
	}
	return out, asJSON
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

// checkLocalNetwork lets the installed app request access in its own name.
// Only the paired desktop's health endpoint is contacted, without credentials.
// This process never writes status, joins, serves or handles agent commands.
func checkLocalNetwork(ctx context.Context, stateDir, nodeID string) error {
	s, err := nodestate.Read(stateDir)
	if err != nil || nodeID == "" || s.NodeID != nodeID || s.ControlPlaneURL == "" {
		return errors.New("cannot check connection without a matching local pairing")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.ControlPlaneURL, "/")+"/health", nil)
		if err != nil || req.URL.User != nil {
			return errors.New("invalid control plane URL")
		}
		resp, err := client.Do(req)
		if err == nil {
			return resp.Body.Close()
		}
		if !errors.Is(err, syscall.EHOSTUNREACH) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
