package neighbours

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/packages/node-bundle"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// AgentInvocation is the installed Bridge agent and its leading managed-mode
// arguments. The path is resolved from the supported installation layout, never
// from invitation input.
type AgentInvocation struct {
	Path   string
	Prefix []string
}

// Joiner runs an explicit invitation join through the installed Bridge agent.
// It owns no new identity, pairing protocol, or command interpreter.
type Joiner struct {
	StateDir func() string
	// Dir holds the non-secret record of attempts this app started. It defaults
	// to StateDir so isolated fixtures need no separate setup.
	Dir     func(context.Context) (string, error)
	Home    func() (string, error)
	Release func() string
	GOOS    string
	Now     func() time.Time
	Agent   func(context.Context) (AgentInvocation, error)
	// Runtime resolves the validated managed or full release layout for this
	// account. It defaults to installation.ResolveJoinRuntime.
	Runtime func(context.Context, string) (installation.JoinRuntime, bool, error)
	Run     func(context.Context, string, []string) (io.ReadCloser, func() error, func(), error)
	// Reconnect activates the existing user-scoped Bridge agent service after
	// approval. It never opens a new identity, command surface or network path.
	Reconnect func(context.Context, computers.JoinInvitation) error
	// LocalAddress asks the OS which local IPv4 would be used to reach a LAN
	// controller literal. It sends no packet and defaults to routeLocalIPv4.
	LocalAddress func(context.Context, string) (string, error)

	startMu   sync.Mutex
	recordsMu sync.Mutex

	mu       sync.Mutex
	attempts map[string]*joining
}

// joinRecord keeps only what is needed to recognize an attempt after a restart:
// its random id, the public controller key and its non-secret deadlines. It
// never keeps invitation details, command text, words, tokens or node secrets.
type joinRecord struct {
	ID                  string    `json:"id"`
	ControllerPublicKey string    `json:"controller_public_key"`
	StartedAt           time.Time `json:"started_at"`
	ExpiresAt           time.Time `json:"expires_at,omitzero"`
	Cancelled           bool      `json:"cancelled,omitempty"`
	// Failure keeps only Bridge's typed failure code, never raw output.
	Failure          string `json:"failure,omitempty"`
	ActivationFailed bool   `json:"activation_failed,omitempty"`
}

const (
	joinRecordKeep        = 7 * 24 * time.Hour
	joinLostDetail        = "Vrooli Onboarding restarted before this join finished, and no connection was saved. Review the invitation and choose Ask to join when you are ready."
	joinKeptDetail        = "Approved. This computer joined the controller before Vrooli Onboarding restarted."
	joinPendingActivation = "Approved, but the existing user-scoped Bridge agent service did not start. Finish the supported service setup for this account, then reconnect."
	joinIncomplete        = "Vrooli Onboarding restarted before this join finished, and the saved Bridge connection is incomplete. Review the invitation and choose Ask to join when you are ready."
	joinAlreadyOver       = "This join has already finished."
)

func (j *Joiner) recordsPath(ctx context.Context) (string, error) {
	if j.Dir != nil {
		dir, err := j.Dir(ctx)
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "computers", "join-attempts.json"), nil
	}
	return filepath.Join(j.stateDir(), "join-attempts.json"), nil
}

