package onboard

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"

	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
	"vrooli-bridge/internal/onboard/ssh"
	"vrooli-bridge/internal/onboarding"
)

// syncDestMarker prefixes the single stdout line the remote sync command emits to
// report the concrete directory the tree landed in (the operator's DestDir, or the
// node-resolved default). The driver parses it back to fill ResolvedDestDir.
const syncDestMarker = "VBSYNCDEST="

// sshDriver is the production SSHDriver: it drives the phase-1 SSH capability
// (first touch), stages the bootstrap script with SCP, and runs it remotely
// while streaming its VBOOTSTRAP markers. It is the single place the onboard
// domain reaches the ssh package.
type sshDriver struct {
	svc        *ssh.Service
	scriptPath string
	scpRunner  ssh.SCPRunner
	// stream overrides svc.RunStreaming (tests run the remote commands locally).
	stream func(ctx context.Context, cfg ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error)
	// shipRecords overrides the control-plane record of past working-tree ships.
	shipRecords shipRecordStore
}

func (d *sshDriver) runStreaming(ctx context.Context, cfg ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
	if d.stream != nil {
		return d.stream(ctx, cfg, command, opts)
	}
	return d.svc.RunStreaming(ctx, cfg, command, opts)
}

// shipRecordStore returns where past ships are recorded: beside the Bridge SSH
// keys, which are already per-control-plane and owner-only. Without a state
// directory every ship is a full one and nothing is deleted.
func (d *sshDriver) shipRecordStore() shipRecordStore {
	if d.shipRecords != nil {
		return d.shipRecords
	}
	dir, err := ssh.ResolveStateDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return nil
	}
	return fileShipRecordStore{dir: filepath.Join(dir, "ship-records")}
}

// NewSSHDriver constructs the production SSHDriver over an ssh.Service and the
// local path to the bootstrap script that gets copied to each node.
func NewSSHDriver(svc *ssh.Service, scriptPath string) SSHDriver {
	return &sshDriver{svc: svc, scriptPath: scriptPath, scpRunner: ssh.ExecSCPRunner{}}
}

var _ SSHDriver = (*sshDriver)(nil)

func (d *sshDriver) FirstTouch(ctx context.Context, p FirstTouchParams) (Conn, error) {
	res, err := d.svc.FirstTouch(ctx, ssh.FirstTouchRequest{
		Host: p.Host, Port: p.Port, User: p.User, Password: p.Password, KeyName: p.KeyName,
		ProvisionSudo: p.ProvisionSudo,
	})
	if err != nil {
		return Conn{}, err
	}
	if !res.OK {
		detail := res.Message
		// Surface the raw underlying cause (never credential material) so the op step
		// detail is actionable instead of the generic category alone.
		if h := strings.TrimSpace(res.Hint); h != "" && h != res.Message {
			detail = res.Message + ": " + h
		}
		return Conn{}, fmt.Errorf("passwordless SSH not established: %s", detail)
	}
	return Conn{Host: res.Host, Port: res.Port, User: res.User, KeyPath: res.KeyPath, ClientKeyRef: "ssh-key://" + filepath.Base(res.KeyPath), ClientKeyFingerprint: res.Fingerprint, HostKeyFingerprint: res.HostKeyFingerprint, SudoState: string(res.SudoState)}, nil
}

func (d *sshDriver) VerifyKey(ctx context.Context, conn Conn) (Conn, error) {
	res := d.svc.TestConnection(ctx, ssh.TestConnectionRequest{
		Host:    conn.Host,
		Port:    conn.Port,
		User:    conn.User,
		KeyPath: conn.KeyPath,
	})
	if !res.OK {
		detail := res.Message
		if h := strings.TrimSpace(res.Hint); h != "" && h != res.Message {
			detail += ": " + h
		}
		return Conn{}, fmt.Errorf("final key-only SSH verification failed: %s", detail)
	}
	verified := conn
	if res.Fingerprint != "" {
		verified.HostKeyFingerprint = res.Fingerprint
	}
	return verified, nil
}

func (d *sshDriver) PushScript(ctx context.Context, conn Conn, target NodePlatform) (string, error) {
	cfg := d.config(conn)
	scriptPath := d.scriptPath
	if target.OS == "windows" {
		scriptPath = filepath.Join(filepath.Dir(d.scriptPath), "bootstrap.ps1")
	}
	if _, err := os.Stat(scriptPath); err != nil {
		return "", fmt.Errorf("platform bootstrap script %q is unavailable: %w", scriptPath, err)
	}
	remotePath, err := remoteScriptPath(target.OS)
	if err != nil {
		return "", err
	}
	if err := d.scpRunner.Copy(ctx, cfg, scriptPath, remotePath, ssh.DefaultSCPOptions()); err != nil {
		return "", err
	}
	return remotePath, nil
}

