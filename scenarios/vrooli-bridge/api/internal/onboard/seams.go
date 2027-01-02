package onboard

import (
	"context"
	"time"

	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// This file declares the onboard domain's outside-world seams over proto-free
// DTOs. The domain imports no proto and no sibling handler; main.go / the
// handler module bind these to the concrete SSH capability, the pairing service,
// and the presence read. Service unit tests bind fakes.

// Conn is a resolved, key-authenticated SSH target the orchestrator drives after
// first touch (host/port/user + the bridge onboarding key that now authorizes).
type Conn struct {
	Host                 string
	Port                 int
	User                 string
	KeyPath              string
	ClientKeyRef         string
	ClientKeyFingerprint string
	HostKeyFingerprint   string

	// SudoState is the passwordless-sudo provisioning outcome from first touch
	// (empty when not requested). Informational: the orchestrator surfaces it in
	// the ssh-setup step detail. It carries no credential material.
	SudoState string
}

// FirstTouchParams is the owner-supplied SSH target for the first-touch phase.
// Password is the transient owner credential: the SSHDriver uses it once to
// install the bridge key and zeroes it, and it is NEVER persisted or logged.
type FirstTouchParams struct {
	Host     string
	Port     int
	User     string
	Password []byte
	KeyName  string

	// ProvisionSudo asks the driver to install a scoped passwordless-sudo drop-in
	// for User while the password is still held, so later privileged steps work
	// over non-interactive SSH. Declining never fails the first touch.
	ProvisionSudo bool
}

// RunParams drives the remote bootstrap. PairingCode is the single-use,
// server-issued code injected into the remote script over stdin (never argv,
// never logged); the orchestrator zeroes it after RunBootstrap returns. Args are
// the bootstrap flags (control-plane URL, node name, revision, …) — the pairing
// code is deliberately NOT among them.
type RunParams struct {
	Conn        Conn
	RemotePath  string
	Platform    NodePlatform
	Args        []string
	PairingCode []byte
	// SetupPassphrase follows PairingCode on the same stdin channel and is
	// consumed only by the native final setup phase on a headless node.
	SetupPassphrase []byte
}

// BootstrapResult is the terminal outcome of a remote bootstrap run.
type BootstrapResult struct {
	// ExitCode is the bootstrap script's process exit code (0 success; 2 usage, 3
	// unsupported platform, 4 pairing, 1 other — bootstrap/README.md).
	ExitCode int

	// Diagnostics is a bounded tail of the node-side diagnostic stream (the
	// bootstrap script routes ALL human/build/setup output to stderr, markers to
	// stdout) — on a failed run its tail is exactly the "output above" the script's
	// failure message points at (e.g. the `make setup` error). Empty on success or
	// when the node produced no output. It never carries secret material: the
	// pairing code rides stdin and the SSH password never reaches the node.
	Diagnostics string
	// NodeID is the locally converged node identity emitted by an idempotent
	// bootstrap when the node was already paired. It is only a recovery fallback
	// when no new enrollment row exists; fresh pairing still resolves through the
	// durable enrollment correlation.
	NodeID string
}

// SyncParams drives the working-tree ship: tar the RepoDir-relative Files and
// unpack them into DestDir on the node over the established SSH channel. Files is
// the exact list the WorkingTreeSource enumerated (tracked + modified +
// untracked-non-ignored); the transport must preserve names with spaces/newlines
// (it uses the tar archive format, not shell word-splitting).
type SyncParams struct {
	Conn     Conn
	Platform NodePlatform
	RepoDir  string
	Files    []string
	DestDir  string
	// Entries fingerprints each file (see WorkingTreeSnapshot.Entries); a file
	// without one is always sent.
	Entries map[string]string
}

// SyncResult is the outcome of a working-tree ship.
type SyncResult struct {
	// BytesTransferred is the size of the tar stream sent to the node, for the
	// step detail (so the operator sees how much was shipped).
	BytesTransferred int64

	// ResolvedDestDir is the concrete node-side directory the tree landed in — the
	// operator's DestDir when explicit, or the node-resolved default ($HOME/vrooli)
	// otherwise. The orchestrator threads it into the bootstrap `--source-dir` and
	// `--checkout-dir` so the script verifies exactly where the tree was unpacked.
	ResolvedDestDir string

	// FilesTransferred and FilesDeleted count what the ship changed on the node.
	FilesTransferred int
	FilesDeleted     int

	// Kept are files of an earlier version that were changed over there since,
	// so they were left alone.
	Kept []string
	// Replaced are files changed over there that this version has too. Their
	// versions were copied to the folder KeptIn first.
	Replaced []string
	KeptIn   string
	// Unrecorded are folders over there that this checkout doesn't send, when no
	// earlier ship is on record: they may hold copies nobody can vouch for.
	Unrecorded []string
}

// NodePlatform is the cross-compile target reported by the node over the
// established SSH connection. OS and Arch use Go's canonical GOOS/GOARCH names.
type NodePlatform struct {
	OS   string
	Arch string
}

// ArtifactBuildParams identifies the exact local tree and one node target the
// control plane must build. RepoDir is the same snapshotted tree SyncTree ships.
type ArtifactBuildParams struct {
	RepoDir string
	// GitDir names the commit to put into the programs when RepoDir is a copy
	// without a history of its own.
	GitDir string
	Target NodePlatform
	// CacheKey identifies the immutable source snapshot being built. The
	// orchestrator supplies the working-tree digest, so cached artifacts never
	// silently outlive the source revision that produced them.
	CacheKey string
}

// PrebuiltArtifacts are the three control-plane-built executables and their
// freshness sidecars. Directory is temporary and owned by the caller.
type PrebuiltArtifacts struct {
	Directory            string
	Vrooli               string
	VrooliSidecar        string
	BridgeCLI            string
	BridgeSidecar        string
	Agent                string
	AgentSidecar         string
	WindowsCompanion     string
	Watchdog             string
	AutohealLoop         string
	AutohealLoopManifest string
	Fingerprint          string
	Target               NodePlatform
	// VrooliBootstrapOnly is true for Darwin artifacts built on a non-Darwin
	// control plane. Such an artifact may only run the bootstrap-only setup
	// phase; the node must replace it with a native CGO-enabled build before
	// pairing the agent or accepting jobs.
	VrooliBootstrapOnly bool
}

// files returns the complete prebuilt node bundle file set in one stable order
// shared by transfer validation and cache persistence.
func (a PrebuiltArtifacts) files() []string {
	files := []string{
		a.Vrooli, a.VrooliSidecar,
		a.BridgeCLI, a.BridgeSidecar,
		a.Agent, a.AgentSidecar,
		a.Watchdog, a.AutohealLoop, a.AutohealLoopManifest,
	}
	if a.WindowsCompanion != "" {
		files = append(files, a.WindowsCompanion, a.WindowsCompanion+nodebundle.SidecarSuffix)
	}
	return files
}

// ArtifactBuilder cross-compiles the exact live tree for one detected node
// platform. Production invokes the project-level vrooli-dist command for the
// Vrooli executable, keeping the release and bridge consumers on one primitive.
type ArtifactBuilder interface {
	Build(ctx context.Context, p ArtifactBuildParams) (PrebuiltArtifacts, error)
}

// ArtifactPushParams transfers one completed bundle over the established SSH
// channel. The driver chooses a private, unique remote staging directory.
type ArtifactPushParams struct {
	Conn      Conn
	Artifacts PrebuiltArtifacts
}

// RemoteArtifacts are the node-side paths bootstrap receives as its prebuilt
// intake flags.
type RemoteArtifacts struct {
	Vrooli               string
	BridgeCLI            string
	Agent                string
	Watchdog             string
	AutohealLoop         string
	AutohealLoopManifest string
}

// SSHDriver is the SSH-capability seam: establish passwordless SSH, copy the
// bootstrap script to the node, ship the control plane's working tree (working-
// tree mode), and run the bootstrap while streaming its VBOOTSTRAP markers back.
// Production wraps internal/onboard/ssh; unit tests fake it.
type SSHDriver interface {
	// FirstTouch establishes working passwordless SSH to the host (generate key,
	// copy it with the password, retest) and returns the key-authenticated Conn.
	// The password is zeroed by the driver.
	FirstTouch(ctx context.Context, p FirstTouchParams) (Conn, error)

	// VerifyKey performs a key-only SSH check using the exact connection selected
	// by FirstTouch. The durable onboarding operation calls this after bootstrap
	// and pairing, so success proves trust survived the complete operation rather
	// than only the initial key copy.
	VerifyKey(ctx context.Context, conn Conn) (Conn, error)

	// PushScript copies the platform-appropriate bootstrap script to the node
	// and returns the remote path it landed at.
	PushScript(ctx context.Context, conn Conn, target NodePlatform) (remotePath string, err error)

	// SyncTree ships the control plane's working tree to the node's DestDir over
	// the established SSH channel (tar-over-ssh). Only called in working-tree
	// source mode. It returns the number of bytes transferred.
	SyncTree(ctx context.Context, p SyncParams) (SyncResult, error)

	// SendApp puts the package in archive in the place of the app's folder
	// under treeDir on the node.
	SendApp(ctx context.Context, conn Conn, target NodePlatform, app, archive, treeDir string) error

	// DetectPlatform resolves the one GOOS/GOARCH pair to cross-compile. It is
	// called only after passwordless SSH is established.
	DetectPlatform(ctx context.Context, conn Conn) (NodePlatform, error)

	// PushArtifacts stages the executables and their freshness sidecars in a
	// private node-side directory and returns their executable paths.
	PushArtifacts(ctx context.Context, p ArtifactPushParams) (RemoteArtifacts, error)

	// BuiltFrom asks the staged vrooli whether it was built from exactly the
	// files this ship delivered to treeDir over there. Only those files count:
	// the computer keeps generated and local work of its own beside them, and
	// the program was not built from that.
	BuiltFrom(ctx context.Context, conn Conn, target NodePlatform, vrooli, treeDir string, files []string) (bool, error)

	// DiscardArtifacts removes a staged set that will not be used.
	DiscardArtifacts(ctx context.Context, conn Conn, target NodePlatform, staged RemoteArtifacts) error

	// RunBootstrap runs the bootstrap script remotely, injecting the pairing code
	// over stdin, and invokes onMarker for every parsed VBOOTSTRAP stdout marker
	// as it streams. It returns once the script exits.
	RunBootstrap(ctx context.Context, p RunParams, onMarker func(Marker)) (BootstrapResult, error)

	// RunNodeCLI runs the node's installed vrooli CLI with typed args over the
	// verified key-only connection. Any secret rides stdin only; args and the
	// logged command string never carry one. A non-zero remote exit is reported
	// in the result, not as an error.
	RunNodeCLI(ctx context.Context, conn Conn, platform NodePlatform, args []string, stdin []byte) (NodeCommandResult, error)
}

// NodeCommandResult is one node CLI invocation's outcome.
type NodeCommandResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// WorkingTreeSnapshot is the control plane's local working tree at ship time: the
// base commit it sits on, a deterministic content digest, the repo root, and the
// exact file list to ship. Empty Files with a valid BaseHEAD is a clean checkout
// at that commit (nothing uncommitted); the ship still happens so the node builds
// from exactly what the operator has locally.
type WorkingTreeSnapshot struct {
	// BaseHEAD is the control plane's HEAD commit the tree sits on.
	BaseHEAD string
	// BaseBranch is the control plane's current branch ("" when detached).
	BaseBranch string
	// Digest is a deterministic hash over the file list + per-file content, so
	// re-shipping changed work is detectable (it re-keys the node's setup sentinel).
	Digest string
	// RepoDir is the copy of the control plane's checkout that the Files are
	// relative to. Nothing changes in it until the snapshot is released.
	RepoDir string
	// GitDir is where Git keeps the history of the checkout; the copy has none.
	GitDir string
	// Files are the repo-relative paths to ship (see shipPolicy).
	Files []string
	// Held are the files that stay here because they can hold a secret.
	Held []string
	// Entries maps each file to a fingerprint of its kind, executable bit, and
	// content, so the next ship can send only what changed.
	Entries map[string]string
}

// WorkingTreeSource snapshots the control plane's local working tree for a
// working-tree-mode ship. Production (worktree.go) drives git + the filesystem;
// unit tests fake it.
type WorkingTreeSource interface {
	// Snapshot copies the control plane's working tree and computes its base HEAD
	// and content digest. It never changes the checkout. The copy stays as it is
	// until release is called. An explicit desktop target requests the minimal
	// native build inputs.
	Snapshot(ctx context.Context, desktop *NodePlatform) (snapshot WorkingTreeSnapshot, release func(), err error)
}

// PinnedTreeSource is the optional capability that materializes a clean tree at
// an exact target commit for control-plane prebuilds. Pinned onboarding uses it
// to transfer prebuilt node binaries like working-tree mode does; when a source
// implementation cannot provide the commit, pinned onboarding falls back to the
// node building from source (or fails if the selected setup profile requires
// prebuilt binaries).
type PinnedTreeSource interface {
	// Materialize checks out revision into a temporary clean tree and returns its
	// directory plus a cleanup function. It must not mutate the control-plane
	// checkout's working tree.
	Materialize(ctx context.Context, revision string) (dir string, cleanup func(), err error)
}

// NodeRevisionRecorder writes a node's provenance revision after onboarding
// verifies it ONLINE, so `nodes list` / node detail / the fleet UI render what
// the node was actually brought to — a pinned commit, or a "<base>+dirty" marker
// for a working-tree node. Production wraps the registry service's Update; unit
// tests fake it. A recording failure never fails onboarding (the node is already
// paired and online) — it is logged and the op still succeeds.
type NodeRevisionRecorder interface {
	RecordRevision(ctx context.Context, nodeID, revision string) error
}

// RevisionResolver defaults, validates, and preflights the onboarding target
// revision before an op is dispatched. An empty or "@cp" request resolves to the
// control plane's current commit; any other value passes through after a
// metacharacter validation and a remote push-check (so a commit the node could
// never fetch is refused loudly here). Production wires api/internal/cprev;
// unit tests inject a deterministic fake; Start fails closed when unset.
type RevisionResolver interface {
	Resolve(ctx context.Context, requested string) (string, error)

	// ResolveWorkingTree is the working-tree-mode variant: it defaults (empty/"@cp"
	// → the control plane's commit) and metacharacter-validates the base revision
	// but SKIPS the pushed preflight — the tree is shipped over SSH, not fetched, so
	// an unpushed base commit is expected and must not hard-fail. Pinned mode keeps
	// Resolve (ErrNotPushed stays a hard failure); only working-tree mode bypasses.
	ResolveWorkingTree(ctx context.Context, requested string) (string, error)
}

// IssueParams is the server-side pairing-code request.
type IssueParams struct {
	NodeName string
	Scopes   []string
	// CorrelationID is the opaque durable attempt/op identity. Pairing persists
	// it before Registry creation so a later bootstrap failure is recoverable.
	CorrelationID string
}

// CodeIssuer is the pairing seam: mint a single-use pairing code server-side so
// the operator never handles one. Production wraps internal/pairing.Service.
// The returned code is an owned []byte the orchestrator zeroes after injecting
// it; it is never persisted or logged.
type CodeIssuer interface {
	Issue(ctx context.Context, p IssueParams) (code []byte, err error)
}

// EnrollmentResolver provides the Node produced by a durable pairing
// correlation. It replaces free-text UUID extraction from bootstrap output.
type EnrollmentResolver interface {
	ResolveEnrollment(context.Context, string) (nodeID string, paired bool, err error)
}

type EnrollmentResolverFunc func(context.Context, string) (string, bool, error)

func (f EnrollmentResolverFunc) ResolveEnrollment(ctx context.Context, correlationID string) (string, bool, error) {
	return f(ctx, correlationID)
}

// MachineLinker writes immutable Machine Node lineage after pairing resolves.
// It receives only opaque identifiers; no locator/name matching is permitted.
type MachineLinker interface {
	LinkCorrelatedNode(context.Context, string, string) error
	RecordCorrelatedTrust(context.Context, string, Conn) error
}

// ConfigurationRecorder is an optional adapter capability on MachineLinker for
// pairing-only callers without a Machine record. Production records applied
// profile evidence after remote readiness succeeds.
type ConfigurationRecorder interface {
	RecordConfigurationOutcome(context.Context, string, string, string, []string, time.Time) error
}

// OnlineConfirmer is the presence read seam: confirm a freshly-onboarded node is
// ONLINE in the fleet (holds a live dial-out channel) with its control-plane key
// pinned. Production wraps the presence hub + the credential store. It blocks up
// to timeout, returning online=false (no error) if the node never appears.
type OnlineConfirmer interface {
	ConfirmOnline(ctx context.Context, nodeID string, timeout time.Duration) (online bool, err error)
}

// ProtectionProvisioner is the narrow bridge from onboarding to the cleanup
// domain. It owns the typed helper dispatch and waits for the durable result;
// onboarding only records the named step and never learns how host cleanup is
// implemented.
type ProtectionProvisioner interface {
	ProvisionProtection(context.Context, ProtectionInput) (status, operationID, detail string, err error)
}

// ReturnPath is the way from a server back to this Bridge over Bridge's SSH
// connection to it (ssh reachability mode).
type ReturnPath interface {
	// Carry holds it open for one onboarding; release ends that hold.
	Carry(ctx context.Context, machineID string, conn Conn) (release func(), err error)
	// Keep holds it open for the paired machine from then on.
	Keep(ctx context.Context, machineID, correlationID string) error
}