func (j *Joiner) readRecords(ctx context.Context) (map[string]joinRecord, error) {
	path, err := j.recordsPath(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- this app's own state folder.
	if errors.Is(err, os.ErrNotExist) {
		return map[string]joinRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	records := map[string]joinRecord{}
	if len(raw) == 0 {
		return records, nil
	}
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	if records == nil {
		records = map[string]joinRecord{}
	}
	return records, nil
}

func (j *Joiner) writeRecords(ctx context.Context, records map[string]joinRecord) error {
	path, err := j.recordsPath(ctx)
	if err != nil {
		return err
	}
	cutoff := j.now().Add(-joinRecordKeep)
	for id, record := range records {
		if record.StartedAt.Before(cutoff) {
			delete(records, id)
		}
	}
	raw, err := json.MarshalIndent(records, "", " ")
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(path, raw, 0o600)
}

func (j *Joiner) remember(ctx context.Context, record joinRecord) error {
	j.recordsMu.Lock()
	defer j.recordsMu.Unlock()
	records, err := j.readRecords(ctx)
	if err != nil {
		return err
	}
	records[record.ID] = record
	return j.writeRecords(ctx, records)
}

func (j *Joiner) readRecord(ctx context.Context, id string) (joinRecord, bool, error) {
	j.recordsMu.Lock()
	defer j.recordsMu.Unlock()
	records, err := j.readRecords(ctx)
	if err != nil {
		return joinRecord{}, false, err
	}
	record, found := records[id]
	return record, found, nil
}

func (j *Joiner) updateRecord(ctx context.Context, id string, edit func(*joinRecord)) error {
	j.recordsMu.Lock()
	defer j.recordsMu.Unlock()
	records, err := j.readRecords(ctx)
	if err != nil {
		return err
	}
	record, found := records[id]
	if !found {
		return nil
	}
	edit(&record)
	records[id] = record
	return j.writeRecords(ctx, records)
}

func (j *Joiner) forget(ctx context.Context, id string) {
	j.recordsMu.Lock()
	defer j.recordsMu.Unlock()
	records, err := j.readRecords(ctx)
	if err != nil {
		return
	}
	if _, found := records[id]; !found {
		return
	}
	delete(records, id)
	_ = j.writeRecords(ctx, records)
}

type joining struct {
	attempt computers.JoinAttempt
	// controllerURL is kept only in memory for an active UI comparison.
	controllerURL string
	failure       string
	cancel        context.CancelFunc
	stop          func()
	ready         chan struct{}
	readyOnce     sync.Once
}

type pairEvent struct {
	Event                 string   `json:"event"`
	RequestID             string   `json:"request_id"`
	KeyFingerprint        string   `json:"key_fingerprint"`
	ConfirmationWords     []string `json:"confirmation_words"`
	ExpiresAt             string   `json:"expires_at"`
	ControlPlanePublicKey string   `json:"control_plane_public_key"`
	NodeID                string   `json:"node_id"`
	Code                  string   `json:"code"`
	Detail                string   `json:"detail"`
}

func (j *Joiner) stateDir() string {
	if j.StateDir != nil {
		return j.StateDir()
	}
	return installation.AgentStateDir()
}

func (j *Joiner) home() (string, error) {
	if j.Home != nil {
		return j.Home()
	}
	return config.HomeDir()
}

func (j *Joiner) release() string {
	if j.Release != nil {
		return j.Release()
	}
	return installation.JoinRelease()
}

func (j *Joiner) goos() string {
	if j.GOOS != "" {
		return j.GOOS
	}
	return runtime.GOOS
}

func (j *Joiner) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

func (j *Joiner) resolveJoinRuntime(ctx context.Context, home string) (installation.JoinRuntime, bool, error) {
	if j.Runtime != nil {
		return j.Runtime(ctx, home)
	}
	return installation.ResolveJoinRuntime(ctx, home)
}

func (j *Joiner) agent(ctx context.Context) (AgentInvocation, error) {
	if j.Agent != nil {
		return j.Agent(ctx)
	}
	home, err := j.home()
	if err != nil {
		return AgentInvocation{}, no(computers.NotNow, "This computer has no home folder for the Bridge agent.")
	}
	_, _, agentName := nodebundle.Paths(nodebundle.Target{OS: j.goos(), Arch: runtime.GOARCH}, false)
	if j.goos() == "windows" {
		resolved, ok, err := j.resolveJoinRuntime(ctx, home)
		if err != nil {
			return AgentInvocation{}, no(computers.NotNow, "This computer's signed Vrooli release could not be verified. Reinstall the matching release, then try again.")
		}
		if !ok || resolved.Release == "" || resolved.Release != j.release() {
			return AgentInvocation{}, no(computers.NotNow, "This computer is not running the signed release named in the invitation. Install the matching release first.")
		}
		if resolved.Managed && strings.TrimSpace(resolved.AgentSHA256) == "" {
			return AgentInvocation{}, no(computers.NotNow, "This computer's signed Vrooli release could not be verified. Reinstall the matching release, then try again.")
		}
		path := resolved.AgentPath
		if strings.TrimSpace(path) == "" {
			path = filepath.Join(resolved.InstallDir, agentName)
		}
		if !executable(j.goos(), path) {
			return AgentInvocation{}, no(computers.NotNow, "The Bridge agent is not installed on this computer. Install the matching release first.")
		}
		if resolved.Managed {
			return AgentInvocation{Path: path, Prefix: []string{nodestate.ManagedConnectionPrefix + resolved.AgentSHA256}}, nil
		}
		return AgentInvocation{Path: path}, nil
	}
	path := filepath.Join(nodebundle.RuntimeBinDir(home), agentName)
	if executable(j.goos(), path) {
		return AgentInvocation{Path: path}, nil
	}
	return AgentInvocation{}, no(computers.NotNow, "The Bridge agent is not installed on this computer. Install the matching release first.")
}

func executable(goos, path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return info.Mode()&0o100 != 0
}

func no(kind computers.Kind, say string) error { return &computers.Refusal{Kind: kind, Say: say} }

func reasonOf(err error) (string, bool) {
	var refusal *computers.Refusal
	if errors.As(err, &refusal) {
		return refusal.Say, true
	}
	return "", false
}

func readTrim(path string) string {
	raw, err := os.ReadFile(path) // #nosec G304 -- the agent's own state folder.
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func (j *Joiner) check(ctx context.Context, raw *computersv1.JoinInvitation) (computers.JoinInvitation, computers.JoinReview, error) {
	inv, err := computers.NormalizeInvitation(raw, j.now())
	if err != nil {
		return computers.JoinInvitation{}, computers.JoinReview{}, err
	}
	review := computers.JoinReview{
		Target: inv.Target, ReleaseVersion: inv.ReleaseVersion, Components: append([]string(nil), inv.Components...),
		ControllerFingerprint: inv.Fingerprint(), ExpiresAt: inv.ExpiresAt, ControllerMatches: true,
	}
	if err := inv.CheckLocal(j.now(), j.goos(), j.release()); err != nil {
		review.Reason = err.Error()
		return inv, review, nil
	}
	dir := j.stateDir()
	pin, nodeID := readTrim(nodestate.ControlPlaneKeyPath(dir)), readTrim(nodestate.NodeIDPath(dir))
	if pin != "" || nodeID != "" {
		if pin != inv.ControllerPublicKey {
			review.ControllerMatches, review.Reason = false, "This computer already joined another controller. Disconnect from that controller before joining this one."
			return inv, review, nil
		}
		if pin == "" || nodeID == "" {
			review.Reason = "The saved Bridge connection is incomplete. Repair it before joining."
			return inv, review, nil
		}
		review.AlreadyConnected = true
	}
	if limit, err := nodestate.ReadAccessLimit(dir); err == nil && limit != nil && limit.Level != nodestate.LevelLook {
		review.Reason = "This computer already allows broader access. Keep look-only before joining with an invitation."
		return inv, review, nil
	}
	if _, err := j.agent(ctx); err != nil {
		if say, ok := reasonOf(err); ok {
			review.Reason = say
			return inv, review, nil
		}
		return inv, review, err
	}
	review.Ready = true
	return inv, review, nil
}

// Review validates the invitation and this computer without changing state.
func (j *Joiner) Review(ctx context.Context, raw *computersv1.JoinInvitation) (computers.JoinReview, error) {
	_, review, err := j.check(ctx, raw)
	if err != nil {
		if say, ok := reasonOf(err); ok {
			return computers.JoinReview{Reason: say}, nil
		}
		return computers.JoinReview{}, err
	}
	return review, nil
}

// Start asks the installed Bridge agent for one explicit pairing request.
func (j *Joiner) Start(ctx context.Context, raw *computersv1.JoinInvitation) (computers.JoinAttempt, error) {
	j.startMu.Lock()
	defer j.startMu.Unlock()
	j.expireStale()
	inv, review, err := j.check(ctx, raw)
	if err != nil {
		return computers.JoinAttempt{}, err
	}
	if !review.Ready {
		return computers.JoinAttempt{}, no(computers.NotNow, review.Reason)
	}
	if existing, ok := j.waiting(); ok {
		if existing.ControllerPublicKey == inv.ControllerPublicKey {
			return existing, nil
		}
		return computers.JoinAttempt{}, no(computers.NotNow, "Another join is already waiting on this computer. Stop it before joining a different controller.")
	}
	dir := j.stateDir()
	if limit, err := nodestate.ReadAccessLimit(dir); err != nil {
		return computers.JoinAttempt{}, no(computers.NotNow, "The local limit for this computer could not be read.")
	} else if limit == nil {
		if err := nodestate.LimitAccess(dir, nodestate.LevelLook, "Cepheus invitation", j.now()); err != nil {
			return computers.JoinAttempt{}, no(computers.NotNow, "The look-only limit for this computer could not be kept.")
		}
	}
	agent, err := j.agent(ctx)
	if err != nil {
		return computers.JoinAttempt{}, err
	}
	idBytes := make([]byte, 12)
	if _, err := rand.Read(idBytes); err != nil {
		return computers.JoinAttempt{}, err
	}
	id := "join-" + hex.EncodeToString(idBytes)
	if err := j.remember(ctx, joinRecord{ID: id, ControllerPublicKey: inv.ControllerPublicKey, StartedAt: j.now()}); err != nil {
		return computers.JoinAttempt{}, no(computers.NotNow, "This join could not be recorded safely. Try again.")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	args := j.pairRequestArgs(agent, dir, inv)
	stdout, wait, stop, err := j.start(runCtx, agent.Path, args)
	if err != nil {
		j.forget(ctx, id)
		cancel()
		return computers.JoinAttempt{}, no(computers.Silent, "Vrooli Bridge could not start joining on this computer.")
	}
	entry := &joining{
		attempt:       computers.JoinAttempt{ID: id, State: computersv1.JoinState_JOIN_STATE_WAITING, ControllerPublicKey: inv.ControllerPublicKey},
		controllerURL: inv.ControlPlaneURL,
		cancel:        cancel, stop: stop, ready: make(chan struct{}),
	}
	j.mu.Lock()
	if j.attempts == nil {
		j.attempts = map[string]*joining{}
	}
	j.attempts[id] = entry
	j.mu.Unlock()
	go j.watch(entry, inv, stdout, wait)
	select {
	case <-entry.ready:
	case <-ctx.Done():
		j.stop(entry, computersv1.JoinState_JOIN_STATE_CANCELLED, "You stopped this join.")
		return computers.JoinAttempt{}, ctx.Err()
	case <-time.After(bridgePatience):
		j.stop(entry, computersv1.JoinState_JOIN_STATE_FAILED, "Vrooli Bridge did not answer in time. Check the invitation and try again.")
		return computers.JoinAttempt{}, no(computers.Silent, "Vrooli Bridge did not answer in time. Check the invitation and try again.")
	}
	j.mu.Lock()
	got := entry.attempt
	j.mu.Unlock()
	if got.State != computersv1.JoinState_JOIN_STATE_WAITING {
		if got.Detail == "" {
			got.Detail = "The join could not start. Check the invitation and try again."
		}
		return computers.JoinAttempt{}, no(computers.NotNow, got.Detail)
	}
	return got, nil
}

// pairRequestArgs preserves the installed managed prefix and explicit approved
// controller pin. Only supported Windows agents launched for the direct private
// Bridge HTTPS listener opt into --lan-tls; ordinary links keep their existing
// transport and never fall back from certificate verification.
func (j *Joiner) pairRequestArgs(agent AgentInvocation, dir string, inv computers.JoinInvitation) []string {
	args := append([]string(nil), agent.Prefix...)
	args = append(args, "--pair-request", "--pair-request-events", "--control-plane-url", inv.ControlPlaneURL, "--state-dir", dir, "--expected-controller-key", inv.ControllerPublicKey)
	if j.goos() == "windows" && strings.TrimSpace(inv.ControllerPublicKey) != "" && nodejoin.PrivateLANTLSEndpoint(inv.ControlPlaneURL) {
		args = append(args, "--lan-tls")
	}
	return args
}

func (j *Joiner) start(ctx context.Context, path string, args []string) (io.ReadCloser, func() error, func(), error) {
	if j.Run != nil {
		stdout, wait, stop, err := j.Run(ctx, path, args)
		return stdout, wait, stop, err
	}
	// Fixed argv, no shell. No credential is passed or logged.
	command := exec.CommandContext(ctx, path, args...)
	configureChild(command)
	env := make([]string, 0, len(os.Environ()))
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "BRIDGE_PAIRING_CODE=") {
			env = append(env, item)
		}
	}
	command.Env = append(env, "VROOLI_NONINTERACTIVE=1")
	command.Stderr = io.Discard
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, nil, func() {}, err
	}
	if err := command.Start(); err != nil {
		return nil, nil, func() {}, err
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = command.Process.Kill()
		})
	}
	return stdout, command.Wait, stop, nil
}

