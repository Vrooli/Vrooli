package onboard

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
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
// keys, which are already per-control-plane and owner-only.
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

// SyncTree makes the node's checkout equal to the snapshot, in place (see
// tree_delta.go). Filenames with spaces or newlines survive because tar encodes
// names and lists are NUL-separated; nothing is shell-word-split.
func (d *sshDriver) SyncTree(ctx context.Context, p SyncParams) (SyncResult, error) {
	cfg, targetOS := d.config(p.Conn), p.Platform.OS
	step := func(what, command string, opts ssh.StreamOptions) error {
		opts.Run = syncRunOptions()
		res, err := d.runStreaming(ctx, cfg, command, opts)
		if err == nil && res.ExitCode != 0 {
			err = fmt.Errorf("remote %s failed (exit %d): %s", what, res.ExitCode, res.Stderr)
		}
		return err
	}

	var dest string
	if err := step("checkout probe", buildTreeProbeCommand(p.DestDir, targetOS), ssh.StreamOptions{OnStdoutLine: func(line string) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), syncDestMarker); ok {
			dest = strings.TrimSpace(v)
		}
	}}); err != nil {
		return SyncResult{}, err
	}
	if dest == "" || !validRemotePath(dest, targetOS) {
		return SyncResult{}, fmt.Errorf("remote sync did not report a destination directory")
	}
	result := SyncResult{ResolvedDestDir: dest}

	have := nodeFiles{}
	if err := step("file check", buildTreeInventoryCommand(dest, targetOS), ssh.StreamOptions{Stdin: nulList(p.Files), OnStdoutLine: have.read}); err != nil {
		return SyncResult{}, err
	}
	transfer := have.missing(p.Files, p.Entries, targetOS)

	records, key := d.shipRecordStore(), shipRecordKey(p.Conn, dest)
	delivered, known := shipRecord{Dest: dest, Entries: map[string]string{}, At: time.Now().UTC()}, false
	if records != nil {
		if prev, ok := records.Load(key); ok && prev.Dest == dest {
			delivered.Entries, known = prev.Entries, true
		}
	}
	committed, err := d.unchangedSinceCommit(step, dest, targetOS)
	if err != nil {
		return SyncResult{}, err
	}
	var old []string
	if known {
		if old, result.Kept, err = d.leftOnNode(step, p, dest, delivered, committed); err != nil {
			return SyncResult{}, err
		}
	} else if len(have) > 0 {
		if err := step("folder listing", buildTreeFoldersCommand(dest, targetOS), ssh.StreamOptions{OnStdoutLine: func(line string) {
			if line = strings.TrimSpace(line); line != "" && !slices.ContainsFunc(p.Files, func(file string) bool { return strings.HasPrefix(file, line+"/") }) {
				result.Unrecorded = append(result.Unrecorded, line)
			}
		}}); err != nil {
			return SyncResult{}, err
		}
	}
	if inTheWay, _ := leftovers(p.Files, result.Kept); len(inTheWay) > 0 {
		return SyncResult{}, fmt.Errorf("%s was changed on that computer and is where something new has to go; move it away there and try again", nameSome(inTheWay))
	}
	for _, file := range transfer {
		if now := have[file]; now != "" && !committed[file] && !delivered.sameContent(file, now) && !sameContent(p.Entries[file], now) {
			result.Replaced = append(result.Replaced, file)
		}
	}
	if len(result.Replaced) > 0 {
		day := time.Now().Format("2006-01-02-150405")
		if err := step("copy of files changed there", buildTreeKeepCommand(dest, targetOS, day), ssh.StreamOptions{Stdin: nulList(result.Replaced), OnStdoutLine: func(line string) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), syncDestMarker); ok {
				result.KeptIn = v
			}
		}}); err != nil {
			return SyncResult{}, err
		}
	}
	blocking, rest := leftovers(p.Files, old)
	remove := func(files []string) error {
		if len(files) == 0 {
			return nil
		}
		result.FilesDeleted += len(files)
		return step("removal of retired files", buildTreeDeleteCommand(dest, targetOS), ssh.StreamOptions{Stdin: nulList(files)})
	}
	save := func() {
		if records != nil {
			// A lost record only leaves an old file behind.
			_ = records.Save(key, delivered)
		}
	}
	// Remembered before anything is sent: after an interruption the next ship
	// still knows what may have arrived, and what may still be there.
	for _, file := range p.Files {
		delivered.expect(file, p.Entries[file])
	}
	save()
	if err := remove(blocking); err != nil {
		return SyncResult{}, err
	}
	// Files change here while they are sent. What counts as delivered is what
	// was sent.
	var sent map[string]string
	if len(transfer) > 0 {
		pr, pw := io.Pipe()
		counter := &countingReader{r: pr}
		packing := make(chan map[string]string, 1)
		go func() {
			packed, _ := gzip.NewWriterLevel(pw, gzip.BestSpeed) // the level is valid
			fingerprints, err := writeTarStream(packed, p.RepoDir, transfer)
			if err == nil {
				err = packed.Close()
			}
			pw.CloseWithError(err)
			packing <- fingerprints
		}()
		err := step("tar extract", buildTreeExtractCommand(dest, targetOS), ssh.StreamOptions{StdinReader: counter})
		_ = pr.CloseWithError(io.ErrClosedPipe)
		sent = <-packing
		if err != nil {
			return SyncResult{}, err
		}
		result.BytesTransferred, result.FilesTransferred = counter.n, len(transfer)
	}
	if err := remove(rest); err != nil {
		return SyncResult{}, err
	}
	for _, file := range append(blocking, rest...) {
		delete(delivered.Entries, file)
	}
	for _, file := range p.Files {
		delivered.Entries[file] = p.Entries[file]
	}
	maps.Copy(delivered.Entries, sent)
	save()
	return result, nil
}

