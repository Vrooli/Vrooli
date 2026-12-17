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

	nodestate "github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/buildinfo"
	"vrooli-bridge/agent/internal/channel"
	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/cpverify"
	"vrooli-bridge/agent/internal/credentialgrant"
	"vrooli-bridge/agent/internal/credentialpush"
	"vrooli-bridge/agent/internal/discovery"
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

func runWithContext(ctx context.Context, args []string) error {
	logger := log.New(os.Stderr, "", log.LstdFlags)

	// `service install|status|uninstall` is the OS-service management surface the
	// bootstrap installer drives (OT-P0-007). It is layered over the same config
	// resolution + service.Definition as --print-service-unit, so the installed
	// unit's argv matches exactly what --print-service-unit renders.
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
	cred, err := nodecred.LoadOrCreate(cfg.CredentialPath)
	if err != nil {
		return fmt.Errorf("load node credential: %w", err)
	}
	if cfg.PairRequest {
		return runPairRequest(ctx, cfg, cred, logger, os.Stdout)
	}
	// Encryption identity is deliberately generated and persisted independently
	// of the Ed25519 signing identity. Pairing adds its public half to the
	// control plane; the private half never leaves this state directory.
	encryption, err := nodecred.LoadOrCreateEncryption(nodestate.EncryptionKeyPath(cfg.StateDir))
	if err != nil {
		return fmt.Errorf("load node encryption credential: %w", err)
	}
	grants, err := credentialgrant.LoadFile(nodestate.CredentialGrantsPath(cfg.StateDir))
	if err != nil {
		return fmt.Errorf("load credential grants: %w", err)
	}
	if cfg.PrintPublicKey {
		// Bootstrap helper: print the key the installer feeds to `pair redeem`.
		fmt.Println(cred.PublicKeyBase64())
		return nil
	}

	statusWriter := nodestate.NewWriter(cfg.StateDir, cfg.NodeID, cfg.ControlPlaneURL)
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

	// LAN auto-discovery (OT-P1-006): when no control-plane URL is configured and
	// --discover is set, browse the trusted LAN (mDNS) for the advertised control
	// plane. The manual URL always wins (so off-LAN bootstrap never depends on
	// mDNS); a browse that finds nothing or errors falls back cleanly to the
	// manual path.
	if cfg.ControlPlaneURL == "" && cfg.Discover {
		res, derr := discovery.Resolve(ctx, cfg.ControlPlaneURL, &discovery.MDNSBrowser{}, 0)
		if derr != nil {
			logger.Printf("mDNS discovery error (falling back to a manual control-plane URL): %v", derr)
		}
		if res.Found() {
			cfg.ControlPlaneURL = res.URL
			logger.Printf("discovered control plane via %s: %s", res.Source, cfg.ControlPlaneURL)
		}
	}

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
	if cfg.Paired() {
		if err := retryControlPlane(ctx, logger, "register node encryption key", func() error {
			return registerEncryptionKey(ctx, cfg, cred, encryption)
		}); err != nil {
			return err
		}
	}

	storeUnlock := &storeunlock.Holder{}
	client := channel.NewClient(cfg, channel.WithLogger(logger), channel.WithCredential(cred), channel.WithEncryptionCredential(encryption), channel.WithCredentialGrants(grants), channel.WithCredentialSink(cliCredentialSink{binary: cfg.VrooliBin, workDir: cfg.WorkDir}), channel.WithCPVerifier(cpVerifier), channel.WithShutdown(stop), channel.WithStoreUnlock(storeUnlock),
		channel.WithConnectionStatus(func(connected bool, detail string) {
			if connected {
				_ = statusWriter.Connected()
			} else {
				_ = statusWriter.Disconnected(detail)
			}
		}))
	startStoreUnlockServer(ctx, logger, storeUnlock)
	if err := retryControlPlane(ctx, logger, "sync credential grants", func() error {
		return client.SyncCredentialGrants(ctx)
	}); err != nil {
		return err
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

func joinPairing(ctx context.Context, cfg config.Config, cred *nodecred.Credential, logger *log.Logger, onRequest func(pairingclient.Result)) (pairingclient.Result, error) {
	hostname, _ := os.Hostname()
	name := strings.TrimSpace(cfg.NodeName)
	if name == "" {
		name = hostname
	}
	return (pairingclient.Client{
		BaseURL:   cfg.ControlPlaneURL,
		OnRequest: onRequest,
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
	joined, err := joinPairing(ctx, cfg, cred, logger, func(result pairingclient.Result) {
		writePairRequestPrompt(stdout, result)
	})
	if err != nil {
		if errors.Is(err, pairingclient.ErrRejected) {
			return fmt.Errorf("pairing rejected: %w", err)
		}
		return fmt.Errorf("request pairing: %w", err)
	}
	if err := persistNodeIdentity(cfg.StateDir, joined.NodeID, joined.ControlPlaneKey); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Paired as node %s; control-plane key pinned at %s\n", joined.NodeID, cfg.ControlPlaneKeyPath)
	return nil
}

func writePairRequestPrompt(stdout io.Writer, result pairingclient.Result) {
	_, _ = fmt.Fprintf(stdout, "Pairing request: %s\n", result.RequestID)
	if result.KeyFingerprint != "" {
		_, _ = fmt.Fprintf(stdout, "Key fingerprint: %s\n", result.KeyFingerprint)
	}
	_, _ = fmt.Fprintf(stdout, "Confirmation words: %s\n", strings.Join(result.ConfirmationWords, " "))
	_, _ = fmt.Fprintln(stdout, "Waiting for owner approval. On the control plane, run:")
	_, _ = fmt.Fprintf(stdout, "  %s\n", pairApprovalCommand(result))
}

func pairApprovalCommand(result pairingclient.Result) string {
	parts := []string{"vrooli-bridge", "pair", "approve", result.RequestID, "--preset", "read-only"}
	for _, word := range result.ConfirmationWords {
		parts = append(parts, "--confirm", word)
	}
	return strings.Join(parts, " ")
}

func persistNodeIdentity(stateDir, nodeID, controlPlaneKey string) error {
	if strings.TrimSpace(nodeID) == "" || strings.TrimSpace(controlPlaneKey) == "" {
		return errors.New("pairing returned incomplete node identity")
	}
	if err := writePrivateStateFile(stateDir, nodestate.NodeIDFileName, nodeID); err != nil {
		return fmt.Errorf("persist paired node id: %w", err)
	}
	if err := writePrivateStateFile(stateDir, nodestate.ControlPlaneKeyFileName, controlPlaneKey); err != nil {
		return fmt.Errorf("persist control-plane public key: %w", err)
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
	return os.Rename(tempPath, filepath.Join(stateDir, name))
}

const (
	controlPlaneRetryInitial = time.Second
	controlPlaneRetryMaximum = 30 * time.Second
)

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

func registerEncryptionKey(ctx context.Context, cfg config.Config, cred *nodecred.Credential, encryption *nodecred.EncryptionCredential) error {
	if encryption == nil || cred == nil || cfg.ControlPlaneURL == "" || cfg.NodeID == "" {
		return fmt.Errorf("register encryption key: paired agent identity is incomplete")
	}
	client := pairing_v1connect.NewPairingServiceClient(&http.Client{}, strings.TrimRight(cfg.ControlPlaneURL, "/"))
	req := connect.NewRequest(&pairingv1.RegisterEncryptionKeyRequest{NodeId: cfg.NodeID, EncryptionPublicKey: encryption.PublicKeyBase64()})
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
	// Persist the runner policy in the native service unit. The bootstrap
	// installer supplies these flags while installing the service; dropping
	// them here would make a reboot silently restore the safe presence-only
	// default and would also make the runner fall back to PATH, which is not
	// reliable for launchd/systemd services.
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
	// Keep the boolean value in one argv token. Go's flag package treats a bare
	// --presence-only as true, so the separated form would silently turn a
	// granted execution node back into presence-only when rendering its service.
	if !cfg.ProvisionHelper {
		args = append(args, "--presence-only="+strconv.FormatBool(cfg.PresenceOnly))
	}
	return service.Definition{
		Name:              name,
		Description:       description,
		ExecPath:          exe,
		Args:              args,
		WorkingDir:        cfg.WorkDir,
		User:              cfg.ServiceUser,
		StandardOutPath:   nodestate.StdoutLogPath(cfg.StateDir),
		StandardErrorPath: nodestate.StderrLogPath(cfg.StateDir),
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