func (j *Joiner) ready(entry *joining) {
	entry.readyOnce.Do(func() { close(entry.ready) })
}

func (j *Joiner) set(entry *joining, edit func(*computers.JoinAttempt)) {
	j.mu.Lock()
	edit(&entry.attempt)
	j.mu.Unlock()
}

// waiting returns the one live waiting attempt, if any, so a second Start does
// not spawn another agent beside it.
func (j *Joiner) waiting() (computers.JoinAttempt, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, entry := range j.attempts {
		if entry.attempt.State == computersv1.JoinState_JOIN_STATE_WAITING {
			return entry.attempt, true
		}
	}
	return computers.JoinAttempt{}, false
}

// expireStale ends attempts whose request deadline passed while no one looked.
func (j *Joiner) expireStale() {
	type expired struct {
		entry *joining
		stop  func()
	}
	j.mu.Lock()
	now := j.now()
	var done []expired
	for _, entry := range j.attempts {
		if entry.attempt.State == computersv1.JoinState_JOIN_STATE_WAITING && !entry.attempt.ExpiresAt.IsZero() && !now.Before(entry.attempt.ExpiresAt) {
			_, detail := failedJoin("expired")
			entry.attempt.State, entry.attempt.Detail, entry.attempt.Connected = computersv1.JoinState_JOIN_STATE_EXPIRED, detail, false
			stop := entry.stop
			entry.stop = nil
			done = append(done, expired{entry: entry, stop: stop})
		}
	}
	j.mu.Unlock()
	for _, one := range done {
		if one.stop != nil {
			one.stop()
		}
		one.entry.cancel()
		j.ready(one.entry)
	}
}