// treeStep runs one command of a ship on the node.
type treeStep func(what, command string, opts ssh.StreamOptions) error

// unchangedSinceCommit lists what the checkout over there has committed and
// still has in that form. Without Git over there it is empty.
func (d *sshDriver) unchangedSinceCommit(step treeStep, dest, targetOS string) (map[string]bool, error) {
	files := map[string]bool{}
	for _, kind := range []string{listCommitted, listChanged} {
		if err := step("source listing", buildTreeListCommand(dest, targetOS, kind), ssh.StreamOptions{OnStdoutLine: func(line string) {
			if line = strings.TrimSuffix(line, "\r"); line != "" && !strings.HasPrefix(line, `"`) {
				files[line] = kind == listCommitted
			}
		}}); err != nil {
			return nil, err
		}
	}
	maps.DeleteFunc(files, func(_ string, unchanged bool) bool { return !unchanged })
	return files, nil
}

// leftOnNode names what an earlier version left on the node: what Bridge
// delivered and what the checkout there has committed. Old is still exactly
// that and may go. Kept was changed over there since, so it stays. A new file
// somebody made on that computer is in neither, nor is what the node owns.
func (d *sshDriver) leftOnNode(step treeStep, p SyncParams, dest string, delivered shipRecord, committed map[string]bool) (old, kept []string, err error) {
	policy, err := loadShipPolicy(p.RepoDir)
	if err != nil {
		return nil, nil, err
	}
	ours := make(map[string]bool, len(p.Files))
	for _, file := range p.Files {
		ours[file] = true
	}
	candidate := func(file string) bool { return !ours[file] && !policy.nodeOwned(file) && safeShipPath(file) }
	for file := range committed {
		if candidate(file) {
			old = append(old, file)
		}
	}
	var sent []string
	for file := range delivered.Entries {
		if candidate(file) && !committed[file] {
			sent = append(sent, file)
		}
	}
	if len(sent) == 0 {
		return old, nil, nil
	}
	there := nodeFiles{}
	if err := step("check of older files", buildTreeInventoryCommand(dest, p.Platform.OS), ssh.StreamOptions{Stdin: nulList(sent), OnStdoutLine: there.read}); err != nil {
		return nil, nil, err
	}
	for file, now := range there {
		if delivered.sent(file, now, p.Platform.OS) {
			old = append(old, file)
		} else {
			kept = append(kept, file)
		}
	}
	return old, dedupeSorted(kept), nil
}

// DetectPlatform asks the node for its kernel/architecture after first touch and
// SendApp unpacks the package beside the app's folder and then changes places,
// so that a cut line leaves the folder as it was.
func (d *sshDriver) SendApp(ctx context.Context, conn Conn, target NodePlatform, app, archive, treeDir string) error {
	// An empty treeDir is the usual place of the checkout.
	if target.OS != "linux" || treeDir != "" && !validRemotePath(treeDir, target.OS) || !repocontract.IsScenarioSlug(app) {
		return fmt.Errorf("an app can only be sent to the checkout of a Linux computer")
	}
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	command := "set -e; " + posixTreePrelude(treeDir) + `; d="$dest/scenarios/"` + shellQuote(app) + `; rm -rf "$d.new"; mkdir -p "$d.new"; tar -xzf - -C "$d.new"; rm -rf "$d"; mv "$d.new" "$d"`
	res, err := d.runStreaming(ctx, d.config(conn), command, ssh.StreamOptions{StdinReader: file, Run: syncRunOptions()})
	if err == nil && res.ExitCode != 0 {
		err = fmt.Errorf("remote unpack failed (exit %d): %s", res.ExitCode, res.Stderr)
	}
	return err
}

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

