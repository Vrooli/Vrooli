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
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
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
	packageToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+_.:@-]*$`)
	aptCodename  = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)
	assetToken   = regexp.MustCompile(`^[a-f0-9]{32}$`)
	sha256Token  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	fingerprint  = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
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
	Version             int                             `json:"version"`
	Kind                string                          `json:"kind"`
	Manager             string                          `json:"manager,omitempty"`
	Package             string                          `json:"package,omitempty"`
	Repository          string                          `json:"repository,omitempty"`
	KeyData             []byte                          `json:"key_data,omitempty"`
	SourceLine          string                          `json:"source_line,omitempty"`
	RepoRoot            string                          `json:"repo_root,omitempty"`
	Tools               []string                        `json:"tools,omitempty"`
	Safeguards          []string                        `json:"safeguards,omitempty"`
	ProfileID           string                          `json:"profile_id,omitempty"`
	HostHardening       *hostreqkit.HostHardeningPolicy `json:"host_hardening,omitempty"`
	ObservabilityTarget observabilityinstall.Target     `json:"observability_target,omitempty"`
	TargetUser          string                          `json:"target_user,omitempty"`
	Retention           int                             `json:"retain_vmcores,omitempty"`
	AssetStageToken     string                          `json:"asset_stage_token,omitempty"`
	A2AssetReceipt      *A2AssetReceipt                 `json:"a2_asset_receipt,omitempty"`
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
		cmd = exec.CommandContext(s.ctx, "sudo", "--", s.bin, "__setup-privilege-session")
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

// RunWorker is the hidden root-side protocol endpoint. It accepts only fixed
// operation schemas and allowlists; it is not a command proxy. Operation
// callbacks are injectable so protocol behavior can be tested without
// elevation or host mutation.
func RunWorker(input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, runA2Assets ...func(context.Context, string, A2AssetReceipt) error) error {
	return runRootWorker("setup privilege session must run with an elevated token", func(ctx context.Context) error {
		return runWorkerOperations(ctx, input, output, runPackage, runRepository, runBroker, runOnboardingGrant, runAppArmor, runHostHardening, runObservability, runTPMGrant, nil, runA2Assets...)
	})
}

// RunWorkerWithRemoteSessionProtection includes fixed safeguard operations
// whose root-side implementations are supplied by their owning packages.
func RunWorkerWithRemoteSessionProtection(input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, runRemoteSessionProtection func(context.Context) error, runDNSResolution func(context.Context) (string, error), runA2Assets ...func(context.Context, string, A2AssetReceipt) error) error {
	return runRootWorker("setup privilege worker must run as root", func(ctx context.Context) error {
		return runWorkerOperationsWithDNS(ctx, input, output, runPackage, runRepository, runBroker, runOnboardingGrant, runAppArmor, runHostHardening, runObservability, runTPMGrant, runRemoteSessionProtection, runDNSResolution, runA2Assets...)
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

func runWorker(input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, assetHandlers ...func(context.Context, string, A2AssetReceipt) error) error {
	return runWorkerOperations(context.Background(), input, output, runPackage, runRepository, runBroker, runOnboardingGrant, runAppArmor, runHostHardening, runObservability, runTPMGrant, nil, assetHandlers...)
}

func runWorkerContext(ctx context.Context, input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, assetHandlers ...func(context.Context, string, A2AssetReceipt) error) error {
	return runWorkerOperations(ctx, input, output, runPackage, runRepository, runBroker, runOnboardingGrant, runAppArmor, runHostHardening, runObservability, runTPMGrant, nil, assetHandlers...)
}

func runWorkerOperations(ctx context.Context, input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, runRemoteSessionProtection func(context.Context) error, assetHandlers ...func(context.Context, string, A2AssetReceipt) error) error {
	return runWorkerOperationsWithDNS(ctx, input, output, runPackage, runRepository, runBroker, runOnboardingGrant, runAppArmor, runHostHardening, runObservability, runTPMGrant, runRemoteSessionProtection, nil, assetHandlers...)
}

func runWorkerOperationsWithDNS(ctx context.Context, input io.Reader, output io.Writer, runPackage func(context.Context, string, string, io.Writer, io.Writer) error, runRepository func(context.Context, string, []byte, string) error, runBroker func(context.Context, string) (privilegebroker.SetupStatus, error), runOnboardingGrant func(context.Context, []string, []string) error, runAppArmor func(context.Context, string) error, runHostHardening func(context.Context, hostreqkit.HostHardeningPolicy) error, runObservability func(context.Context, observabilityinstall.Target, string, int) error, runTPMGrant func(context.Context) error, runRemoteSessionProtection func(context.Context) error, runDNSResolution func(context.Context) (string, error), assetHandlers ...func(context.Context, string, A2AssetReceipt) error) error {
	var runA2Assets func(context.Context, string, A2AssetReceipt) error
	if len(assetHandlers) > 0 {
		runA2Assets = assetHandlers[0]
	}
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
		} else if req.Kind == "install-package" {
			if _, _, err := packageCommand(req.Manager, req.Package); err != nil {
				res.Error = err.Error()
			} else {
				out, errOut := &boundedBuffer{}, &boundedBuffer{}
				err := runPackage(ctx, req.Manager, req.Package, out, errOut)
				res.Stdout, res.Stderr = out.String(), errOut.String()
				res.OutputTruncated = out.truncated || errOut.truncated
				if err != nil {
					res.Error = err.Error()
				} else {
					res.OK = true
				}
			}
		} else if req.Kind == "install-apt-repository" && runRepository != nil {
			if err := validateAptRepository(req.Repository, req.KeyData, req.SourceLine); err != nil {
				res.Error = err.Error()
			} else if err := runRepository(ctx, req.Repository, req.KeyData, req.SourceLine); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-privilege-broker" && strings.TrimSpace(req.RepoRoot) != "" && runBroker != nil {
			status, err := runBroker(ctx, req.RepoRoot)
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
		} else if req.Kind == "install-onboarding-apply-grant" && runOnboardingGrant != nil {
			if err := runOnboardingGrant(ctx, req.Tools, req.Safeguards); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-apparmor-profile" && runAppArmor != nil {
			if !appArmorProfileRequestIsClosed(scanner.Bytes()) {
				res.Error = "AppArmor profile request accepts only profile_id"
			} else if _, ok := apparmorprofiles.Lookup(req.ProfileID); !ok {
				res.Error = "unsupported AppArmor profile"
			} else if err := runAppArmor(ctx, req.ProfileID); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-host-hardening" && runHostHardening != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "host_hardening") || req.HostHardening == nil {
				res.Error = "host hardening request accepts only host_hardening"
			} else if err := hosthardening.ValidatePolicy(*req.HostHardening); err != nil {
				res.Error = err.Error()
			} else if err := runHostHardening(ctx, *req.HostHardening); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "install-observability" && runObservability != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "observability_target", "target_user", "retain_vmcores") {
				res.Error = "observability install request contains unsupported fields"
			} else if err := observabilityinstall.ValidateSetupRequest(req.ObservabilityTarget, req.Retention); err != nil {
				res.Error = err.Error()
			} else if req.TargetUser == "" || req.TargetUser != hostreqkit.InvokingUser() {
				res.Error = "observability install target must match the invoking setup user"
			} else if err := runObservability(ctx, req.ObservabilityTarget, req.TargetUser, req.Retention); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "grant-tpm-credential-access" && runTPMGrant != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "TPM credential access request accepts no parameters"
			} else if err := runTPMGrant(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-remote-session-protection" && runRemoteSessionProtection != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "remote session protection request accepts no parameters"
			} else if err := runRemoteSessionProtection(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		} else if req.Kind == "apply-dns-resolution" && runDNSResolution != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind") {
				res.Error = "DNS resolution request accepts no parameters"
			} else if warning, err := runDNSResolution(ctx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
				res.Warning = warning
			}
		} else if req.Kind == "commit-a2-assets" && runA2Assets != nil {
			if !requestHasOnlyFields(scanner.Bytes(), "version", "kind", "asset_stage_token", "a2_asset_receipt") || req.A2AssetReceipt == nil {
				res.Error = "A2 asset commit request accepts only its stage token and receipt metadata"
			} else if err := runA2Assets(ctx, req.AssetStageToken, *req.A2AssetReceipt); err != nil {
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

type aptRepositorySpec struct {
	keyPath            string
	sourcePath         string
	primaryFingerprint string
}