// recovered reports what the durable agent shows after this Onboarding process
// lost its in-memory attempt. It changes nothing and starts no process.
func (j *Joiner) recovered(record joinRecord) computers.JoinAttempt {
	dir := j.stateDir()
	pin, nodeID := readTrim(nodestate.ControlPlaneKeyPath(dir)), readTrim(nodestate.NodeIDPath(dir))
	attempt := computers.JoinAttempt{ID: record.ID, ControllerPublicKey: record.ControllerPublicKey}
	if pin != "" && pin == record.ControllerPublicKey && nodeID != "" {
		attempt.State, attempt.NodeID = computersv1.JoinState_JOIN_STATE_APPROVED, nodeID
		if record.ActivationFailed {
			attempt.Connected, attempt.Detail = false, joinPendingActivation
		} else {
			attempt.Connected, attempt.Detail = true, joinKeptDetail
		}
		return attempt
	}
	attempt.Connected = false
	switch {
	case record.Cancelled:
		attempt.State, attempt.Detail = computersv1.JoinState_JOIN_STATE_CANCELLED, "You stopped this join."
	case pin != "" && pin != record.ControllerPublicKey:
		attempt.State, attempt.Detail = computersv1.JoinState_JOIN_STATE_FAILED, "This computer is connected to a different controller. Check the invitation before trying again."
	case record.Failure != "":
		attempt.State, attempt.Detail = failedJoin(failureCode(record.Failure))
	case !record.ExpiresAt.IsZero() && !j.now().Before(record.ExpiresAt):
		attempt.State, attempt.Detail = failedJoin("expired")
	case pin == record.ControllerPublicKey || nodeID != "":
		attempt.State, attempt.Detail = computersv1.JoinState_JOIN_STATE_FAILED, joinIncomplete
	default:
		attempt.State, attempt.Detail = computersv1.JoinState_JOIN_STATE_FAILED, joinLostDetail
	}
	return attempt
}