// ProbeEndpoint performs the authoritative remote admission test. curl's
// failure codes preserve DNS/TCP/TLS/timeout distinctions without attempting
// to parse pairing prose; the only successful result is an actual /health HTTP
// response from the exact endpoint. Windows OpenSSH commonly runs cmd.exe or
// PowerShell as its default shell, so a POSIX probe that returns no evidence
// falls back to the PowerShell probe instead of reporting a false block.
func (d *sshDriver) ProbeEndpoint(ctx context.Context, conn Conn, endpoint string) (AdmissionResult, error) {
	cfg := d.config(conn)
	const marker = "VBADMISSION="
	command, commandErr := admissionProbeCommand(endpoint, marker)
	if commandErr != nil {
		return AdmissionResult{Endpoint: endpoint, Category: AdmissionEndpointInvalid, Detail: commandErr.Error(), Retryable: false}, commandErr
	}
	started := time.Now()
	line, err := d.runAdmissionProbe(ctx, cfg, command, marker)
	if line == "" {
		if windowsCommand, windowsErr := windowsAdmissionProbeCommand(endpoint, marker); windowsErr == nil {
			if windowsLine, windowsRunErr := d.runAdmissionProbe(ctx, cfg, windowsCommand, marker); windowsLine != "" {
				line = windowsLine
				err = windowsRunErr
			} else if err == nil {
				err = windowsRunErr
			}
		}
	}
	result := AdmissionResult{Endpoint: endpoint, Duration: time.Since(started), Retryable: true}
	if err != nil || line == "" {
		result.Category, result.Detail = AdmissionControlPlaneUnreachable, "remote admission probe could not complete"
		if err != nil {
			result.Detail += ": " + err.Error()
		}
		return result, err
	}
	parts := strings.SplitN(line, "|", 3)
	if len(parts) != 3 {
		result.Category, result.Detail = AdmissionControlPlaneUnreachable, "remote admission probe returned malformed evidence"
		return result, nil
	}
	result.SourceIP, result.Detail = strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	switch parts[0] {
	case "passed":
		result.Category, result.Retryable = AdmissionPassed, false
	case "dns":
		result.Category = AdmissionNameUnresolvable
	case "http":
		result.Category = AdmissionControlPlaneUnhealthy
	default:
		result.Category = AdmissionControlPlaneUnreachable
	}
	return result, nil
}

func (d *sshDriver) runAdmissionProbe(ctx context.Context, cfg ssh.ConnectionConfig, command, marker string) (string, error) {
	var line string
	res, err := d.runStreaming(ctx, cfg, command, ssh.StreamOptions{Run: admissionRunOptions(), OnStdoutLine: func(v string) {
		if strings.HasPrefix(v, marker) {
			line = strings.TrimPrefix(v, marker)
		}
	}})
	if err != nil {
		return line, err
	}
	if res.ExitCode != 0 && line == "" {
		return line, fmt.Errorf("admission probe exited %d", res.ExitCode)
	}
	return line, nil
}

// admissionProbeCommand deliberately derives src from the candidate's route to
// the Bridge endpoint. SSH_CONNECTION instead describes the Bridge SSH client,
// which is the wrong address for an inbound UFW rule on the Bridge host.
func admissionProbeCommand(endpoint, marker string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid candidate-admission endpoint %q", endpoint)
	}
	command := "host=" + shellQuote(u.Hostname()) + "; " +
		"src=''; if command -v ip >/dev/null 2>&1; then src=$(ip route get \"$host\" 2>/dev/null | awk '{for (i=1;i<=NF;i++) if ($i == \"src\") {print $(i+1); exit}}'); " +
		"elif command -v route >/dev/null 2>&1 && command -v ipconfig >/dev/null 2>&1; then iface=$(route -n get \"$host\" 2>/dev/null | awk '/interface:/{print $2; exit}'); [ -z \"$iface\" ] || src=$(ipconfig getifaddr \"$iface\" 2>/dev/null); fi; " +
		"url=" + shellQuote(strings.TrimRight(endpoint, "/")+"/health") + "; " +
		"if ! command -v curl >/dev/null 2>&1; then printf '" + marker + "unreachable|%s|curl-unavailable\\n' \"$src\"; exit 0; fi; " +
		"curl -fsS --connect-timeout 5 --max-time 12 -o /dev/null \"$url\"; rc=$?; " +
		"case $rc in 0) cat=passed;;6) cat=dns;;7) cat=tcp;;28) cat=timeout;;35|51|60) cat=tls;;22) cat=http;;*) cat=unreachable;; esac; " +
		"printf '" + marker + "%s|%s|curl-exit-%s\\n' \"$cat\" \"$src\" \"$rc\""
	return command, nil
}

