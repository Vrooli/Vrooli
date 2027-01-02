// Package setupprivilege owns the narrowly typed privileged executor used by
// the main setup flow. Requests never contain an executable path or argv.
package setupprivilege

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/internal/apparmorprofiles"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	hosthardening "github.com/vrooli/vrooli/internal/safeguards/host-hardening"
	"github.com/vrooli/vrooli/internal/safeguards/observabilityinstall"
)

const (
	protocolVersion = 1
	maxOutputBytes  = 512 << 10
	maxRequestBytes = 1 << 20
)

var (
	packageToken         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+_.:@-]*$`)
	aptCodename          = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)
	assetToken           = regexp.MustCompile(`^[a-f0-9]{32}$`)
	sha256Token          = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	fingerprint          = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
	logVolumeSizePattern = regexp.MustCompile(`^[0-9]+[kMG]?$`)
)

func validA2StageToken(token string) bool { return assetToken.MatchString(token) }

func validateA2AssetReceipt(r A2AssetReceipt) error {
	if !fingerprint.MatchString(r.ChecksumFingerprint) || !sha256Token.MatchString(r.ChecksumFileSHA256) || !sha256Token.MatchString(r.SignatureFileSHA256) {
		return errors.New("A2 asset receipt requires verified checksum fingerprints and SHA-256 digests")
	}
	if r.DestinationDevice == 0 || r.StagingDevice == 0 || r.FreeBytesBefore < 120_000_000_000 || r.StagingFreeBytes == 0 ||
		r.ReserveBytes < 120_000_000_000 || r.GrowthLimitBytes == 0 || r.GrowthLimitBytes > 25_000_000_000 || r.HostToolGrowthBytes > r.GrowthLimitBytes {
		return errors.New("A2 asset receipt contains invalid filesystem or capacity measurements")
	}
	return nil
}

type request struct {
	Version             int                                 `json:"version"`
	Kind                string                              `json:"kind"`
	Manager             string                              `json:"manager,omitempty"`
	Package             string                              `json:"package,omitempty"`
	Repository          string                              `json:"repository,omitempty"`
	KeyData             []byte                              `json:"key_data,omitempty"`
	SourceLine          string                              `json:"source_line,omitempty"`
	RepoRoot            string                              `json:"repo_root,omitempty"`
	Tools               []string                            `json:"tools,omitempty"`
	Safeguards          []string                            `json:"safeguards,omitempty"`
	ProfileID           string                              `json:"profile_id,omitempty"`
	ClockSyncMethod     hostreqkit.ClockSyncMethod          `json:"clock_sync_method,omitempty"`
	LogVolumeBounds     *hostreqkit.LogVolumeBoundsSettings `json:"log_volume_bounds,omitempty"`
	HostHardening       *hostreqkit.HostHardeningPolicy     `json:"host_hardening,omitempty"`
	ObservabilityTarget observabilityinstall.Target         `json:"observability_target,omitempty"`
	TargetUser          string                              `json:"target_user,omitempty"`
	Retention           int                                 `json:"retain_vmcores,omitempty"`
	AssetStageToken     string                              `json:"asset_stage_token,omitempty"`
	A2AssetReceipt      *A2AssetReceipt                     `json:"a2_asset_receipt,omitempty"`
}

// RemoteSessionProtectionSession exposes the one fixed safeguard operation
// available during main setup.
type RemoteSessionProtectionSession interface {
	ApplyRemoteSessionProtection(context.Context) error
}

// A2AssetReceipt contains only measured and verified metadata for the one
// approved A2 asset set. The worker derives all paths, image records, and
// receipt bytes from this structure; callers cannot supply commands or paths.
type A2AssetReceipt struct {
	ChecksumFingerprint string `json:"checksum_fingerprint"`
	ChecksumFileSHA256  string `json:"checksum_file_sha256"`
	SignatureFileSHA256 string `json:"signature_file_sha256"`
	DestinationDevice   uint64 `json:"destination_device_id"`
	StagingDevice       uint64 `json:"staging_device_id"`
	FreeBytesBefore     uint64 `json:"free_bytes_before"`
	StagingFreeBytes    uint64 `json:"staging_free_bytes_before"`
	HostToolGrowthBytes uint64 `json:"host_tool_growth_bytes"`
	ReserveBytes        uint64 `json:"reserve_bytes"`
	GrowthLimitBytes    uint64 `json:"growth_limit_bytes"`
}

// A2AssetCommitSession is the narrow session operation used by setup's asset
// owner. A stage token identifies a private staging directory; it is not a path.
type A2AssetCommitSession interface {
	CommitA2Assets(context.Context, string, A2AssetReceipt) error
}

type response struct {
	OK              bool                         `json:"ok"`
	Error           string                       `json:"error,omitempty"`
	Stdout          string                       `json:"stdout,omitempty"`
	Stderr          string                       `json:"stderr,omitempty"`
	OutputTruncated bool                         `json:"output_truncated,omitempty"`
	BrokerStatus    *privilegebroker.SetupStatus `json:"broker_status,omitempty"`
	Warning         string                       `json:"warning,omitempty"`
}

// Session starts sudo only when its first supported host change is requested.
// Closing the setup session closes the protocol stream and waits for its child.
type Session struct {
	ctx    context.Context
	bin    string
	stdout io.Writer
	stderr io.Writer

	mu             sync.Mutex
	cmd            *exec.Cmd
	input          io.WriteCloser
	output         *bufio.Reader
	started        bool
	closed         bool
	broken         error
	commandFactory func(context.Context, string) *exec.Cmd
}

func NewSession(ctx context.Context, executable string, stdout, stderr io.Writer) *Session {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Session{ctx: ctx, bin: executable, stdout: stdout, stderr: stderr}
}

func (s *Session) InstallPackage(manager, packageName string) error {
	if _, _, err := packageCommand(manager, packageName); err != nil {
		return err
	}
	_, err := s.call(s.ctx, request{Version: protocolVersion, Kind: "install-package", Manager: manager, Package: packageName}, "privileged package install failed")
	return err
}

func (s *Session) InstallAptRepository(repository string, keyData []byte, sourceLine string) error {
	if err := validateAptRepository(repository, keyData, sourceLine); err != nil {
		return err
	}
	_, err := s.call(s.ctx, request{
		Version: protocolVersion, Kind: "install-apt-repository", Repository: repository,
		KeyData: append([]byte(nil), keyData...), SourceLine: sourceLine,
	}, "install APT repository")
	return err
}

func (s *Session) InstallPrivilegeBroker(ctx context.Context, repoRoot string) (privilegebroker.SetupStatus, error) {
	result, err := s.call(ctx, request{Version: protocolVersion, Kind: "install-privilege-broker", RepoRoot: repoRoot}, "privileged broker installation failed")
	if err != nil {
		return privilegebroker.SetupStatus{}, err
	}
	if result.BrokerStatus == nil || !result.BrokerStatus.Available {
		return privilegebroker.SetupStatus{}, errors.New("privileged broker installation returned no available status")
	}
	return *result.BrokerStatus, nil
}

func (s *Session) InstallOnboardingApplyGrant(tools, safeguards []string) error {
	_, err := s.call(s.ctx, request{
		Version: protocolVersion, Kind: "install-onboarding-apply-grant",
		Tools: append([]string(nil), tools...), Safeguards: append([]string(nil), safeguards...),
	}, "install onboarding apply grant")
	return err
}

func (s *Session) InstallAppArmorProfile(profileID string) error {
	if _, ok := apparmorprofiles.Lookup(profileID); !ok {
		return fmt.Errorf("AppArmor profile %q is not allowed in setup privilege session", profileID)
	}
	_, err := s.call(s.ctx, request{Version: protocolVersion, Kind: "install-apparmor-profile", ProfileID: profileID}, "install AppArmor profile")
	return err
}

func (s *Session) ApplyDNSResolution(ctx context.Context) (string, error) {
	result, err := s.call(ctx, request{Version: protocolVersion, Kind: "apply-dns-resolution"}, "apply DNS resolution safeguard")
	return result.Warning, err
}

func (s *Session) SyncClock(ctx context.Context, method hostreqkit.ClockSyncMethod) error {
	if !method.Valid() {
		return errors.New("unsupported clock synchronization method")
	}
	_, err := s.call(ctx, request{
		Version: protocolVersion, Kind: "sync-clock", ClockSyncMethod: method,
	}, "synchronize system clock")
	return err
}

func (s *Session) ApplyNATProtection(ctx context.Context) error {
	_, err := s.call(ctx, request{Version: protocolVersion, Kind: "apply-nat-protection"}, "apply NAT protection safeguard")
	return err
}

func (s *Session) ApplyLogVolumeBounds(ctx context.Context, settings hostreqkit.LogVolumeBoundsSettings) error {
	_, err := s.call(ctx, request{Version: protocolVersion, Kind: "apply-log-volume-bounds", LogVolumeBounds: &settings}, "apply log-volume bounds safeguard")
	return err
}

func (s *Session) ApplyHostHardening(policy hostreqkit.HostHardeningPolicy) error {
	if err := hosthardening.ValidatePolicy(policy); err != nil {
		return err
	}
	_, err := s.call(s.ctx, request{Version: protocolVersion, Kind: "apply-host-hardening", HostHardening: &policy}, "apply host hardening")
	return err
}

func (s *Session) GrantTPMCredentialAccess() error {
	_, err := s.call(s.ctx, request{Version: protocolVersion, Kind: "grant-tpm-credential-access"}, "grant TPM credential access")
	return err
}

func (s *Session) ApplyRemoteSessionProtection(ctx context.Context) error {
	_, err := s.call(ctx, request{Version: protocolVersion, Kind: "apply-remote-session-protection"}, "apply remote session protection")
	return err
}

func (s *Session) CommitA2Assets(ctx context.Context, stageToken string, receipt A2AssetReceipt) error {
	if !validA2StageToken(stageToken) {
		return errors.New("invalid A2 asset staging token")
	}
	if err := validateA2AssetReceipt(receipt); err != nil {
		return err
	}
	_, err := s.call(ctx, request{Version: protocolVersion, Kind: "commit-a2-assets", AssetStageToken: stageToken, A2AssetReceipt: &receipt}, "commit A2 setup assets")
	return err
}

func (s *Session) InstallObservability(target observabilityinstall.Target, retention int) error {
	if err := observabilityinstall.ValidateSetupRequest(target, retention); err != nil {
		return err
	}
	user := hostreqkit.InvokingUser()
	if user == "" {
		return errors.New("cannot resolve the invoking setup user for observability install")
	}
	_, err := s.call(s.ctx, request{
		Version: protocolVersion, Kind: "install-observability",
		ObservabilityTarget: target, TargetUser: user, Retention: retention,
	}, "install observability service")
	return err
}

func (s *Session) call(ctx context.Context, req request, action string) (response, error) {
	if runtime.GOOS != "linux" {
		return response{}, fmt.Errorf("setup privilege session is unsupported on %s", runtime.GOOS)
	}
	if ctx == nil {
		ctx = s.ctx
	}
	if err := ctx.Err(); err != nil {
		return response{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return response{}, err
	}
	if s.closed {
		return response{}, errors.New("setup privilege session is closed")
	}
	if s.broken != nil {
		return response{}, fmt.Errorf("setup privilege session is unavailable: %w", s.broken)
	}
	if err := s.startLocked(); err != nil {
		s.broken = err
		return response{}, err
	}
	if err := ctx.Err(); err != nil {
		return response{}, s.abortLocked(err)
	}
	stopSignal := context.AfterFunc(ctx, func() {
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Signal(os.Interrupt)
		}
	})
	// This check is the dispatch boundary. Once the request is sent, cancellation
	// interrupts the worker but cannot roll back host changes already applied.
	if err := ctx.Err(); err != nil {
		stopSignal()
		return response{}, s.abortLocked(err)
	}
	result, err := s.exchangeLocked(req)
	stopSignal()
	if ctx.Err() != nil {
		return response{}, s.abortLocked(ctx.Err())
	}
	if err != nil {
		return response{}, err
	}
	if !result.OK {
		return response{}, fmt.Errorf("%s: %s", action, result.Error)
	}
	return result, nil
}

func (s *Session) abortLocked(cause error) error {
	s.broken, s.closed = cause, true
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
	}
	if s.input != nil {
		_ = s.input.Close()
	}
	if s.cmd != nil {
		_ = s.cmd.Wait()
	}
	return cause
}

func (s *Session) exchangeLocked(req request) (response, error) {
	if err := json.NewEncoder(s.input).Encode(req); err != nil {
		s.broken = fmt.Errorf("send setup privilege request: %w", err)
		return response{}, s.broken
	}
	var result response
	if err := json.NewDecoder(s.output).Decode(&result); err != nil {
		s.broken = fmt.Errorf("read setup privilege response: %w", err)
		return response{}, s.broken
	}
	if result.Stdout != "" && s.stdout != nil {
		_, _ = io.WriteString(s.stdout, result.Stdout)
	}
	if result.Stderr != "" && s.stderr != nil {
		_, _ = io.WriteString(s.stderr, result.Stderr)
	}
	if result.OutputTruncated && s.stderr != nil {
		_, _ = io.WriteString(s.stderr, "\n[setup privilege output truncated at 512 KiB]\n")
	}
	return result, nil
}

// AsItIs makes a vrooli run without looking whether its source has changed.
const AsItIs = "VROOLI_LOCAL_REFRESH=0"

// workerCommand is the administrator's side of a session. It is the program the
// caller chose and no other: one that looked for a newer source here would make
// the administrator build it, in a folder that belongs to a person. sudo drops
// the caller's environment, so it is said again behind it.
func workerCommand(program string) []string {
	return sudoArguments("--", "env", AsItIs, program, "__setup-privilege-session")
}

// An unattended join can reach setup with passwordless sudo. A changed policy
// or expired ticket must fail the operation without opening a hidden prompt.
func sudoArguments(args ...string) []string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("VROOLI_NONINTERACTIVE"))) {
	case "1", "true", "yes":
		return append([]string{"-n"}, args...)
	}
	return args
}

// AskPassword lets sudo ask for the password, unless it needs none or still
// knows it, and changes nothing. It runs a command, because "sudo -v" asks for
// a password also where commands need none. The administrator is not asked.
func AskPassword(ctx context.Context, stderr io.Writer) error {
	return askPassword(ctx, os.Geteuid(), stderr)
}

func askPassword(ctx context.Context, user int, stderr io.Writer) error {
	if user == 0 {
		return nil
	}
	command := exec.CommandContext(ctx, "sudo", sudoArguments("--", "env", "true")...)
	command.Stdin, command.Stderr = os.Stdin, stderr
	return command.Run()
}

func (s *Session) startLocked() error {
	if s.started {
		return nil
	}
	if strings.TrimSpace(s.bin) == "" {
		return errors.New("setup privilege session requires the Vrooli executable path")
	}
	var cmd *exec.Cmd
	if s.commandFactory != nil {
		cmd = s.commandFactory(s.ctx, s.bin)
	} else {
		cmd = exec.CommandContext(s.ctx, "sudo", workerCommand(s.bin)...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open setup privilege input: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("open setup privilege output: %w", err)
	}
	cmd.Stderr = s.stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start setup privilege session: %w", err)
	}
	s.cmd, s.input, s.output, s.started = cmd, stdin, bufio.NewReader(stdout), true
	return nil
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if !s.started {
		return nil
	}
	_ = s.input.Close()
	if err := s.cmd.Wait(); err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return fmt.Errorf("close setup privilege session: %w", err)
	}
	return nil
}

// WorkerHandlers binds each fixed worker operation to its owning implementation.
// Nil handlers disable their operation; the request schemas remain fixed.
type WorkerHandlers struct {
	PackageInstall          func(context.Context, string, string, io.Writer, io.Writer) error
	RepositoryInstall       func(context.Context, string, []byte, string) error
	BrokerInstall           func(context.Context, string) (privilegebroker.SetupStatus, error)
	OnboardingApplyGrant    func(context.Context, []string, []string) error
	AppArmorProfile         func(context.Context, string) error
	HostHardening           func(context.Context, hostreqkit.HostHardeningPolicy) error
	ObservabilityInstall    func(context.Context, observabilityinstall.Target, string, int) error
	TPMCredentialAccess     func(context.Context) error
	RemoteSessionProtection func(context.Context) error
	NATProtection           func(context.Context) error
	DNSResolution           func(context.Context) (string, error)
	ClockSync               func(context.Context, hostreqkit.ClockSyncMethod) error
	LogVolumeBounds         func(context.Context, hostreqkit.LogVolumeBoundsSettings) error
	A2AssetCommit           func(context.Context, string, A2AssetReceipt) error
}

// RunWorker is the hidden root-side protocol endpoint. It accepts only fixed
// operation schemas and allowlists; it is not a command proxy. Handlers are
// injectable so protocol behavior can be tested without elevation or mutation.
func RunWorker(input io.Reader, output io.Writer, handlers WorkerHandlers) error {
	return runRootWorker("setup privilege session must run with an elevated token", func(ctx context.Context) error {
		return runWorkerOperations(ctx, input, output, handlers)
	})
}

// RunWorkerWithRemoteSessionProtection runs the setup worker with its fixed
// safeguard handlers supplied by their owning packages.
func RunWorkerWithRemoteSessionProtection(input io.Reader, output io.Writer, handlers WorkerHandlers) error {
	return runRootWorker("setup privilege worker must run as root", func(ctx context.Context) error {
		return runWorkerOperations(ctx, input, output, handlers)
	})
}

func runRootWorker(rootError string, run func(context.Context) error) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("setup privilege session is unsupported on %s", runtime.GOOS)
	}
	if os.Geteuid() != 0 {
		return errors.New(rootError)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return run(ctx)
}

func runWorker(input io.Reader, output io.Writer, handlers WorkerHandlers) error {
	return runWorkerOperations(context.Background(), input, output, handlers)
}

func runWorkerOperations(ctx context.Context, input io.Reader, output io.Writer, handlers WorkerHandlers) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), maxRequestBytes)
	encoder := json.NewEncoder(output)
	for scanner.Scan() {
		var req request
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			return fmt.Errorf("decode setup privilege request: %w", err)
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			return errors.New("setup privilege request must contain exactly one JSON object per line")
		}
		res := response{}
		if req.Version != protocolVersion {
			res.Error = "unsupported setup privilege request"
		} else if err := ctx.Err(); err != nil {
			res.Error = err.Error()
		} else if req.Kind == "install-package" && handlers.PackageInstall != nil {
			if _, _, err := packageCommand(req.Manager, req.Package); err != nil {
				res.Error = err.Error()
			} else {
				out, errOut := &boundedBuffer{}, &boundedBuffer{}
				err := handlers.PackageInstall(ctx, req.Manager, req.Package, out, errOut)
				res.Stdout, res.Stderr = out.String(), errOut.String()
				res.OutputTruncated = out.truncated || errOut.truncated
				if err != nil {
					res.Error = err.Error()
				} else {
					res.OK = true
				}
			}
		} else if req.Kind == "install-apt-repository" && handlers.RepositoryInstall != nil {
			if err := validateAptRepository(req.Repository, req.KeyData, req.SourceLine); err != nil {
				res.Error = err.Error()
			} else if err := handlers.RepositoryInstall(ctx, req.Repository, req.KeyData, req.SourceLine); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-privilege-broker" && strings.TrimSpace(req.RepoRoot) != "" && handlers.BrokerInstall != nil {
			status, err := handlers.BrokerInstall(ctx, req.RepoRoot)
			if err != nil {
				res.Error = err.Error()
			} else {
				res.OK, res.BrokerStatus = status.Available, &status
				if !status.Available {
					res.Error = strings.TrimSpace(status.Reason)
					if res.Error == "" {
						res.Error = "broker installation did not verify availability"
					}
				}
			}
		} else if req.Kind == "install-onboarding-apply-grant" && handlers.OnboardingApplyGrant != nil {
			if err := handlers.OnboardingApplyGrant(ctx, req.Tools, req.Safeguards); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-apparmor-profile" && handlers.AppArmorProfile != nil {
			if !appArmorProfileRequestIsClosed(scanner.Bytes()) {
				res.Error = "AppArmor profile request accepts only profile_id"
			} else if _, ok := apparmorprofiles.Lookup(req.ProfileID); !ok {
				res.Error = "unsupported AppArmor profile"
			} else if err := handlers.AppArmorProfile(ctx, req.ProfileID); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-host-hardening" && handlers.HostHardening != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "host_hardening") || req.HostHardening == nil {
				res.Error = "host hardening request accepts only host_hardening"
			} else if err := hosthardening.ValidatePolicy(*req.HostHardening); err != nil {
				res.Error = err.Error()
			} else if err := handlers.HostHardening(ctx, *req.HostHardening); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-observability" && handlers.ObservabilityInstall != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "observability_target", "target_user", "retain_vmcores") {
				res.Error = "observability install request contains unsupported fields"
			} else if err := observabilityinstall.ValidateSetupRequest(req.ObservabilityTarget, req.Retention); err != nil {
				res.Error = err.Error()
			} else if req.TargetUser == "" || req.TargetUser != hostreqkit.InvokingUser() {
				res.Error = "observability install target must match the invoking setup user"
			} else if err := handlers.ObservabilityInstall(ctx, req.ObservabilityTarget, req.TargetUser, req.Retention); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "grant-tpm-credential-access" && handlers.TPMCredentialAccess != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "TPM credential access request accepts no parameters"
			} else if err := handlers.TPMCredentialAccess(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-remote-session-protection" && handlers.RemoteSessionProtection != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "remote session protection request accepts no parameters"
			} else if err := handlers.RemoteSessionProtection(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-nat-protection" && handlers.NATProtection != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "NAT protection request accepts no parameters"
			} else if err := handlers.NATProtection(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-dns-resolution" && handlers.DNSResolution != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "DNS resolution request accepts no parameters"
			} else if warning, err := handlers.DNSResolution(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
				res.Warning = warning
			}
		} else if req.Kind == "sync-clock" && handlers.ClockSync != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "clock_sync_method") {
				res.Error = "clock synchronization request accepts only clock_sync_method"
			} else if !req.ClockSyncMethod.Valid() {
				res.Error = "unsupported clock synchronization method"
			} else if err := handlers.ClockSync(ctx, req.ClockSyncMethod); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-log-volume-bounds" && handlers.LogVolumeBounds != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "log_volume_bounds") || req.LogVolumeBounds == nil {
				res.Error = "log-volume bounds request accepts only bounded settings"
			} else if !logVolumeBoundsRequestIsClosed(scanner.Bytes()) || !validLogVolumeBoundsSettings(*req.LogVolumeBounds) {
				res.Error = "log-volume bounds settings are outside the supported range"
			} else if err := handlers.LogVolumeBounds(ctx, *req.LogVolumeBounds); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "commit-a2-assets" && handlers.A2AssetCommit != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "asset_stage_token", "a2_asset_receipt") || req.A2AssetReceipt == nil {
				res.Error = "A2 asset commit request accepts only its stage token and receipt metadata"
			} else if err := handlers.A2AssetCommit(ctx, req.AssetStageToken, *req.A2AssetReceipt); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else {
			res.Error = "unsupported setup privilege request"
		}
		if err := encoder.Encode(res); err != nil {
			return fmt.Errorf("write setup privilege response: %w", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read setup privilege request: %w", err)
	}
	return nil
}

func appArmorProfileRequestIsClosed(payload []byte) bool {
	return requestHasOnlyFields(payload, "version", "kind", "profile_id")
}

func requestHasOnlyFields(payload []byte, allowed ...string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return false
	}
	allow := make(map[string]struct{}, len(allowed))
	for _, field := range allowed {
		allow[field] = struct{}{}
	}
	for field := range fields {
		if _, ok := allow[field]; !ok {
			return false
		}
	}
	return true
}

func logVolumeBoundsRequestIsClosed(payload []byte) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return false
	}
	return requestHasOnlyFields(fields["log_volume_bounds"], "max_size", "emergency_multiplier", "rate_limit_interval_seconds", "rate_limit_burst")
}

func validLogVolumeBoundsSettings(settings hostreqkit.LogVolumeBoundsSettings) bool {
	bytes, ok := logVolumeSizeBytes(settings.MaxSize)
	return ok && settings.EmergencyMultiplier >= 2 &&
		bytes <= math.MaxInt64/int64(settings.EmergencyMultiplier) &&
		settings.RateLimitInterval >= 1 && settings.RateLimitBurst >= 100
}

func logVolumeSizeBytes(token string) (int64, bool) {
	if !logVolumeSizePattern.MatchString(token) {
		return 0, false
	}
	unit := int64(1)
	switch token[len(token)-1] {
	case 'k':
		unit = 1 << 10
	case 'M':
		unit = 1 << 20
	case 'G':
		unit = 1 << 30
	}
	digits := strings.TrimRight(token, "kMG")
	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || value <= 0 || value > math.MaxInt64/unit {
		return 0, false
	}
	return value * unit, true
}

type aptRepositorySpec struct {
	keyPath            string
	sourcePath         string
	primaryFingerprint string
}

// Active reports whether setup can reuse its worker without starting sudo.
func (s *Session) Active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started && !s.closed && s.broken == nil
}