func (j *Joiner) withLocalSuggestion(ctx context.Context, detail, controllerURL string) string {
	parsed, err := url.Parse(controllerURL)
	if err != nil || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return detail
	}
	target, err := netip.ParseAddr(parsed.Hostname())
	if err != nil || !target.Is4() || !target.IsPrivate() {
		return detail
	}
	lookup := j.LocalAddress
	if lookup == nil {
		lookup = routeLocalIPv4
	}
	lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	local, err := lookup(lookupCtx, target.String())
	if err != nil {
		return detail
	}
	ip, err := netip.ParseAddr(local)
	if err != nil || !ip.Is4() || !ip.IsPrivate() || ip == target {
		return detail
	}
	return "This computer couldn’t reach the other computer. Check that both are on the same trusted network. " +
		"On the other computer, open Add a machine and compare this computer’s suggested address (" + ip.String() +
		") before allowing a connection. Then retry this invitation."
}

// routeLocalIPv4 asks the OS routing table for the source address it would use
// for a literal IPv4 controller. A connected UDP socket sends no packet; it is
// closed immediately and never reads or writes.
func routeLocalIPv4(ctx context.Context, target string) (string, error) {
	ip, err := netip.ParseAddr(target)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return "", errors.New("not an IPv4 literal")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp4", net.JoinHostPort(ip.String(), "9"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil {
		return "", errors.New("no local IPv4 route")
	}
	return addr.IP.String(), nil
}