// windowsAdmissionProbeCommand is the native Windows counterpart. It derives
// the route-selected source address with a connected UDP socket (no packets),
// then classifies curl.exe's exit code exactly like the POSIX probe.
func windowsAdmissionProbeCommand(endpoint, marker string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid candidate-admission endpoint %q", endpoint)
	}
	healthURL := strings.TrimRight(endpoint, "/") + "/health"
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, convErr := strconv.Atoi(port)
	if convErr != nil || portNumber < 1 || portNumber > 65535 {
		return "", fmt.Errorf("invalid candidate-admission endpoint port %q", port)
	}
	literalHealth := windowsPowerShellLiteral(healthURL)
	literalHost := windowsPowerShellLiteral(u.Hostname())
	literalMarker := windowsPowerShellLiteral(marker)
	script := `$ErrorActionPreference='SilentlyContinue'; ` +
		`$src=''; try { $s=New-Object System.Net.Sockets.Socket([System.Net.Sockets.AddressFamily]::InterNetwork,[System.Net.Sockets.SocketType]::Dgram,[System.Net.Sockets.ProtocolType]::Udp); ` +
		`$s.Connect('` + literalHost + `',` + port + `); $src=$s.LocalEndPoint.Address.IPAddressToString; $s.Close() } catch {}; ` +
		`$marker='` + literalMarker + `'; $curl=Get-Command curl.exe -ErrorAction SilentlyContinue; ` +
		`if(-not $curl){ Write-Output ($marker+'unreachable|'+$src+'|curl-unavailable'); exit 0 }; ` +
		`& $curl.Source -fsS --connect-timeout 5 --max-time 12 -o NUL '` + literalHealth + `'; ` +
		`$rc=$LASTEXITCODE; switch($rc){ 0 {$cat='passed'} 6 {$cat='dns'} 7 {$cat='tcp'} 28 {$cat='timeout'} 35 {$cat='tls'} 51 {$cat='tls'} 60 {$cat='tls'} 22 {$cat='http'} default {$cat='unreachable'} }; ` +
		`Write-Output ($marker+$cat+'|'+$src+'|curl-exit-'+$rc)`
	return `powershell.exe -NoProfile -NonInteractive -Command "` + strings.ReplaceAll(script, `"`, `\"`) + `"`, nil
}

func admissionRunOptions() ssh.RunOptions {
	o := shortRunOptions()
	o.CommandTimeout, o.MaxOutputBytes = 20*time.Second, 8*1024
	return o
}

// shortRunOptions allows the SSH client to reuse the bridge-owned control
// socket for the many bounded setup probes. Long-lived streaming operations use
// syncRunOptions/bootstrapRunOptions instead because a background master can
// delay EOF for those streams.
func shortRunOptions() ssh.RunOptions {
	o := ssh.DefaultRunOptions()
	o.CommandTimeout = 30 * time.Second
	return o
}

// SyncTree updates the node's checkout in place from the control plane's
// working tree (see tree_delta.go): it probes the destination, deletes files a
// previous ship delivered that the snapshot dropped, streams a tar of the files
// that changed, and records the completed ship on both sides. Paths the node
// owns — gitignored data, build output, .git — are never touched. Filenames
// with spaces or newlines survive because tar encodes names and deletions are
// NUL-separated; nothing is shell-word-split.
func (d *sshDriver) SyncTree(ctx context.Context, p SyncParams) (SyncResult, error) {
	cfg := d.config(p.Conn)
	targetOS := p.Platform.OS

	var dest, nodeDigest string
	probe, err := d.runStreaming(ctx, cfg, buildTreeProbeCommand(p.DestDir, targetOS), ssh.StreamOptions{
		Run: syncRunOptions(),
		OnStdoutLine: func(line string) {
			line = strings.TrimSpace(line)
			if v, ok := strings.CutPrefix(line, syncDestMarker); ok {
				dest = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, syncDigestMarker); ok {
				nodeDigest = strings.TrimSpace(v)
			}
		},
	})
	if err != nil {
		return SyncResult{}, err
	}
	if probe.ExitCode != 0 {
		return SyncResult{}, fmt.Errorf("remote checkout probe failed (exit %d): %s", probe.ExitCode, probe.Stderr)
	}
	if dest == "" || !validRemotePath(dest, targetOS) {
		return SyncResult{}, fmt.Errorf("remote sync did not report a destination directory")
	}
	// A working-tree ship is authoritative for the checkout's non-ignored
	// source tree. Older checkouts can contain untracked files from a previous
	// source layout that never appeared in the control-plane ship record, so the
	// record-based delta alone cannot remove them. Git clean removes only
	// non-ignored checkout files; scenario data, build output, node_modules, and
	// other node-owned ignored paths remain untouched. The subsequent tar write
	// restores every file in the current snapshot.
	clean, err := d.runStreaming(ctx, cfg, buildTreeCleanStaleCommand(dest, targetOS), ssh.StreamOptions{Run: syncRunOptions()})
	if err != nil {
		return SyncResult{}, err
	}
	if clean.ExitCode != 0 {
		return SyncResult{}, fmt.Errorf("remote stale-source cleanup failed (exit %d): %s", clean.ExitCode, clean.Stderr)
	}

	records := d.shipRecordStore()
	key := shipRecordKey(p.Conn, dest)
	var prev shipRecord
	havePrev := false
	if records != nil {
		prev, havePrev = records.Load(key)
		if havePrev && prev.Dest != dest {
			havePrev = false
		}
	}
	delta := planTreeDelta(p.Files, p.Entries, prev, havePrev, nodeDigest)
	// Cleanup may remove files that are absent from the previous ship record
	// (for example, a tracked file from an older checkout). Once cleanup has
	// run, an incremental tar cannot restore those files. Re-send the complete
	// snapshot so the cleanup remains authoritative without risking a partial
	// checkout. This is intentionally conservative until cleanup can carry a
	// verified source-manifest boundary of its own.
	if delta.Incremental {
		delta.Incremental = false
		delta.Transfer = append([]string(nil), p.Files...)
	}
	result := SyncResult{ResolvedDestDir: dest, Incremental: delta.Incremental}

	if len(delta.Delete) > 0 {
		res, err := d.runStreaming(ctx, cfg, buildTreeDeleteCommand(dest, targetOS), ssh.StreamOptions{Run: syncRunOptions(), Stdin: nulList(delta.Delete)})
		if err != nil {
			return SyncResult{}, err
		}
		if res.ExitCode != 0 {
			return SyncResult{}, fmt.Errorf("remote removal of retired files failed (exit %d): %s", res.ExitCode, res.Stderr)
		}
		result.FilesDeleted = len(delta.Delete)
	}

	if len(delta.Transfer) > 0 {
		// Produce the tar on a background goroutine writing into a pipe; the
		// ssh command reads the pipe as its stdin. A counting reader measures
		// what actually crossed the wire.
		pr, pw := io.Pipe()
		counter := &countingReader{r: pr}
		go func() {
			pw.CloseWithError(writeTarStream(pw, p.RepoDir, delta.Transfer))
		}()
		res, err := d.runStreaming(ctx, cfg, buildTreeExtractCommand(dest, targetOS), ssh.StreamOptions{Run: syncRunOptions(), StdinReader: counter})
		_ = pr.CloseWithError(io.ErrClosedPipe)
		if err != nil {
			return SyncResult{}, err
		}
		if res.ExitCode != 0 {
			return SyncResult{}, fmt.Errorf("remote tar extract failed (exit %d): %s", res.ExitCode, res.Stderr)
		}
		result.BytesTransferred = counter.n
		result.FilesTransferred = len(delta.Transfer)
		// A target checkout can have tracked files from an older source layout.
		// The pre-ship clean cannot remove those files because Git still owns
		// them. After the complete snapshot is written, reconcile the index with
		// the received tree and clean the now-untracked obsolete files. Ignored
		// node-owned paths remain outside the index and are preserved.
		if !delta.Incremental {
			res, err := d.runStreaming(ctx, cfg, buildTreeReconcileStaleCommand(dest, targetOS), ssh.StreamOptions{Run: syncRunOptions()})
			if err != nil {
				return SyncResult{}, err
			}
			if res.ExitCode != 0 {
				return SyncResult{}, fmt.Errorf("remote tracked-source cleanup failed (exit %d): %s", res.ExitCode, res.Stderr)
			}
		}
	}

	if digest := strings.TrimSpace(p.Digest); digest != "" {
		res, err := d.runStreaming(ctx, cfg, buildTreeFinalizeCommand(dest, targetOS, digest), ssh.StreamOptions{Run: shortRunOptions()})
		if err != nil {
			return SyncResult{}, err
		}
		if res.ExitCode != 0 {
			return SyncResult{}, fmt.Errorf("remote ship record failed (exit %d): %s", res.ExitCode, res.Stderr)
		}
		if records != nil && p.Entries != nil {
			// A lost record only costs the next ship its incremental transfer.
			_ = records.Save(key, shipRecord{Dest: dest, Digest: digest, Entries: p.Entries, At: time.Now().UTC()})
		}
	}
	return result, nil
}