// otherSourceExitCode is the "no" of vrooli version --check-source.
const otherSourceExitCode = 3

// sourceFilesFlag is how the staged vrooli is told which files arrived, so it
// judges the program against those alone. A computer that was given a source
// tree holds generated and local work of its own beside it, and the program was
// not built from that. The list rides stdin, NUL-separated, as the file check
// already does. cmd/vrooli/version.go owns the flag's meaning.
const sourceFilesFlag = "--source-files-stdin"

func (d *sshDriver) BuiltFrom(ctx context.Context, conn Conn, target NodePlatform, vrooli, treeDir string, files []string) (bool, error) {
	opts := shortRunOptions()
	opts.CommandTimeout = 3 * time.Minute
	res, err := d.runStreaming(ctx, d.config(conn), builtFromCommand(target.OS, vrooli, treeDir), ssh.StreamOptions{Run: opts, Stdin: nulList(files)})
	switch {
	case err != nil:
		return false, err
	case res.ExitCode == 0:
		return true, nil
	case res.ExitCode == otherSourceExitCode:
		return false, nil
	}
	return false, fmt.Errorf("the vrooli sent over could not check its files (exit %d): %s", res.ExitCode, res.Stderr)
}

func builtFromCommand(targetOS, vrooli, treeDir string) string {
	if targetOS == "windows" {
		return `powershell.exe -NoProfile -NonInteractive -Command "$env:VROOLI_ROOT='` + windowsPowerShellLiteral(treeDir) + `'; & '` + windowsPowerShellLiteral(vrooli) + `' version --check-source ` + sourceFilesFlag + `; exit $LASTEXITCODE"`
	}
	return "VROOLI_ROOT=" + shellQuote(treeDir) + " " + shellQuote(vrooli) + " version --check-source " + sourceFilesFlag
}

func (d *sshDriver) DiscardArtifacts(ctx context.Context, conn Conn, target NodePlatform, staged RemoteArtifacts) error {
	cut := strings.LastIndexAny(staged.Vrooli, `/\`)
	if cut <= 0 {
		return nil
	}
	return d.runRemoteCommand(ctx, d.config(conn), removeRemoteDirectoryCommand(staged.Vrooli[:cut], target.OS))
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
func writeTarStream(w io.Writer, repoDir string, files []string) (map[string]string, error) {
	sent := make(map[string]string, len(files))
	tw := tar.NewWriter(w)
	// A native-only checkout may have no assets under a required source
	// root. Materialize those roots without uploading unrelated content.
	if slices.Contains(files, ".vrooli/repo-contract.json") {
		contract, err := repocontract.LoadDefault(repoDir)
		if err != nil {
			return nil, err
		}
		for _, dir := range contract.RootMarkers().RequiredDirs {
			if !filepath.IsLocal(dir) {
				return nil, fmt.Errorf("invalid source root marker %q", dir)
			}
			prefix := filepath.ToSlash(dir) + "/"
			if !slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, prefix) }) {
				if err = tw.WriteHeader(&tar.Header{Name: prefix, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
					return nil, err
				}
			}
		}
	}
	// Each file is read once, so one that changes meanwhile goes as it was at
	// that moment.
	for _, rel := range files {
		abs := filepath.Join(repoDir, rel)
		info, err := os.Lstat(abs)
		var link string
		var content []byte
		switch {
		case err != nil:
		case info.Mode()&os.ModeSymlink != 0:
			link, err = os.Readlink(abs)
		case info.Mode().IsRegular():
			content, err = os.ReadFile(abs)
		}
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return nil, fmt.Errorf("tar header %s: %w", rel, err)
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.Mode().IsRegular() {
			hdr.Size = int64(len(content))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, fmt.Errorf("write tar header %s: %w", rel, err)
		}
		if _, err := tw.Write(content); err != nil {
			return nil, fmt.Errorf("copy %s: %w", rel, err)
		}
		sent[rel] = fingerprint(info, link, content)
	}
	return sent, tw.Close()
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

// longRunOptions is for the steps that take minutes. A small server that writes
// a whole tree or builds an app, or a weak line, can be silent for a while
// without being gone: only two minutes without any answer end such a step.
func longRunOptions() ssh.RunOptions {
	o := ssh.DefaultRunOptions()
	o.ControlMaster = false
	o.ServerAliveInterval, o.ServerAliveCountMax = 15*time.Second, 8
	return o
}

// syncRunOptions is a non-multiplexed connection with a generous timeout — a full
// monorepo tree is many MiB and the extract writes every file.
func syncRunOptions() ssh.RunOptions {
	o := longRunOptions()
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
	o := longRunOptions()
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