func failureCode(code string) string {
	switch code {
	case "rejected", "expired", "mismatch", "cancelled", "login", "unreachable", "refused", "untrusted", "unavailable":
		return code
	default:
		return "unavailable"
	}
}

// fail records only Bridge's typed failure code, so a restart can still show
// the same safe next step without keeping raw agent output.
func (j *Joiner) fail(entry *joining, code, detail string) {
	state := computersv1.JoinState_JOIN_STATE_FAILED
	if mapped, _ := failedJoin(code); mapped != state {
		state = mapped
	}
	_ = j.updateRecord(context.Background(), entry.attempt.ID, func(record *joinRecord) { record.Failure = code })
	j.mu.Lock()
	entry.failure = code
	j.mu.Unlock()
	j.set(entry, func(a *computers.JoinAttempt) {
		a.State, a.Detail, a.Connected = state, detail, false
	})
	j.stop(entry, state, detail)
}

func (j *Joiner) stop(entry *joining, state computersv1.JoinState, detail string) {
	j.mu.Lock()
	if entry.attempt.State == computersv1.JoinState_JOIN_STATE_WAITING {
		entry.attempt.State, entry.attempt.Detail, entry.attempt.Connected = state, detail, false
	}
	stop := entry.stop
	entry.stop = nil
	j.mu.Unlock()
	if stop != nil {
		stop()
	}
	entry.cancel()
	j.ready(entry)
}