// DetectPlatform asks the node for its kernel/architecture after first touch and
// normalises the result to the Go target names consumed by the shared builder.
func (d *sshDriver) DetectPlatform(ctx context.Context, conn Conn) (NodePlatform, error) {
	cfg := d.config(conn)
	lines, _, firstErr := d.runPlatformProbe(ctx, cfg, platformProbeCommand())
	if target, ok, probeErr := platformFromProbeLines(lines); probeErr != nil {
		return NodePlatform{}, probeErr
	} else if ok {
		return target, nil
	}

	// Windows OpenSSH commonly uses cmd.exe or Windows PowerShell as its
	// default shell. Run the PowerShell fallback as a separate command instead
	// of relying on shell-specific `||` syntax.
	lines, _, fallbackErr := d.runPlatformProbe(ctx, cfg, windowsPlatformProbeCommand())
	if target, ok, probeErr := platformFromProbeLines(lines); probeErr != nil {
		return NodePlatform{}, probeErr
	} else if ok {
		return target, nil
	}
	if fallbackErr != nil {
		if firstErr != nil {
			return NodePlatform{}, fmt.Errorf("node platform probes failed: posix: %v; windows: %w", firstErr, fallbackErr)
		}
		return NodePlatform{}, fallbackErr
	}
	return NodePlatform{}, fmt.Errorf("node platform probe returned no platform marker")
}

func (d *sshDriver) runPlatformProbe(ctx context.Context, cfg ssh.ConnectionConfig, command string) ([]string, ssh.Result, error) {
	var lines []string
	res, err := d.svc.RunStreaming(ctx, cfg, command, ssh.StreamOptions{
		Run: shortRunOptions(),
		OnStdoutLine: func(line string) {
			lines = append(lines, strings.TrimSpace(line))
		},
	})
	return lines, res, err
}

func platformFromProbeLines(lines []string) (NodePlatform, bool, error) {
	for _, line := range lines {
		raw, ok := strings.CutPrefix(line, "VBPLATFORM=")
		if !ok {
			continue
		}
		parts := strings.SplitN(raw, "/", 2)
		if len(parts) != 2 {
			break
		}
		target := NodePlatform{OS: normaliseNodeOS(parts[0]), Arch: normaliseNodeArch(parts[1])}
		if !supportedBridgeTarget(target) {
			return NodePlatform{}, false, fmt.Errorf("unsupported bridge node platform %s/%s", parts[0], parts[1])
		}
		return target, true, nil
	}
	return NodePlatform{}, false, nil
}

// platformProbeCommand is the POSIX fast path. Windows OpenSSH hosts use the
// separate PowerShell fallback below because their default shell may be cmd.exe
// or a Windows PowerShell version without `||` syntax.
func platformProbeCommand() string {
	return `printf 'VBPLATFORM=%s/%s\n' "$(uname -s)" "$(uname -m)"`
}

// windowsPlatformProbeCommand uses RuntimeInformation rather than
// PROCESSOR_ARCHITECTURE, which can expose a 32-bit process view on a 64-bit
// Windows host.
func windowsPlatformProbeCommand() string {
	return `powershell.exe -NoProfile -NonInteractive -Command "$a=[System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant(); if($a -eq 'x64'){$a='amd64'}; Write-Output ('VBPLATFORM=windows/'+$a)"`
}

func normaliseNodeOS(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "linux":
		return "linux"
	case "darwin":
		return "darwin"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func normaliseNodeArch(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// PushArtifacts copies all three executables and their sidecars into one unique,
// private node-side directory. The bundle crosses SSH as one tar stream, so a
// slow or lossy connection pays one setup cost rather than six SCP handshakes.
// A final remote chmod/touch makes the executables runnable and sidecars no
// older than their binaries for freshness validation.
func (d *sshDriver) PushArtifacts(ctx context.Context, p ArtifactPushParams) (RemoteArtifacts, error) {
	files := p.Artifacts.files()
	for _, path := range files {
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			if err == nil {
				err = fmt.Errorf("path is a directory")
			}
			return RemoteArtifacts{}, fmt.Errorf("prebuilt artifact %s is unavailable: %w", path, err)
		}
	}
	remoteDirName, err := remoteArtifactDirName()
	if err != nil {
		return RemoteArtifacts{}, err
	}
	cfg := d.config(p.Conn)
	remoteDir, err := d.prepareRemoteArtifactDir(ctx, cfg, remoteDirName, p.Artifacts.Target.OS)
	if err != nil {
		return RemoteArtifacts{}, fmt.Errorf("prepare remote artifact directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = d.runRemoteCommand(ctx, cfg, removeRemoteDirectoryCommand(remoteDir, p.Artifacts.Target.OS))
		}
	}()
	pr, pw := io.Pipe()
	counter := &countingReader{r: pr}
	go func() {
		pw.CloseWithError(writeArtifactTarStream(pw, files))
	}()
	extractCommand := "tar -x -C " + shellQuote(remoteDir)
	if p.Artifacts.Target.OS == "windows" {
		extractCommand = windowsTarExtractCommand(remoteDir)
	}
	res, err := d.svc.RunStreaming(ctx, cfg, extractCommand, ssh.StreamOptions{
		Run:         syncRunOptions(),
		StdinReader: counter,
	})
	if err != nil {
		return RemoteArtifacts{}, err
	}
	if res.ExitCode != 0 {
		return RemoteArtifacts{}, fmt.Errorf("remote artifact extract failed (exit %d): %s", res.ExitCode, res.Stderr)
	}
	remote := RemoteArtifacts{
		Vrooli:               remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.Vrooli), p.Artifacts.Target.OS),
		BridgeCLI:            remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.BridgeCLI), p.Artifacts.Target.OS),
		Agent:                remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.Agent), p.Artifacts.Target.OS),
		Watchdog:             remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.Watchdog), p.Artifacts.Target.OS),
		AutohealLoop:         remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.AutohealLoop), p.Artifacts.Target.OS),
		AutohealLoopManifest: remoteArtifactPath(remoteDir, filepath.Base(p.Artifacts.AutohealLoopManifest), p.Artifacts.Target.OS),
	}
	finalise := "chmod 700 " + shellQuote(remote.Vrooli) + " " + shellQuote(remote.BridgeCLI) + " " + shellQuote(remote.Agent) +
		" " + shellQuote(remote.Watchdog) + " " + shellQuote(remote.AutohealLoop) +
		"; touch " + shellQuote(remote.Vrooli+nodebundle.SidecarSuffix) + " " + shellQuote(remote.BridgeCLI+nodebundle.SidecarSuffix) + " " + shellQuote(remote.Agent+nodebundle.SidecarSuffix)
	if p.Artifacts.Target.OS == "windows" {
		finalise = windowsArtifactFinaliseCommand(remote)
	}
	if err := d.runRemoteCommand(ctx, cfg, finalise); err != nil {
		return RemoteArtifacts{}, fmt.Errorf("finalise remote artifacts: %w", err)
	}
	cleanup = false
	return remote, nil
}