func (j *Joiner) watch(entry *joining, inv computers.JoinInvitation, stdout io.ReadCloser, wait func() error) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024)
	for scanner.Scan() {
		var event pairEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		switch event.Event {
		case "requested":
			if event.ControlPlanePublicKey != inv.ControllerPublicKey || len(event.ConfirmationWords) != 3 {
				j.fail(entry, "mismatch", "The controller did not match this invitation. Check that both computers use the same release and the exact invitation, then review it again while it is still valid.")
				return
			}
			expires, _ := time.Parse(time.RFC3339, event.ExpiresAt)
			if !expires.IsZero() && !j.now().Before(expires) {
				_, detail := failedJoin("expired")
				j.fail(entry, "expired", detail)
				return
			}
			j.set(entry, func(a *computers.JoinAttempt) {
				a.RequestID, a.Words, a.KeyFingerprint, a.ExpiresAt, a.ControllerPublicKey = event.RequestID, event.ConfirmationWords, event.KeyFingerprint, expires, event.ControlPlanePublicKey
			})
			if !expires.IsZero() {
				_ = j.updateRecord(context.Background(), entry.attempt.ID, func(record *joinRecord) { record.ExpiresAt = expires })
			}
			j.ready(entry)
		case "approved":
			if event.ControlPlanePublicKey != inv.ControllerPublicKey || strings.TrimSpace(event.NodeID) == "" {
				j.fail(entry, "mismatch", "The approval did not match this invitation. Check that both computers use the same release and the exact invitation, then review it again while it is still valid.")
				return
			}
			j.set(entry, func(a *computers.JoinAttempt) {
				a.State, a.NodeID, a.Detail = computersv1.JoinState_JOIN_STATE_APPROVED, event.NodeID, "Approved. Starting the existing Bridge agent service."
			})
			entry.readyOnce.Do(func() { close(entry.ready) })
		case "failed":
			code := failureCode(event.Code)
			_, detail := failedJoin(code)
			j.fail(entry, code, detail)
		}
	}
	waitErr := wait()
	j.mu.Lock()
	state := entry.attempt.State
	nodeID := entry.attempt.NodeID
	j.mu.Unlock()
	switch state {
	case computersv1.JoinState_JOIN_STATE_APPROVED:
		if waitErr != nil || readTrim(nodestate.ControlPlaneKeyPath(j.stateDir())) != inv.ControllerPublicKey || readTrim(nodestate.NodeIDPath(j.stateDir())) != nodeID {
			j.fail(entry, "mismatch", "The saved connection did not match the invitation. Check that both computers use the same release and the exact invitation, then review it again while it is still valid.")
		} else if err := j.reconnect(inv); err != nil {
			j.set(entry, func(a *computers.JoinAttempt) {
				a.State, a.Connected, a.Detail = computersv1.JoinState_JOIN_STATE_APPROVED, false, joinPendingActivation
			})
			_ = j.updateRecord(context.Background(), entry.attempt.ID, func(record *joinRecord) { record.ActivationFailed = true })
		} else {
			j.set(entry, func(a *computers.JoinAttempt) {
				a.Connected, a.Detail = true, "Approved. This computer is connected."
			})
			_ = j.updateRecord(context.Background(), entry.attempt.ID, func(record *joinRecord) { record.ActivationFailed = false })
		}
	case computersv1.JoinState_JOIN_STATE_WAITING:
		_, detail := failedJoin("unavailable")
		j.set(entry, func(a *computers.JoinAttempt) {
			a.State, a.Connected, a.Detail = computersv1.JoinState_JOIN_STATE_FAILED, false, detail
		})
	}
	entry.readyOnce.Do(func() { close(entry.ready) })
}

func (j *Joiner) reconnect(inv computers.JoinInvitation) error {
	if j.Reconnect == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return j.Reconnect(ctx, inv)
}

func failedJoin(code string) (computersv1.JoinState, string) {
	switch code {
	case "rejected":
		return computersv1.JoinState_JOIN_STATE_REFUSED, "The owner on the other computer said no. If they meant to approve, review this exact invitation again while it is still valid."
	case "expired":
		return computersv1.JoinState_JOIN_STATE_EXPIRED, "The request expired. Ask on the other computer for a new invitation, then review it."
	case "mismatch":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The controller did not match this invitation. Check that both computers use the same release and the exact invitation, then review it again while it is still valid."
	case "login":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The address opened a browser sign-in page or web page instead of Vrooli Bridge. A browser sign-in page cannot serve as an agent endpoint. On the controller, open Add a machine and use the connection details there, then review this exact invitation again while it is still valid."
	case "unreachable":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The controller could not be reached in time. Check that both computers are on the same network and that the controller's Add a machine screen shows a connection address for this network, then review this exact invitation again while it is still valid."
	case "refused":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The connection was refused at that address. On the controller, open Add a machine and review the connection details for a LAN address, then review this exact invitation again while it is still valid."
	case "untrusted":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The address could not be trusted or redirected somewhere else. Use the exact connection details from Add a machine on the controller. A browser sign-in page cannot serve as an agent endpoint. Make sure both computers use the same release, then review this exact invitation again while it is still valid."
	case "cancelled":
		return computersv1.JoinState_JOIN_STATE_CANCELLED, "You stopped this join."
	case "unavailable":
		return computersv1.JoinState_JOIN_STATE_FAILED, "The join could not reach the controller. Check that both computers are on the same network and that the controller's Add a machine screen shows a connection address for this network. A browser sign-in page cannot serve as an agent endpoint. Make sure both computers use the same release, then review this exact invitation again while it is still valid."
	default:
		return computersv1.JoinState_JOIN_STATE_FAILED, "The join could not finish. Check that both computers are on the same network and use the same release, then review this exact invitation again while it is still valid."
	}
}