func writeArtifactTarStream(w io.Writer, files []string) error {
	tw := tar.NewWriter(w)
	defer tw.Close()
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if info.Mode()&0o111 != 0 {
			mode = 0o700
		}
		header := &tar.Header{Name: filepath.Base(path), Mode: mode, Size: info.Size(), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

const artifactDirMarker = "VBARTIFACTDIR="

func (d *sshDriver) prepareRemoteArtifactDir(ctx context.Context, cfg ssh.ConnectionConfig, name, targetOS string) (string, error) {
	var resolved string
	command := `dest="$HOME/.local/lib/vrooli-bridge/bootstrap/` + name + `"; umask 077; mkdir -p "$dest"; printf '` + artifactDirMarker + `%s\n' "$dest"`
	if targetOS == "windows" {
		command = `powershell.exe -NoProfile -NonInteractive -Command "$dest=Join-Path $env:LOCALAPPDATA 'Vrooli\\Bridge\\bootstrap\\` + name + `'; New-Item -ItemType Directory -Force -Path $dest | Out-Null; [Console]::WriteLine('` + artifactDirMarker + `'+$dest)"`
	}
	res, err := d.svc.RunStreaming(ctx, cfg, command, ssh.StreamOptions{
		Run: shortRunOptions(),
		OnStdoutLine: func(line string) {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), artifactDirMarker); ok {
				resolved = strings.TrimSpace(value)
			}
		},
	})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("remote directory creation failed (exit %d): %s", res.ExitCode, res.Stderr)
	}
	if resolved == "" || !validRemotePath(resolved, targetOS) {
		return "", fmt.Errorf("node did not report an absolute artifact directory")
	}
	return resolved, nil
}

func remoteArtifactPath(dir, base, targetOS string) string {
	if targetOS == "windows" {
		return strings.TrimRight(dir, `\\/`) + `\` + base
	}
	return dir + "/" + base
}

func removeRemoteDirectoryCommand(dir, targetOS string) string {
	if targetOS == "windows" {
		return `powershell.exe -NoProfile -NonInteractive -Command "if(Test-Path -LiteralPath '` + windowsPowerShellLiteral(dir) + `'){Remove-Item -Recurse -Force -LiteralPath '` + windowsPowerShellLiteral(dir) + `'}"`
	}
	return "rm -rf " + shellQuote(dir)
}

func windowsTarExtractCommand(dir string) string {
	quoted := windowsPowerShellLiteral(dir)
	return `powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; tar.exe -xf - -C '` + quoted + `'; if($LASTEXITCODE -ne 0){exit $LASTEXITCODE}"`
}

func windowsArtifactFinaliseCommand(remote RemoteArtifacts) string {
	paths := []string{remote.Vrooli, remote.BridgeCLI, remote.Agent, remote.Watchdog, remote.AutohealLoop, remote.AutohealLoopManifest}
	for i := range paths {
		paths[i] = "'" + windowsPowerShellLiteral(paths[i]) + "'"
	}
	return `powershell.exe -NoProfile -NonInteractive -Command "$paths=@(` + strings.Join(paths, ",") + `); foreach($path in $paths){if(-not(Test-Path -LiteralPath $path)){throw 'received artifact missing'}}"`
}

func (d *sshDriver) runRemoteCommand(ctx context.Context, cfg ssh.ConnectionConfig, command string) error {
	res, err := d.svc.RunStreaming(ctx, cfg, command, ssh.StreamOptions{Run: shortRunOptions()})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("remote command failed (exit %d): %s", res.ExitCode, res.Stderr)
	}
	return nil
}

// Run implements the transport-neutral onboarding bridge contract. It is kept
// off SSHDriver so existing bootstrap fakes remain valid; production drivers
// expose it through a narrow type assertion when a setup profile requests the
// declarative onboarding surface.
func (d *sshDriver) Run(ctx context.Context, target onboarding.Target, command string) (onboarding.Result, error) {
	conn := Conn{Host: target.Host, Port: target.Port, User: target.User, KeyPath: target.Key}
	var stdout strings.Builder
	result, err := d.svc.RunStreaming(ctx, d.config(conn), command, ssh.StreamOptions{
		Run: syncRunOptions(),
		OnStdoutLine: func(line string) {
			stdout.WriteString(line)
			stdout.WriteByte('\n')
		},
	})
	return onboarding.Result{ExitCode: result.ExitCode, Stdout: stdout.String(), Stderr: result.Stderr}, err
}

func remoteArtifactDirName() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate remote artifact suffix: %w", err)
	}
	return "artifacts-" + hex.EncodeToString(b[:]), nil
}

func validRemotePath(value, targetOS string) bool {
	if targetOS == "windows" {
		return len(value) >= 3 && ((value[1] == ':' && (value[2] == '\\' || value[2] == '/')) || strings.HasPrefix(value, `\\\\`))
	}
	return strings.HasPrefix(value, "/")
}

func windowsPowerShellLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// writeTarStream writes a tar archive of the repo-relative files (rooted at
// repoDir) to w. Regular files carry their content; symlinks are preserved as
// links (git ls-files can list them). A path that vanished mid-ship is skipped
// rather than aborting the whole onboarding.
func writeTarStream(w io.Writer, repoDir string, files []string) error {
	tw := tar.NewWriter(w)
	// A native-only checkout may have no assets under a required source
	// root. Materialize those roots without uploading unrelated content.
	if slices.Contains(files, ".vrooli/repo-contract.json") {
		contract, err := repocontract.LoadDefault(repoDir)
		if err != nil {
			return err
		}
		for _, dir := range contract.RootMarkers().RequiredDirs {
			if !filepath.IsLocal(dir) {
				return fmt.Errorf("invalid source root marker %q", dir)
			}
			prefix := filepath.ToSlash(dir) + "/"
			if !slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, prefix) }) {
				if err = tw.WriteHeader(&tar.Header{Name: prefix, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
					return err
				}
			}
		}
	}
	for _, rel := range files {
		abs := filepath.Join(repoDir, rel)
		info, err := os.Lstat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("stat %s: %w", rel, err)
		}
		var link string
		if info.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(abs); err != nil {
				return fmt.Errorf("readlink %s: %w", rel, err)
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return fmt.Errorf("tar header %s: %w", rel, err)
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("write tar header %s: %w", rel, err)
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(abs)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return fmt.Errorf("open %s: %w", rel, err)
			}
			_, cErr := io.Copy(tw, f)
			_ = f.Close()
			if cErr != nil {
				return fmt.Errorf("copy %s: %w", rel, cErr)
			}
		}
	}
	return tw.Close()
}

// countingReader tallies the bytes read through it, so SyncTree can report how
// much crossed the wire.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// syncRunOptions is a non-multiplexed connection with a generous timeout — a full
// monorepo tree is many MiB and the extract writes every file.
func syncRunOptions() ssh.RunOptions {
	o := ssh.DefaultRunOptions()
	o.ControlMaster = false
	o.CommandTimeout = 30 * time.Minute
	o.MaxOutputBytes = 1024 * 1024
	return o
}

func (d *sshDriver) RunBootstrap(ctx context.Context, p RunParams, onMarker func(Marker)) (BootstrapResult, error) {
	cfg := d.config(p.Conn)
	var nodeID string

	remoteCmd := bootstrapRemoteCommand(p.Platform, p.RemotePath, p.Args)

	// stdin = code + newline. Built here and zeroed on return so the only lasting
	// copy of the secret is the caller's, which the orchestrator wipes too.
	stdin := make([]byte, 0, len(p.PairingCode)+len(p.SetupPassphrase)+2)
	stdin = append(stdin, p.PairingCode...)
	stdin = append(stdin, '\n')
	if len(p.SetupPassphrase) > 0 {
		stdin = append(stdin, p.SetupPassphrase...)
		stdin = append(stdin, '\n')
	}
	defer zeroBytes(stdin)

	res, err := d.svc.RunStreaming(ctx, cfg, remoteCmd, ssh.StreamOptions{
		Run:   bootstrapRunOptions(),
		Stdin: stdin,
		OnStdoutLine: func(line string) {
			if m, ok := parseMarker(line); ok {
				if m.Event == eventNodeID {
					nodeID = m.NodeID
				}
				onMarker(m)
			}
		},
	})
	if err != nil {
		return BootstrapResult{ExitCode: res.ExitCode, Diagnostics: diagnosticsTail(res.Stderr), NodeID: nodeID}, err
	}
	return BootstrapResult{ExitCode: res.ExitCode, Diagnostics: diagnosticsTail(res.Stderr), NodeID: nodeID}, nil
}

// bootstrapRemoteCommand builds the remote invocation for the staged launcher.
// The pairing code rides stdin (env-only, never argv/logs). POSIX hosts use a
// POSIX-sh prelude to export it and exec the POSIX launcher; the PowerShell
// launcher reads the first stdin line itself so no Windows shell variable
// expansion is involved.
func bootstrapRemoteCommand(platform NodePlatform, remotePath string, args []string) string {
	if strings.EqualFold(strings.TrimSpace(platform.OS), "windows") {
		return "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File " +
			windowsPowerShellQuote(remotePath) + " " + windowsPowerShellArgs(args)
	}
	return "IFS= read -r __vb_code; export BRIDGE_PAIRING_CODE=\"$__vb_code\"; unset __vb_code; exec sh " +
		shellQuote(remotePath) + " " + quoteArgs(args)
}

// RunNodeCLI runs the node's installed vrooli CLI by its fixed install path. A
// non-login SSH shell may lack ~/.vrooli/bin on PATH, so the path is explicit
// and left unquoted only for $HOME expansion; every arg is shell-quoted. The
// secret, if any, rides stdin and is zeroed on return.
func (d *sshDriver) RunNodeCLI(ctx context.Context, conn Conn, platform NodePlatform, args []string, stdin []byte) (NodeCommandResult, error) {
	defer zeroBytes(stdin)
	remote := `"$HOME/.vrooli/bin/vrooli" ` + quoteArgs(args)
	if strings.EqualFold(platform.OS, "windows") {
		remote = windowsNodeCLICommand(args)
	}
	options := ssh.DefaultRunOptions()
	options.ControlMaster = false
	options.CommandTimeout = 3 * time.Minute
	options.MaxOutputBytes = 256 * 1024
	var stdout strings.Builder
	res, err := d.runStreaming(ctx, d.config(conn), remote, ssh.StreamOptions{
		Run:   options,
		Stdin: stdin,
		OnStdoutLine: func(line string) {
			stdout.WriteString(line)
			stdout.WriteByte('\n')
		},
	})
	return NodeCommandResult{ExitCode: res.ExitCode, Stdout: stdout.String(), Stderr: res.Stderr}, err
}