// Get follows one invitation join, including an attempt remembered before a
// service restart. A durable approved agent is reported from its saved pin and
// node id; missing progress reports a safe next step and starts nothing.
func (j *Joiner) Get(ctx context.Context, id string) (computers.JoinAttempt, error) {
	j.mu.Lock()
	entry, ok := j.attempts[id]
	if !ok {
		j.mu.Unlock()
		record, found, err := j.readRecord(ctx, id)
		if err != nil {
			return computers.JoinAttempt{}, no(computers.NotNow, "The join record could not be read. Try again.")
		}
		if !found {
			return computers.JoinAttempt{}, no(computers.NotFound, "There is no such join.")
		}
		return j.recovered(record), nil
	}
	if entry.attempt.State == computersv1.JoinState_JOIN_STATE_WAITING && !entry.attempt.ExpiresAt.IsZero() && !j.now().Before(entry.attempt.ExpiresAt) {
		_, detail := failedJoin("expired")
		entry.attempt.State, entry.attempt.Detail, entry.attempt.Connected = computersv1.JoinState_JOIN_STATE_EXPIRED, detail, false
		stop := entry.stop
		entry.stop = nil
		j.mu.Unlock()
		if stop != nil {
			stop()
		}
		entry.cancel()
		j.ready(entry)
		j.mu.Lock()
	}
	got := entry.attempt
	failure := entry.failure
	controllerURL := entry.controllerURL
	j.mu.Unlock()
	if got.State == computersv1.JoinState_JOIN_STATE_FAILED && failure == "unreachable" {
		got.Detail = j.withLocalSuggestion(ctx, got.Detail, controllerURL)
	}
	return got, nil
}

// Cancel stops a waiting invitation join before approval. After a restart it
// stops only the remembered attempt and never touches the durable agent.
func (j *Joiner) Cancel(ctx context.Context, id string) error {
	j.mu.Lock()
	entry, ok := j.attempts[id]
	if !ok {
		j.mu.Unlock()
		record, found, err := j.readRecord(ctx, id)
		if err != nil {
			return no(computers.NotNow, "The join record could not be read. Try again.")
		}
		if !found {
			return no(computers.NotFound, "There is no such join.")
		}
		switch j.recovered(record).State {
		case computersv1.JoinState_JOIN_STATE_APPROVED, computersv1.JoinState_JOIN_STATE_EXPIRED, computersv1.JoinState_JOIN_STATE_CANCELLED:
			return no(computers.NotNow, joinAlreadyOver)
		}
		if err := j.updateRecord(ctx, id, func(record *joinRecord) { record.Cancelled = true }); err != nil {
			return no(computers.NotNow, "The join could not be stopped safely. Try again.")
		}
		return nil
	}
	waiting := entry.attempt.State == computersv1.JoinState_JOIN_STATE_WAITING
	j.mu.Unlock()
	if !waiting {
		return no(computers.NotNow, joinAlreadyOver)
	}
	j.stop(entry, computersv1.JoinState_JOIN_STATE_CANCELLED, "You stopped this join.")
	if err := j.updateRecord(ctx, id, func(record *joinRecord) { record.Cancelled = true }); err != nil {
		return no(computers.NotNow, "The join stopped, but its record could not be updated.")
	}
	return nil
}