// windowsNodeCLICommand invokes the installed CLI at its fixed user path
// through native PowerShell, mirroring the POSIX path-qualified invocation.
// Every argument is a PowerShell single-quoted literal; the secret, when one
// is needed, rides stdin and is never placed in the command string.
func windowsNodeCLICommand(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + windowsPowerShellLiteral(arg) + "'"
	}
	invoke := "& $vrooli"
	if len(quoted) > 0 {
		invoke += " " + strings.Join(quoted, " ")
	}
	script := "$ErrorActionPreference='Stop'; $vrooli=Join-Path $env:USERPROFILE '.vrooli\\bin\\vrooli.exe'; " + invoke + "; exit $LASTEXITCODE"
	return `powershell.exe -NoProfile -NonInteractive -Command "` + strings.ReplaceAll(script, `"`, `\"`) + `"`
}

// diagnosticsTailMaxBytes bounds the node-side diagnostic tail carried on a
// BootstrapResult (and persisted on a failed op). The full stream can be MiB of
// build output; the operator needs the end — where the failing step's error
// lands — not the whole log. Sized to comfortably hold a `make setup` failure's
// trailing context without bloating the durable record.
const diagnosticsTailMaxBytes = 8 * 1024

// diagnosticsTail returns at most the last diagnosticsTailMaxBytes of the
// node-side stderr stream, trimmed to whole lines so the surfaced tail never
// starts mid-line. The bootstrap already bounds its stderr capture (4 MiB), so
// this is a second, display-oriented bound. An empty stream yields "".
func diagnosticsTail(stderr string) string {
	s := strings.TrimRight(stderr, "\n")
	if s == "" {
		return ""
	}
	if len(s) <= diagnosticsTailMaxBytes {
		return s
	}
	s = s[len(s)-diagnosticsTailMaxBytes:]
	// Drop a partial leading line so the tail begins at a line boundary.
	if i := strings.IndexByte(s, '\n'); i >= 0 && i+1 < len(s) {
		s = s[i+1:]
	}
	return s
}

// config builds the ssh.ConnectionConfig for a resolved Conn, pinned to the bridge-owned
// known_hosts the first touch populated.
func (d *sshDriver) config(conn Conn) ssh.ConnectionConfig {
	knownHosts := ""
	if d.svc != nil {
		knownHosts = d.svc.KnownHostsPath()
	}
	return ssh.NewConfig(conn.Host, conn.Port, conn.User, conn.KeyPath, knownHosts)
}

// bootstrapRunOptions extends the default run options with a generous command
// timeout — a full bootstrap (clone + build + setup) is long-running.
//
// ControlMaster is disabled: connection multiplexing spawns a background master
// ssh process that inherits the command's stdout fd, so the streaming reader
// only sees EOF once that master exits (ControlPersist seconds later). A single
// long-lived bootstrap exec gains nothing from multiplexing and must not stall
// on the master's lifetime, so we run a plain, non-multiplexed connection.
func bootstrapRunOptions() ssh.RunOptions {
	o := ssh.DefaultRunOptions()
	o.ControlMaster = false
	o.CommandTimeout = 60 * time.Minute
	o.MaxOutputBytes = 4 * 1024 * 1024
	return o
}

// remoteScriptPath returns a unique, non-predictable /tmp path for the staged
// bootstrap script on the node.
func remoteScriptPath(targetOS string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate remote script suffix: %w", err)
	}
	if targetOS == "windows" {
		// A relative SCP destination lands in the Windows OpenSSH user's home,
		// which is also the working directory for the subsequent PowerShell
		// command. Avoid POSIX /tmp assumptions and drive-letter parsing here.
		return "vrooli-bridge-bootstrap-" + hex.EncodeToString(b[:]) + ".ps1", nil
	}
	return "/tmp/vrooli-bridge-bootstrap-" + hex.EncodeToString(b[:]) + ".sh", nil
}

// shellQuote single-quotes a string for safe use as one remote shell argument.
// Duplicated from the ssh package's unexported helper per duplicate-before-extract.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// quoteArgs shell-quotes each arg and joins them with spaces.
func quoteArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = shellQuote(a)
	}
	return strings.Join(out, " ")
}

// windowsCommandLineQuote applies standard Windows CreateProcess quoting so
// embedded quotes and trailing backslashes survive PowerShell's argument parser.
func windowsCommandLineQuote(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range value {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteRune('"')
			backslashes = 0
		default:
			if backslashes > 0 {
				b.WriteString(strings.Repeat(`\`, backslashes))
				backslashes = 0
			}
			b.WriteRune(r)
		}
	}
	if backslashes > 0 {
		b.WriteString(strings.Repeat(`\`, backslashes*2))
	}
	b.WriteByte('"')
	return b.String()
}

func windowsPowerShellQuote(value string) string {
	return windowsCommandLineQuote(value)
}

func windowsPowerShellArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = windowsPowerShellQuote(arg)
	}
	return strings.Join(quoted, " ")
}
