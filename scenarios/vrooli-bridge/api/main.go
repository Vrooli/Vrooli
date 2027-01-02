package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach/lantls"
	internalaccess "vrooli-bridge/internal/access"
	internalartifacts "vrooli-bridge/internal/artifacts"
	internalaudit "vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/cpkeys"
	"vrooli-bridge/internal/cprev"
	internalcredentialgrant "vrooli-bridge/internal/credentialgrant"
	"vrooli-bridge/internal/desktoplink"
	"vrooli-bridge/internal/hostbroker"
	internalinteractive "vrooli-bridge/internal/interactive"
	"vrooli-bridge/internal/lanlistener"
	internalmachines "vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/modules"
	"vrooli-bridge/internal/nodeauth"
	internalonboard "vrooli-bridge/internal/onboard"
	onboardssh "vrooli-bridge/internal/onboard/ssh"
	internalonboarding "vrooli-bridge/internal/onboarding"
	internaloperatorsession "vrooli-bridge/internal/operatorsession"
	internalpairing "vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	internalprovision "vrooli-bridge/internal/provision"
	internalqueue "vrooli-bridge/internal/queue"
	internalreadiness "vrooli-bridge/internal/readiness"
	internalreadings "vrooli-bridge/internal/readings"
	internalregistry "vrooli-bridge/internal/registry"
	internalrelay "vrooli-bridge/internal/relay"
	internalruns "vrooli-bridge/internal/runs"
	internalscenario "vrooli-bridge/internal/scenario"
	"vrooli-bridge/internal/server"
	internalsession "vrooli-bridge/internal/session"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	interactivev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/interactive"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	agentreadings "vrooli-bridge/agent/readings"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/scopecatalog"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/trustposture"
	mdns "github.com/vrooli/mdns-go"
	repocontract "github.com/vrooli/repo-contract-go"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	_ "modernc.org/sqlite"

	accessH "vrooli-bridge/handlers/access"
	artifactsH "vrooli-bridge/handlers/artifacts"
	attachedH "vrooli-bridge/handlers/attached"
	auditH "vrooli-bridge/handlers/audit"
	channelH "vrooli-bridge/handlers/channel"
	cleanupH "vrooli-bridge/handlers/cleanup"
	companionH "vrooli-bridge/handlers/companion"
	credentialgrantH "vrooli-bridge/handlers/credentialgrant"
	dispatchH "vrooli-bridge/handlers/dispatch"
	fleetH "vrooli-bridge/handlers/fleet"
	followH "vrooli-bridge/handlers/follow"
	gateH "vrooli-bridge/handlers/gate"
	healthH "vrooli-bridge/handlers/health"
	identityH "vrooli-bridge/handlers/identity"
	interactiveH "vrooli-bridge/handlers/interactive"
	machinesH "vrooli-bridge/handlers/machines"
	onboardH "vrooli-bridge/handlers/onboard"
	pairingH "vrooli-bridge/handlers/pairing"
	provisionH "vrooli-bridge/handlers/provision"
	queueH "vrooli-bridge/handlers/queue"
	readinessH "vrooli-bridge/handlers/readiness"
	readingsH "vrooli-bridge/handlers/readings"
	registryH "vrooli-bridge/handlers/registry"
	relayH "vrooli-bridge/handlers/relay"
	"vrooli-bridge/handlers/runaccess"
	runsH "vrooli-bridge/handlers/runs"
	scenarioH "vrooli-bridge/handlers/scenario"
	internalcompanion "vrooli-bridge/internal/companion"
	internalfollow "vrooli-bridge/internal/follow"
	"vrooli-bridge/internal/releasebootstrap"
	"vrooli-bridge/publicproxy"
)

func controlPlaneRepoDir() string {
	if dir := strings.TrimSpace(os.Getenv("BRIDGE_CP_REPO_DIR")); dir != "" {
		log.Printf("onboard working-tree source root: %s (BRIDGE_CP_REPO_DIR)", dir)
		return dir
	}
	// Lifecycle supplies VROOLI_ROOT even when the API process cwd is the
	// scenario module directory. Working-tree onboarding must snapshot that
	// authoritative checkout, including uncommitted generated contracts.
	dir := strings.TrimSpace(os.Getenv("VROOLI_ROOT"))
	log.Printf("onboard working-tree source root: %s (VROOLI_ROOT)", dir)
	return dir
}

// registrarAdapter bridges the registry service to the pairing domain's
// NodeRegistrar seam so pairing can create durable node records on redeem/
// approve without importing registry's proto-facing handler.
type registrarAdapter struct {
	svc internalregistry.Service
}

// pairingPendingJoinSource exposes the latest pending machine-initiated join
// request to readiness as candidate evidence, keeping readiness decoupled from
// the pairing repository schema.
type pairingPendingJoinSource struct {
	svc *internalpairing.Service
}

func (s pairingPendingJoinSource) PendingJoinCandidate(ctx context.Context) (readinessH.PendingJoinCandidate, bool, error) {
	requests, err := s.svc.ListRequests(ctx, false)
	if err != nil {
		return readinessH.PendingJoinCandidate{}, false, err
	}
	if len(requests) == 0 {
		return readinessH.PendingJoinCandidate{}, false, nil
	}
	latest := requests[0]
	return readinessH.PendingJoinCandidate{Name: latest.Name, Endpoint: latest.Endpoint, State: string(latest.Status)}, true, nil
}

type registryNodeKindResolver struct{ svc internalregistry.Service }

type scenarioResponseSink struct{ broker *internalscenario.Broker }

func (s scenarioResponseSink) Deliver(correlationID string, body []byte, reason string, timedOut, truncated bool, nodeID string) error {
	return s.broker.Deliver(nodeID, internalscenario.Response{CorrelationID: correlationID, Body: body, Error: reason, TimedOut: timedOut, Truncated: truncated})
}

func (r registryNodeKindResolver) NodeKind(ctx context.Context, nodeID string) (string, error) {
	node, err := r.svc.Get(ctx, nodeID)
	if err != nil {
		return "", err
	}
	return node.Kind, nil
}

func (r registryNodeKindResolver) NodeGeneration(ctx context.Context, nodeID string) (int64, bool, error) {
	node, err := r.svc.Get(ctx, nodeID)
	if err != nil {
		return 0, false, err
	}
	return node.EnrollmentGeneration, !node.RevokedAt.IsZero(), nil
}

func (a registrarAdapter) RegisterNodeWithCorrelation(ctx context.Context, facts internalpairing.NodeFacts, correlationID string) (string, error) {
	return a.registerNode(ctx, facts, correlationID)
}

func (a registrarAdapter) writeNodeScopes(ctx context.Context, nodeID string, scopes []string) error {
	node, err := a.svc.Get(ctx, nodeID)
	if err != nil {
		return err
	}
	_, err = a.svc.Update(ctx, internalregistry.UpdateInput{
		ID:           node.ID,
		Name:         node.Name,
		Kind:         node.Kind,
		Endpoint:     node.Endpoint,
		Capabilities: node.Capabilities,
		Scopes:       scopes,
		Revision:     node.Revision,
		// An update writes these too, so they are sent back as they are.
		ConfigurationOpID:  node.ConfigurationOpID,
		ConfigurationState: node.ConfigurationState,
		ConfigurationAt:    node.ConfigurationAt,
		ConfigurationUnmet: node.ConfigurationUnmet,
	})
	return err
}

func (a registrarAdapter) registerNode(ctx context.Context, facts internalpairing.NodeFacts, correlationID string) (string, error) {
	node, err := a.svc.Register(ctx, internalregistry.RegisterInput{
		Name:                 facts.Name,
		OS:                   facts.OS,
		Arch:                 facts.Arch,
		MachineArch:          facts.MachineArch,
		BinaryArch:           facts.BinaryArch,
		Endpoint:             facts.Endpoint,
		Capabilities:         facts.Capabilities,
		Scopes:               facts.Scopes,
		PairingCorrelationID: correlationID,
	})
	if err != nil {
		return "", err
	}
	return node.ID, nil
}

func (a registrarAdapter) NodeName(ctx context.Context, nodeID string) (string, error) {
	node, err := a.svc.Get(ctx, nodeID)
	if err != nil {
		return "", err
	}
	return node.Name, nil
}

func (a registrarAdapter) AddNodeScopes(ctx context.Context, nodeID string, scopes []string) error {
	node, err := a.svc.Get(ctx, nodeID)
	if err != nil {
		return err
	}
	if slices.Contains(node.Scopes, "*") {
		return nil
	}
	if slices.Contains(scopes, "*") {
		return a.writeNodeScopes(ctx, nodeID, internalpairing.JoinScopes())
	}
	merged := slices.Clone(node.Scopes)
	for _, scope := range scopes {
		if !slices.Contains(merged, scope) {
			merged = append(merged, scope)
		}
	}
	if len(merged) == len(node.Scopes) {
		return nil
	}
	return a.writeNodeScopes(ctx, nodeID, merged)
}

func (a registrarAdapter) FindNodeByPairingCorrelation(ctx context.Context, correlationID string) (string, error) {
	node, err := a.svc.GetByPairingCorrelation(ctx, correlationID)
	if err != nil {
		return "", err
	}
	return node.ID, nil
}

// controlPlaneNodes names the registry records that stand for this host.
func controlPlaneNodes(svc internalregistry.Service) func(context.Context) []string {
	return func(ctx context.Context) []string {
		nodes, err := svc.List(ctx)
		if err != nil {
			return nil
		}
		var ids []string
		for _, node := range nodes {
			if node.Kind == internalregistry.KindControlPlane && !node.Revoked() {
				ids = append(ids, node.ID)
			}
		}
		return ids
	}
}

// cpKeyDir resolves the directory the control plane's long-lived Ed25519
// identity key is persisted in (internal/cpkeys). It mirrors sqliteDSN's
// resolution so the key lands in the same variant-aware namespace as the DB
// (shadow-safe). A BRIDGE_CP_KEY_DIR env override wins for tests/ops.
func cpKeyDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("BRIDGE_CP_KEY_DIR")); dir != "" {
		return dir, nil
	}
	return dataDir("control-plane-keys")
}

// dataDir is a directory in this scenario's own storage, in the same
// variant-aware namespace as the database.
func dataDir(name string) (string, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return "", fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("vrooli-bridge")
	if err != nil {
		return "", fmt.Errorf("resolve vrooli-bridge storage namespace: %w", err)
	}
	path, err := resolver.Path(
		storage.Options{ScenarioID: scenarioID},
		storage.ClassData,
		filepath.Join(name, ".keep"),
	)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", name, err)
	}
	return filepath.Dir(path), nil
}

// bootstrapScriptPath resolves the local path to the node bootstrap script the
// onboard orchestrator copies to each host. Resolution order: the explicit
// BRIDGE_BOOTSTRAP_SCRIPT override, scenario/repository roots supplied by the
// lifecycle, the executable location, and finally the working directory. The
// lifecycle deliberately starts API steps from the API module directory, so a
// working-directory-only lookup is not portable across supported launchers.
// A missing script is a hard configuration error surfaced at boot.
func bootstrapScriptPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("BRIDGE_BOOTSTRAP_SCRIPT")); p != "" {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(p)
			if err != nil {
				return "", err
			}
			return abs, nil
		}
		return "", fmt.Errorf("configured BRIDGE_BOOTSTRAP_SCRIPT is not a file: %s", p)
	}
	workDir, _ := os.Getwd()
	exe, _ := os.Executable()
	candidates := bootstrapScriptCandidates(
		workDir,
		strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_DIR")),
		strings.TrimSpace(os.Getenv("SCENARIO_PATH")),
		strings.TrimSpace(os.Getenv("VROOLI_ROOT")),
		exe,
	)
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(c)
			if err != nil {
				return "", err
			}
			return abs, nil
		}
	}
	return "", fmt.Errorf("node bootstrap script not found (set BRIDGE_BOOTSTRAP_SCRIPT); looked in %v", candidates)
}

// bootstrapScriptCandidates keeps path discovery deterministic and testable.
// Environment-provided roots are preferred over process cwd because lifecycle
// and service managers may launch the same binary from different directories.
func bootstrapScriptCandidates(workDir, scenarioDir, scenarioPath, repoRoot, executable string) []string {
	var candidates []string
	add := func(path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		candidates = append(candidates, filepath.Clean(path))
	}
	for _, dir := range []string{scenarioDir, scenarioPath} {
		add(filepath.Join(dir, "bootstrap", "bootstrap.sh"))
	}
	add(filepath.Join(repoRoot, "scenarios", "vrooli-bridge", "bootstrap", "bootstrap.sh"))
	if strings.TrimSpace(executable) != "" {
		exeDir := filepath.Dir(executable)
		add(filepath.Join(exeDir, "..", "bootstrap", "bootstrap.sh"))
		add(filepath.Join(exeDir, "bootstrap", "bootstrap.sh"))
	}
	add(filepath.Join(workDir, "bootstrap", "bootstrap.sh"))
	add(filepath.Join(workDir, "scenarios", "vrooli-bridge", "bootstrap", "bootstrap.sh"))
	return candidates
}

// deriveControlPlaneURL builds the dial-back URL nodes use to reach this
// control plane when neither the request nor BRIDGE_CONTROL_PLANE_URL names
// one. It pairs the primary outbound IP (reachable from LAN nodes, unlike
// localhost) with the port this process serves on — the same API_PORT
// resolution api-core/server uses. The Bridge manifest reserves 18767; retain
// the same value here for direct binary runs outside lifecycle injection.
//
// Do not replace the address with "<hostname>.local" automatically. A local
// self-check cannot prove how remote macOS nodes resolve mDNS: with multiple
// interfaces Avahi can advertise a Docker bridge or IPv6-only records, which
// leaves nodes dialing an unreachable address after an upgrade. Operators who
// want a stable hostname configure a managed DNS name or DHCP reservation via
// BRIDGE_CONTROL_PLANE_URL or the readiness endpoint instead.
func deriveControlPlaneURL() string {
	port := strings.TrimSpace(os.Getenv("API_PORT"))
	if port == "" {
		port = "18767"
	}
	ip, err := resolveOutboundIP(net.Dial)
	if err != nil {
		log.Printf("control-plane address is not routable: %v; using loopback for local onboarding", err)
	}
	return controlPlaneURLForIP(ip, port)
}

func controlPlaneURLForIP(ip, port string) string {
	if strings.TrimSpace(ip) == "" {
		ip = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(ip, port)
}

func canonicalControlPlaneEndpoint() (string, string) {
	if configured := strings.TrimSpace(os.Getenv("BRIDGE_CONTROL_PLANE_URL")); configured != "" {
		return configured, "configured"
	}
	if tunnel := strings.TrimSpace(os.Getenv("BRIDGE_TUNNEL_URL")); tunnel != "" {
		return tunnel, "tunnel"
	}
	return deriveControlPlaneURL(), "derived"
}

func startMDNSResponder(logger *log.Logger) *mdns.Responder {
	enabled := true
	if raw := strings.TrimSpace(os.Getenv("BRIDGE_MDNS_ADVERTISE")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			enabled = parsed
		}
	}
	controlPlaneURL, _ := canonicalControlPlaneEndpoint()
	ip, err := resolveOutboundIP(net.Dial)
	if err != nil {
		logger.Printf("mDNS default-route address is unavailable: %v; using interface candidates when available", err)
	}
	candidates, candidatesErr := outboundIPs()
	if candidatesErr == nil && len(candidates) > 0 {
		if err != nil || ip == "127.0.0.1" {
			ip = candidates[0]
		}
	}
	txt := map[string]string{}
	if len(candidates) > 0 {
		txt["addresses"] = strings.Join(candidates, ",")
	}
	// A computer about to join shows this name, so a person can tell which
	// Bridge it found.
	if name, err := os.Hostname(); err == nil {
		txt["name"] = name
	}
	responder := mdns.NewResponder(mdns.ResponderConfig{
		Service:  "_vrooli-bridge._tcp.local",
		Instance: "vrooli-bridge",
		Host:     "vrooli-bridge.local",
		Port:     bridgeAPIPort(),
		Address:  net.ParseIP(ip),
		URL:      controlPlaneURL,
		TXT:      txt,
	})
	if !enabled {
		return responder
	}
	if err := responder.Start(context.Background()); err != nil {
		logger.Printf("mDNS advertisement disabled: %v", err)
	}
	return responder
}

// followInterval is how often followed branches are checked
// (BRIDGE_FOLLOW_INTERVAL, a Go duration; default five minutes).
func followInterval() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("BRIDGE_FOLLOW_INTERVAL")); raw != "" {
		if value, err := time.ParseDuration(raw); err == nil && value >= time.Minute {
			return value
		}
	}
	return 5 * time.Minute
}

func bridgeAPIPort() int {
	port, err := strconv.Atoi(strings.TrimSpace(os.Getenv("API_PORT")))
	if err != nil || port <= 0 || port > 65535 {
		return 18767
	}
	return port
}

// outboundIP returns the IP of the interface holding the default route. The
// UDP "dial" never sends a packet — it only asks the kernel which source
// address it would pick for a non-routable TEST-NET-1 destination. Hosts with
// no default route (fully offline) fall back to loopback, which still serves
// the onboard-this-same-machine case.
func outboundIP() string {
	ip, _ := resolveOutboundIP(net.Dial)
	return ip
}

func resolveOutboundIP(dial func(string, string) (net.Conn, error)) (string, error) {
	conn, err := dial("udp", "192.0.2.1:9")
	if err != nil {
		return "127.0.0.1", fmt.Errorf("default route probe failed: %w", err)
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsUnspecified() {
		return addr.IP.String(), nil
	}
	return "127.0.0.1", errors.New("default route probe returned no usable source address")
}

func outboundIPs() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	return collectInterfaceIPs(interfaces, func(iface net.Interface) ([]net.Addr, error) {
		return iface.Addrs()
	})
}

func collectInterfaceIPs(interfaces []net.Interface, addresses func(net.Interface) ([]net.Addr, error)) ([]string, error) {
	seen := map[string]struct{}{}
	var candidates []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := addresses(iface)
		if err != nil {
			return nil, fmt.Errorf("read addresses for %s: %w", iface.Name, err)
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ip == nil || ip.IsUnspecified() || ip.IsLoopback() {
				continue
			}
			value := ip.String()
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			candidates = append(candidates, value)
		}
	}
	sort.Strings(candidates)
	return candidates, nil
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "vrooli-bridge"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "vrooli-bridge",
		MaxOpenConns: 8,
		MaxIdleConns: 8,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	if err := sqlitemaintenance.Initialize(context.Background(), db); err != nil {
		_ = db.Close()
		log.Fatalf("SQLite reclamation initialization failed: %v", err)
	}

	// Column-evolution migrations run BEFORE EnsureSchemas so an existing DB is at
	// the declared shape before EnsureSchemas' drift check verifies it (adding a
	// column to a CREATE TABLE IF NOT EXISTS is a silent no-op on a DB that already
	// has the table). Guarded + idempotent: a fresh DB has no table yet and skips.
	if err := internalonboard.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("onboard schema migration failed: %v", err)
	}
	if err := internalcredentialgrant.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("credential grant schema migration failed: %v", err)
	}
	if err := internalregistry.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("registry schema migration failed: %v", err)
	}
	if err := internalpairing.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("pairing schema migration failed: %v", err)
	}
	if err := internalmachines.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("machine schema migration failed: %v", err)
	}
	if err := internalruns.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("runs schema migration failed: %v", err)
	}
	if err := internalrelay.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("relay schema migration failed: %v", err)
	}
	if err := internalartifacts.Migrate(context.Background(), db.Primary()); err != nil {
		log.Fatalf("artifacts schema migration failed: %v", err)
	}
	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	relayCommandStore, err := internalrelay.NewSQLiteCommandStore(db.Primary())
	if err != nil {
		log.Fatalf("relay command store initialization failed: %v", err)
	}
	if err := dropRedundantIndexes(context.Background(), db.Primary()); err != nil {
		log.Fatalf("redundant index cleanup failed: %v", err)
	}
	if err := internalmachines.BackfillLegacy(context.Background(), db.Primary()); err != nil {
		log.Fatalf("machine legacy backfill failed: %v", err)
	}

	// Retention uses a separate SQLite handle so batched audit pruning cannot
	// occupy the serving pool. WAL permits readers to continue while the short
	// delete transactions run. Schema initialization must complete first so the
	// startup cycle is valid on a fresh installation.
	retentionDB, retentionErr := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "vrooli-bridge",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	var retentionManager *retention.Manager
	if retentionErr != nil {
		log.Printf("audit retention unavailable: %v", retentionErr)
	} else if manager, managerErr := retention.NewForScenario(retention.ScenarioConfig{
		ManifestPath: bridgeManifestPath(),
		Scenario:     "vrooli-bridge",
		OpenDatabase: func(string) (retention.Execer, error) { return retentionDB.Primary(), nil },
		RunOnStart:   true,
		Logger:       slog.Default(),
	}); managerErr != nil {
		log.Printf("audit retention unavailable: %v", managerErr)
		_ = retentionDB.Close()
		retentionDB = nil
	} else {
		retentionManager = manager
		retentionManager.Start(context.Background())
	}

	clk := schedule.System()
	logger := log.Default()
	mdnsResponder := startMDNSResponder(logger)

	// Owner identity is resolved against scenario-authenticator (the "Owner →
	// control plane" boundary, SECURITY.md). The resolver finds the
	// authenticator's URL by name via api-core/discovery (no env var); the
	// client verifies owner JWTs offline against its published RS256 key.
	authResolver := discovery.NewResolver(discovery.ResolverConfig{})
	posture, err := trustposture.LoadWorkingTree()
	if err != nil {
		log.Fatalf("load trust posture: %v", err)
	}
	postureDefaults, err := trustposture.DefaultsFor(posture.Posture)
	if err != nil {
		log.Fatalf("resolve trust posture defaults: %v", err)
	}
	operatorSessionStore := internaloperatorsession.NewSQLiteRepository(db)
	var breakGlassPublic []byte
	publicKeyPath := strings.TrimSpace(os.Getenv("VROOLI_BREAK_GLASS_PUBLIC_KEY"))
	if publicKeyPath == "" {
		if paths, pathErr := trustposture.ResolveKeyPaths(); pathErr == nil {
			publicKeyPath = paths.Public
		}
	}
	if publicKeyPath != "" {
		breakGlassPublic, err = os.ReadFile(publicKeyPath)
		if err != nil {
			if !os.IsNotExist(err) {
				log.Fatalf("read pinned break-glass public key: %v", err)
			}
		}
	}
	authClient := auth.NewClient(auth.ClientConfig{
		Resolver:            authResolver,
		JWKSGrace:           postureDefaults.JWKSCacheGrace,
		BreakGlassPublicKey: breakGlassPublic,
		BreakGlassAudience:  strings.TrimSpace(os.Getenv("VROOLI_BREAK_GLASS_AUDIENCE")),
		BreakGlassTarget:    strings.TrimSpace(os.Getenv("VROOLI_BREAK_GLASS_TARGET")),
		LocalSessions:       operatorSessionStore,
	})

	// The presence hub is the in-memory view of which nodes hold a dial-out
	// channel and their self-reported health. It is shared with the registry
	// read path (which overlays live online/offline onto stored nodes) and the
	// channel handler (which opens a Conn per dial-out connection).
	watchdogConfig := internalqueue.WatchdogConfigFromEnv()
	presenceHub := presence.NewHub(clk, presence.WithHeartbeatStaleAfter(watchdogConfig.PresenceStaleAfter))

	// The channel handler persists last-seen onto the registry's nodes table via
	// the repository's TouchLastSeen seam. It shares the same db/table the
	// registry module reads, so a heartbeat's last-seen is visible immediately.
	nodeLastSeen := internalregistry.NewSQLiteRepository(db, clk)

	// Pairing (OT-P0-002): the pairing service mints/burns codes and stores node
	// credentials. It registers redeeming nodes through the registry service
	// (the NodeRegistrar seam), and its repository stores the public keys
	// and handles cleanup after a registry revoke.
	cpKeyDir, err := cpKeyDir()
	if err != nil {
		log.Fatalf("resolve control-plane key dir: %v", err)
	}
	cpKeypair, err := cpkeys.LoadOrCreate(cpKeyDir)
	if err != nil {
		log.Fatalf("load control-plane identity key: %v", err)
	}
	pairingRepo := internalpairing.NewSQLiteRepository(db, clk)
	// One registry service instance is shared by the pairing registrar (creates
	// node records on redeem) and the dispatch handler (reads node scopes to
	// authorize a job). Both read/write the same `nodes` table.
	repoRoot, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		log.Fatalf("locate repository for node grant validation: %v", err)
	}
	grantCatalog, err := scopecatalog.BuildResilient(repoRoot)
	var grantValidator func([]string) error
	if err != nil {
		// A malformed scenario manifest must not take the fleet control plane
		// down. Registry and health remain available for diagnosis, while all
		// scope-bearing writes and execution services fail closed below.
		log.Printf("degraded catalog: node grants and dispatch unavailable: %v", err)
	} else {
		grantValidator = internalregistry.NewCatalogGrantValidator(grantCatalog)
	}
	registryOpts := []internalregistry.Option{internalregistry.WithEnrollmentKeys(pairingRepo)}
	if grantValidator != nil {
		registryOpts = append(registryOpts, internalregistry.WithGrantValidator(grantValidator))
	}
	registrySvc := internalregistry.NewService(nodeLastSeen, registryOpts...)
	registrar := registrarAdapter{svc: registrySvc}
	// The four basics of every joined machine, held in memory. The host this
	// API runs on is read here when it has no agent of its own reporting.
	nodeReadings := internalreadings.NewStore(clk.Now)
	go nodeReadings.CoverHost(context.Background(), agentreadings.New(), controlPlaneNodes(registrySvc))
	pairingOpts := make([]internalpairing.Option, 0, 1)
	if grantValidator != nil {
		pairingOpts = append(pairingOpts, internalpairing.WithGrantValidator(grantValidator))
	}
	pairingOpts = append(pairingOpts, internalpairing.WithConfirmationKey(cpKeypair.PublicKeyBase64()))
	pairingOpts = append(pairingOpts, internalpairing.WithConnected(presenceHub.IsOnline))
	pairingSvc := internalpairing.NewService(pairingRepo, registrar, clk, pairingOpts...)
	// Both active registry membership and a live pairing key are required.
	// A durable revoke still closes authentication if key cleanup fails.
	nodeVerifier := nodeauth.NewVerifier(registrySvc)
	grantSvc := internalcredentialgrant.NewService(
		internalcredentialgrant.NewSQLiteRepository(db, clk.Now),
		registryNodeKindResolver{svc: registrySvc},
		clk.Now,
	)
	grantHandler := credentialgrantH.NewHandler(credentialgrantH.ModuleDeps{
		Service: grantSvc, Presence: presenceHub, Signer: cpKeypair,
		SealingPublicKey: pairingSvc.SealingPublicKey, NodeVerifier: nodeVerifier, Logger: logger,
		ResolveValue: func(ctx context.Context, logicalID, field string) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity(logicalID)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, field)
		},
		ProvisionValue: func(ctx context.Context, logicalID, field, value string) error {
			authority, err := credentialauthority.Default()
			if err != nil {
				return err
			}
			identity, err := credentialauthority.ParseIdentity(logicalID)
			if err != nil {
				return err
			}
			return authority.Put(identity, field, value)
		},
	})
	if _, err := pairingSvc.ReconcileEnrollments(context.Background()); err != nil {
		log.Fatalf("pairing enrollment reconciliation failed: %v", err)
	}

	// Audit (OT-P0-008): the append-only accountability substrate. Construct it
	// before queue restoration so boot reconciliation can account for every run
	// it terminates.
	var auditStore internalaudit.Store = internalaudit.NewSQLiteStore(db, clk)
	if endpoint := strings.TrimSpace(os.Getenv("VROOLI_WORKSPACE_SANDBOX_AUDIT_URL")); endpoint != "" {
		auditStore = &internalaudit.HTTPStore{Endpoint: endpoint}
		log.Printf("audit: workspace-sandbox sink enabled at %s", endpoint)
	}
	sessionManager := internalsession.NewManager(clk, auditStore)
	presenceHub.SetOfflineHook(func(nodeID string) {
		// A dial-out channel can disappear briefly while the agent reconnects.
		// Keep the PTY and its bounded scrollback alive during that repair window;
		// only a node that remains offline past the grace period gets a typed,
		// auditable terminal outcome.
		go func() {
			time.Sleep(90 * time.Second)
			if !presenceHub.IsOnline(nodeID) {
				sessionManager.CloseByNode(context.Background(), nodeID, "node_channel_lost")
			}
		}()
	})
	pushSession := func(ctx context.Context, nodeID, sessionID string, frame *sessionv1.Frame) error {
		payload, marshalErr := channelsign.Marshal(cpKeypair, &channelv1.ServerFrame{
			Payload: &channelv1.ServerFrame_Session{Session: &sharedv1.SessionFrame{SessionId: sessionID, Frame: frame}},
		})
		if marshalErr != nil {
			return marshalErr
		}
		if delivered := presenceHub.Push(nodeID, payload); delivered == 0 {
			return fmt.Errorf("node %q has no live channel", nodeID)
		}
		return nil
	}

	// Runs (OT-P0-005): a single durable-run service instance is shared by the
	// runs handler (operator verbs + node-facing ReportRunEvent ingest) and the
	// dispatch handler (Create), so the in-memory block-once waiter and
	// live-event subscriber coordination is one coherent instance.
	//
	// queue (OT-P1-004): the per-node job scheduler sits on the dispatch → push
	// path (bounded concurrency + fair FIFO) and is shared with the runs terminal
	// hook (free a slot + promote the next queued job when a run finishes) and
	// AbortRun's node-cancel push. The hook closure captures the `scheduler` var,
	// assigned just below, so the runs service and the scheduler reference each
	// other without a construction cycle.
	var scheduler *internalqueue.Scheduler
	runsSvc := internalruns.NewService(
		internalruns.NewSQLiteRepository(db, clk), clk,
		internalruns.WithCanceller(queueH.NewChannelCanceller(presenceHub, cpKeypair)),
		internalruns.WithTerminalHook(func(ctx context.Context, run internalruns.Run) {
			if scheduler != nil {
				scheduler.Complete(ctx, run.NodeID, run.ID)
			}
		}),
	)
	durableQueue := queueH.NewDurableStore(runsSvc)
	queuePusher := queueH.NewChannelPusher(presenceHub, cpKeypair, dispatchH.NodeReader(registrySvc))
	if reconciled, reconcileErr := internalqueue.Reconcile(
		context.Background(), durableQueue, presenceHub, queuePusher, clk,
		queueH.NewChannelCanceller(presenceHub, cpKeypair),
	); reconcileErr != nil {
		log.Fatalf("queue reconciliation failed: %v", reconcileErr)
	} else {
		for _, outcome := range reconciled {
			auditOutcome := internalaudit.OutcomeAccepted
			if outcome.Terminal {
				auditOutcome = internalaudit.OutcomeFailed
			}
			if _, auditErr := auditStore.Append(context.Background(), internalaudit.Record{
				Action: internalaudit.ActionDispatch, Actor: "system:reconcile", NodeID: outcome.NodeID,
				Outcome: auditOutcome, Detail: "delivery reconciliation: " + outcome.Reason,
				RunID: outcome.RunID,
			}); auditErr != nil {
				log.Printf("queue reconciliation audit for %q failed: %v", outcome.RunID, auditErr)
			}
		}
	}
	scheduler, err = internalqueue.NewSchedulerWithStore(
		queuePusher, queueH.NewAborter(runsSvc), clk, 0,
		durableQueue,
	)
	if err != nil {
		log.Fatalf("queue projection restore failed: %v", err)
	}
	// Reconciliation deliberately leaves queued work to the scheduler so boot
	// cannot bypass the per-node concurrency bound. Promote restored work for
	// nodes that are already online; future reconnects use the heartbeat hook below.
	if available, ok := queuePusher.(internalqueue.Availability); ok {
		for _, nodeQueue := range scheduler.Snapshot("") {
			if available.IsAvailable(nodeQueue.NodeID) {
				scheduler.Promote(context.Background(), nodeQueue.NodeID)
			}
		}
	}
	folderDir, err := dataDir("folder-transfers")
	if err != nil {
		log.Fatalf("folder transfers: %v", err)
	}
	folderService := artifactsH.NewFolderService(db, clk.Now, registrySvc, registrySvc, presenceHub, cpKeypair, folderDir, logger)
	folderService.Start(context.Background(), 20*time.Second)
	presenceHub.SetWorkReadyHook(func(nodeID string) {
		scheduler.Promote(context.Background(), nodeID)
	})
	presenceHub.SetOnlineHook(func(nodeID string) {
		folderService.NodeOnline(nodeID)
		if grantHandler != nil {
			go func() {
				if syncErr := grantHandler.SyncNode(context.Background(), nodeID); syncErr != nil {
					logger.Printf("credential grants: sync node %q: %v", nodeID, syncErr)
				}
			}()
		}
	})
	watchdog := internalqueue.NewWatchdog(durableQueue, scheduler, queueH.NewAborter(runsSvc), clk,
		watchdogConfig, func(outcome internalqueue.Reconciliation) {
			auditOutcome := internalaudit.OutcomeAccepted
			if outcome.Terminal {
				auditOutcome = internalaudit.OutcomeFailed
			}
			if _, auditErr := auditStore.Append(context.Background(), internalaudit.Record{
				Action: internalaudit.ActionDispatch, Actor: "system:watchdog", NodeID: outcome.NodeID,
				Outcome: auditOutcome, Detail: "delivery watchdog: " + outcome.Reason,
				RunID: outcome.RunID,
			}); auditErr != nil {
				log.Printf("queue watchdog audit for %q failed: %v", outcome.RunID, auditErr)
			}
		})
	watchdog.Start(context.Background())

	// revResolver (phase 6): resolves the revision an onboarding/provisioning op
	// pins to. By default that is the control plane's EXACT current commit
	// (`git rev-parse HEAD`), so nodes never drift from the control plane; the
	// "@cp" sentinel expands to it, a bad ref is rejected with a friendly boundary
	// error, and a commit that was never pushed fails preflight with push-first
	// guidance. It is shared by onboard, provision, and (via provision) fleet roll
	// so all three behave identically. git discovers the monorepo root from the
	// working directory; BRIDGE_CP_REPO_DIR / BRIDGE_CP_GIT_REMOTE override.
	revResolver := cprev.New()

	// provision (OT-P0-006): the PRIVILEGED tier. Built once here so the same
	// instance backs both the provision handler (operator verbs + node ingest)
	// and the fleet roll's provisioner adapter — the in-memory op coordination
	// stays coherent across both call sites.
	provisionSvc := provisionH.NewService(db, clk, registrySvc, presenceHub, auditStore, cpKeypair,
		internalprovision.WithRevisionResolver(revResolver))
	sshStateDir, err := onboardssh.ResolveStateDir()
	if err != nil {
		log.Fatalf("resolve onboarding SSH state dir: %v", err)
	}
	sshSvc := onboardssh.NewService(sshStateDir)
	checkoutCopyDir, err := internalonboard.ResolveCopyDir()
	if err != nil {
		log.Fatal(err)
	}
	cleanupSvc := cleanupH.NewService(db, clk, registrySvc, pairingSvc, presenceHub, auditStore, cpKeypair, sshSvc)

	// onboard (phase 5): the orchestration tier. It drives a raw SSH host to a
	// paired, ONLINE, auto-starting fleet agent as a durable, server-owned op
	// (SSH first-touch → push bootstrap script → remote bootstrap → verify
	// online). The owner SSH password is request-scoped and zeroed by the SSH
	// key install; the single-use pairing code is issued server-side (pairingSvc)
	// and injected into the remote bootstrap over stdin (never argv/logs). It
	// owns its durable op tables and reconciles ops orphaned by a restart at boot.
	bootstrapScript, err := bootstrapScriptPath()
	if err != nil {
		log.Fatalf("resolve node bootstrap script: %v", err)
	}
	// The onboard service shares the revision resolver (default/@cp/preflight) and
	// picks up an optional default control-plane URL from BRIDGE_CONTROL_PLANE_URL
	// so an operator can omit control_plane_url when the control plane knows its
	// own public URL.
	// Working-tree source mode ships a copy of the control plane's LOCAL tree to
	// the node over SSH (owner development/validation mode). The snapshotter enumerates the
	// same checkout the revision resolver reads (BRIDGE_CP_REPO_DIR or the process
	// working directory). The node-revision recorder stamps the node record with the
	// provenance the op brought it to so `nodes`/fleet UI render a dirty node loudly.
	readinessEndpoint, readinessSource := canonicalControlPlaneEndpoint()
	fallbackMode := "lan"
	if readinessSource == "tunnel" {
		fallbackMode = "tunnel"
	}
	endpointStore := internalreadiness.NewStore(db, internalreadiness.Endpoint{URL: readinessEndpoint, Mode: fallbackMode, Source: readinessSource})
	controllerRoot := controlPlaneRepoDir()
	interactiveAdmission := internalinteractive.NewAdmission()
	updates := desktoplink.AgentUpdates{
		Build: internalonboard.NewPairedAgentBuilder(controllerRoot),
		Idle: func(ctx context.Context, node string) bool {
			if sessionManager.HasOpenSession(node) || interactiveAdmission.HasOpenChannel(node) {
				return false
			}
			active, err := runsSvc.List(ctx, internalruns.ListFilter{NodeID: node, Limit: 1, Statuses: []internalruns.RunStatus{
				internalruns.StatusQueued, internalruns.StatusPushed, internalruns.StatusAcked, internalruns.StatusRunning, internalruns.StatusCancelRequested,
			}})
			return err == nil && len(active) == 0
		},
	}
	desktopLinks := desktoplink.New(db, internalmachines.NewService(internalmachines.NewSQLiteRepository(db, clk)), registrySvc, sshSvc, cpKeypair, presenceHub.IsOnline, logger, updates)
	onboardOpts := []internalonboard.Option{
		internalonboard.WithDesktopLink(desktopLinks.ConnectPaired),
		internalonboard.WithReturnPath(onboardH.NewReturnPath(desktopLinks)),
		internalonboard.WithRevisionResolver(revResolver),
		internalonboard.WithProtectionProvisioner(onboardH.NewProtectionProvisioner(cleanupSvc)),
		internalonboard.WithCredentialStoreEscrow(onboardH.NewCredentialStoreEscrow()),
		internalonboard.WithNodeStoreGrant(onboardH.NewNodeStoreGrantEnsurer(grantSvc, grantHandler.SyncNode)),
		internalonboard.WithWorkingTreeSource(internalonboard.NewWorkingTreeSource(controllerRoot, checkoutCopyDir)),
		internalonboard.WithArtifactBuilder(internalonboard.NewArtifactBuilder(sshStateDir)),
		internalonboard.WithAppPackager(internalonboard.NewAppPackager(controllerRoot)),
		internalonboard.WithNodeRevisionRecorder(onboardH.NewNodeRevisionRecorder(registrySvc)),
		internalonboard.WithEndpointResolver(func(ctx context.Context) (string, string, error) {
			selected, err := endpointStore.Resolve(ctx)
			return selected.URL, selected.Mode, err
		}),
		internalonboard.WithFirewallAdmitter(internalonboard.FirewallAdmitterFunc(func(ctx context.Context, candidateIP string) (internalonboard.FirewallAdmissionResult, error) {
			result, err := hostbroker.NewSocketClient().Call(ctx, hostbroker.AdmissionRequest("bridge.ufw.allow", "onboard-auto-"+candidateIP, candidateIP))
			return internalonboard.FirewallAdmissionResult{Status: result.Status, Code: result.Code, Changed: result.Changed, Managed: result.Evidence.Managed}, err
		})),
	}
	// The configuration handoff resolves vrooli-onboarding and its credential
	// on every operation. Resolving once here left a Bridge that started before
	// onboarding was reachable, or without VROOLI_ONBOARDING_API_TOKEN (the
	// normal lifecycle start), pairing-only until its next restart — and the
	// failure then blamed the target. The credential falls back to the local
	// owner session, which onboarding accepts from loopback.
	onboardOpts = append(onboardOpts, internalonboard.WithOnboardingHandoff(internalonboarding.HTTPHandoffClient{
		ResolveEndpoint: func(ctx context.Context) (string, error) {
			resolveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return discovery.ResolveScenarioURLDefault(resolveCtx, "vrooli-onboarding")
		},
		ResolveToken: func(context.Context) (string, error) {
			for _, key := range []string{"VROOLI_ONBOARDING_API_TOKEN", "VROOLI_API_TOKEN"} {
				if token := strings.TrimSpace(os.Getenv(key)); token != "" {
					return token, nil
				}
			}
			return internalonboarding.LocalOwnerCredential()
		},
	}))
	log.Printf("onboard: configuration handoff resolves vrooli-onboarding and its credential per operation")
	if cpURL, source := canonicalControlPlaneEndpoint(); source == "configured" {
		onboardOpts = append(onboardOpts, internalonboard.WithDefaultControlPlaneURL(cpURL))
	} else {
		// Zero-config default: the control plane knows its own address, so a
		// bare start (no env, no per-request control_plane_url) must still
		// onboard instead of failing validation. Per-request and env values
		// always win over this derivation.
		derived := cpURL
		log.Printf("onboard: default control-plane URL derived as %s (override per request or with BRIDGE_CONTROL_PLANE_URL)", derived)
		onboardOpts = append(onboardOpts, internalonboard.WithDefaultControlPlaneURL(derived))
	}
	onboardSvc := onboardH.NewServiceWithRegistry(db, clk, pairingSvc, presenceHub, sshSvc, bootstrapScript, registrySvc, onboardOpts...)
	if n, rerr := onboardSvc.ResumeInterrupted(context.Background()); rerr != nil {
		log.Printf("onboard: reconcile interrupted ops failed: %v", rerr)
	} else if n > 0 {
		log.Printf("onboard: marked %d interrupted onboarding op(s) FAILED (safe to retry)", n)
	}

	// dispatch (OT-P0-004): the allowlist gate, built once here so the SAME
	// instance backs both the dispatch handler and the gate domain's runner
	// adapter — every cross-OS gate validation run flows through the same
	// allowlist + per-node scopes + audit gate as any other job.
	dispatchSvc := dispatchH.NewService(registrySvc, runsSvc, auditStore, presenceHub, scheduler, grantSvc)
	// Relay reuses the same node reader, presence gate, manifest-derived
	// admission, signed channel transport, and append-only audit sink. Its
	// response broker is wired into the node-facing Presence RPC below, so a
	// caller cancellation and a node terminal response share one correlation.
	relayBroker := internalrelay.NewBroker()
	relaySvc := relayH.NewService(
		registrySvc, presenceHub, auditStore,
		queueH.NewChannelRelayPusher(presenceHub, cpKeypair), relayBroker,
		internalrelay.WithCommandStore(relayCommandStore),
	)
	accessSvc := internalaccess.NewService(internalaccess.Config{
		Store: internalaccess.NewStore(db), Nodes: registrySvc, Send: accessH.NewSender(presenceHub, cpKeypair), Logger: logger, Now: clk.Now,
		Health: presenceHub.Health,
	})
	go accessSvc.Run(context.Background())
	scenarioBroker := internalscenario.NewBroker()
	scenarioSvc := scenarioH.NewService(
		registrySvc, presenceHub,
		queueH.NewChannelScenarioPusher(presenceHub, cpKeypair), scenarioBroker,
	)
	interactiveAdmission.SetRoutes(func() []*interactivev1.RouteCandidate {
		// TURN values are deployment-injected and short-lived. They are returned
		// only in the open response and are never written to Bridge state/logs.
		url := strings.TrimSpace(os.Getenv("BRIDGE_TURN_URL"))
		if url == "" {
			return []*interactivev1.RouteCandidate{{Kind: interactivev1.RouteKind_ROUTE_KIND_DIRECT, Priority: 1}}
		}
		return []*interactivev1.RouteCandidate{
			{Kind: interactivev1.RouteKind_ROUTE_KIND_DIRECT, Priority: 1},
			{Kind: interactivev1.RouteKind_ROUTE_KIND_TURN, Url: url, Username: os.Getenv("BRIDGE_TURN_USERNAME"), Credential: os.Getenv("BRIDGE_TURN_CREDENTIAL"), Priority: 2},
		}
	})
	interactiveSignalBroker := internalinteractive.NewSignalBroker(queueH.NewInteractiveSignalPusher(presenceHub, cpKeypair))
	interactiveRevokePusher := queueH.NewInteractiveRevokePusher(presenceHub, cpKeypair)
	// Registry and machine revocations share one cleanup boundary.
	revokeNodeWork := func(ctx context.Context, nodeID string) error {
		var firstErr error
		desktopLinks.RevokeLogin(nodeID)
		for _, grant := range interactiveAdmission.RevokeNodeGrants(nodeID) {
			if err := interactiveRevokePusher.PushInteractiveRevoke(ctx, grant, "node_revoked"); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return errors.Join(firstErr, scheduler.RevokeNode(ctx, nodeID))
	}
	cases := &runaccess.Access{Runs: runsSvc, Nodes: dispatchH.NodeReader(registrySvc), Audit: auditStore}
	artifactsModule, artifactReceiptRecorder, artifactService, closureShipmentService := artifactsH.Module(db, clk, registrySvc, runsSvc, nodeVerifier, logger,
		artifactsH.NewArtifactPlacementPusher(presenceHub, cpKeypair), folderService, cases)
	companionCommandPusher := queueH.NewCompanionCommandPusher(presenceHub, cpKeypair)
	companionManager := internalcompanion.NewManager(func(nodeID string) bool {
		node, err := registrySvc.Get(context.Background(), nodeID)
		return err == nil && !node.Revoked() && presenceHub.IsOnline(nodeID)
	}, companionCommandPusher)
	companionManager.SetCapabilityReader(internalcompanion.CapabilityReaderFromHub(presenceHub))
	companionManager.SetArtifactDistributor(companionArtifactDistributor{service: artifactService})

	// Branch follow: nodes set to a branch are provisioned to its new commits.
	followSvc := internalfollow.NewService(db, internalfollow.GitHeads{}, followH.NewProvisioner(provisionSvc), followH.NewNodeChecker(registrySvc), nil)
	go followH.RunScheduler(context.Background(), followSvc, followInterval(), logger)

	srv := server.New(
		server.Deps{Clock: clk, Logger: logger},
		healthH.Module(db, "vrooli-bridge-api", "1.0.0"),
		readinessH.Module(db, onboardSvc, endpointStore, true, readinessH.Dependencies{
			Inspector:             internalonboard.NewUFWObserver(),
			Broker:                hostbroker.NewSocketClient(),
			PendingJoins:          pairingPendingJoinSource{svc: pairingSvc},
			ControlPlanePublicKey: cpKeypair.PublicKeyBase64(),
			PrivateHTTPS:          true,
		}),
		followH.Module(followSvc),
		// identity: same-origin owner sign-in / registration facade. The browser
		// never calls scenario-authenticator cross-origin; it calls this bridge RPC,
		// which forwards to the authenticator (resolved by name via the shared
		// authResolver) and relays the issued owner JWT. Unauthenticated (it precedes
		// the caller holding a token); owns no credential logic and no tables.
		identityH.Module(authResolver, logger, operatorSessionStore),
		interactiveH.Module(interactiveAdmission, func(ctx context.Context, nodeID string) bool {
			node, err := registrySvc.Get(ctx, nodeID)
			return err == nil && !node.Revoked() && presenceHub.IsOnline(nodeID)
		}, logger, interactiveSignalBroker, interactiveRevokePusher),
		companionH.Module(companionManager, desktopLinks.RevokeLogin),
		// machines: operator-intent identity and lifecycle. It references Node
		// lineage rather than copying Registry or live Presence state.
		machinesH.Module(db, clk, sshSvc, registrySvc, pairingSvc, presenceHub, onboardSvc, logger, revokeNodeWork, desktopLinks),
		// access: asking another computer for more rights, and answering here what
		// others ask of this one.
		accessH.Module(accessDeps(accessSvc, nodeVerifier, clk.Now, logger)),
		// registry RevokeNode performs atomic revocation: durable revoke +
		// credential destruction (pairingSvc) + live-channel drop (presenceHub).
		registryH.ModuleWithDesktopCompanion(registrySvc, presenceHub, pairingSvc, presenceHub, companionManager, watchdogConfig.PresenceStaleAfter, logger, revokeNodeWork),
		attachedH.Module(db.Primary(), logger, presenceHub),
		readingsH.Module(nodeReadings, registrySvc, logger),
		channelH.Module(presenceHub, nodeLastSeen, nodeVerifier, logger,
			channelH.WithPresenceVerifier(nodeauth.NewVerifier(registrySvc.PresenceKeys())),
			channelH.WithReadings(nodeReadings),
			channelH.WithDeliveryAckRecorder(runsSvc), channelH.WithAuditSink(auditStore),
			channelH.WithSessionManager(sessionManager, authClient, registrySvc), channelH.WithSessionPush(pushSession),
			channelH.WithRelayResponseSink(relayBroker), channelH.WithCredentialReceiptRecorder(grantSvc),
			channelH.WithArtifactReceiptRecorder(artifactReceiptRecorder),
			channelH.WithClosureShipmentReceiptRecorder(closureShipmentService),
			channelH.WithClosureShipmentReceiptTargetValidator(func(ctx context.Context, receipt internalartifacts.ClosureNodeReceipt) error {
				shipment, err := closureShipmentService.Get(ctx, receipt.ShipmentID)
				if err != nil {
					return err
				}
				if shipment.TargetID != receipt.TargetID || shipment.NodeID != receipt.NodeID || shipment.MachineID != receipt.MachineID || shipment.EnrollmentGeneration != receipt.EnrollmentGeneration {
					return errors.New("closure receipt target generation does not match durable shipment binding")
				}
				if closureShipmentService.TargetPolicy == nil {
					return errors.New("closure target policy is not configured")
				}
				return closureShipmentService.TargetPolicy(ctx, shipment)
			}),
			channelH.WithCompanionArtifactReceiptSink(companionManager),
			channelH.WithInteractiveSignalSink(interactiveSignalBroker),
			channelH.WithCompanionResponseSink(companionManager),
			channelH.WithScenarioResponseSink(scenarioResponseSink{broker: scenarioBroker})),
		cleanupH.Module(cleanupSvc, nodeVerifier, logger),
		credentialgrantH.Module(grantHandler),
		pairingH.Module(pairingSvc, cpKeypair, readinessEndpoint, internalpairing.PermissionPresets(), nodeVerifier, logger),
		// dispatch (OT-P0-004): the allowlist gate. It reads node scopes
		// (registrySvc), checks presence + protocol compatibility, creates durable
		// runs (runsSvc), audits (auditStore), and submits typed jobs to the
		// per-node scheduler (bounded concurrency on the channel-push path).
		dispatchH.Module(dispatchSvc, logger),
		// relay (OT-P1): owner-gated short-lived command calls. Admission is
		// delegated to the same dispatch policy before the signed node frame is
		// emitted; the response is bounded and correlated to this call.
		relayH.Module(relaySvc, logger),
		scenarioH.Module(scenarioSvc, scenarioH.NewVersionFacts(registrySvc, revResolver.ControlPlaneCommit, func(ctx context.Context, nodeID string) (scenarioH.OnboardTarget, bool) {
			// Newest-first: the latest onboarding of this node names the SSH
			// identity a re-onboard remedy should reuse.
			ops, err := onboardSvc.ListOps(ctx, internalonboard.ListFilter{Limit: 500})
			if err != nil {
				return scenarioH.OnboardTarget{}, false
			}
			for _, op := range ops {
				if op.NodeID == nodeID && op.Host != "" {
					return scenarioH.OnboardTarget{Host: op.Host, User: op.User}, true
				}
			}
			return scenarioH.OnboardTarget{}, false
		})),
		// runs (OT-P0-005): durable run lifecycle + node-facing event ingest.
		runsH.Module(runsSvc, nodeVerifier, logger, cases),
		// queue (OT-P1-004): read-only control-plane view over the per-node
		// scheduler (which jobs are running vs queued, per node).
		queueH.Module(scheduler, logger),
		// provision (OT-P0-006): the PRIVILEGED tier. Owns its durable op tables;
		// reads node revocation (registrySvc), checks presence + pushes the
		// privileged ProvisionCommand (presenceHub), audits (auditStore), and
		// gates the node-facing ReportProvisionEvent on mutual auth (nodeVerifier).
		provisionH.Module(provisionSvc, nodeVerifier, logger),
		// onboard (phase 5): durable, orchestrated one-shot node onboarding over
		// SSH. Owns its durable op tables; drives SSH first-touch + SCP + remote
		// bootstrap (streamed VBOOTSTRAP markers), issues the pairing code
		// server-side (pairingSvc), and confirms the node ONLINE (presenceHub).
		onboardH.Module(onboardSvc, db, clk, sshSvc, registrySvc, logger),
		// fleet (OT-P1-001): fleet-wide version roll. Enumerates nodes
		// (registrySvc), gates on presence + protocol compatibility (presenceHub),
		// and dispatches a privileged provisioning op per eligible node by
		// delegating to the shared provision service (provisionSvc).
		fleetH.Module(db, clk, registrySvc, presenceHub, provisionSvc, revResolver, logger),
		// gate (OT-P1-002): cross-OS deployment gate. Selects one eligible node
		// per target OS (registrySvc + presenceHub), dispatches a validation run to
		// each by delegating to the shared dispatch service (dispatchSvc) + runs
		// service (runsSvc), and aggregates per-OS verdicts into one cross-OS
		// result deployment-manager owns. Owns its durable gate tables.
		gateH.Module(db, clk, registrySvc, presenceHub, dispatchSvc, runsSvc, logger),
		// artifacts (OT-P1-003): non-git artifact distribution. Validates node
		// revocation (registrySvc) and delegates the byte move to device-sync-hub
		// directed delivery (bridge stores no blob).
		artifactsModule,
		// audit (OT-P0-008): owner-gated read of the append-only trail.
		auditH.Module(auditStore, logger),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	privateTLS, publicIssuer, err := cpKeypair.PrivateHTTPS()
	if err != nil {
		log.Fatalf("create private Bridge HTTPS identity: %v", err)
	}
	rootMux.Handle("GET "+lantls.IssuerPath, publicIssuer)
	devrouting.Register(rootMux, db)
	// Device Sync Hub remains the byte store. This narrow public edge is for
	// targets that cannot route to the control-plane LAN address; the target's
	// hub device token is still required and is forwarded unchanged.
	rootMux.Handle("/public/device-sync-hub/api/v1/transfer/items/", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/public/device-sync-hub/api/v1/transfer/items", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	// Cloudflare's /public Access bypass may strip the prefix before proxying
	// to the origin. The origin alias remains token-gated and equally narrow.
	rootMux.Handle("/device-sync-hub/api/v1/transfer/items/", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/device-sync-hub/api/v1/transfer/items", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/api/v1/transfer/items/", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/api/v1/transfer/items", publicproxy.DeviceSyncContent(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/public/device-sync-hub/vrooli.device_sync_hub.v1.transfer.TransferService/", publicproxy.DeviceSyncRPC(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/device-sync-hub/vrooli.device_sync_hub.v1.transfer.TransferService/", publicproxy.DeviceSyncRPC(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/vrooli.device_sync_hub.v1.transfer.TransferService/", publicproxy.DeviceSyncRPC(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/public/device-sync-hub/health", publicproxy.DeviceSyncHealth(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))
	rootMux.Handle("/device-sync-hub/health", publicproxy.DeviceSyncHealth(os.Getenv("BRIDGE_DEVICE_SYNC_URL"), nil))

	// A self-hosted control plane serves its own signed release media and the
	// machine-side bootstrap scripts on a public edge, so a joining machine
	// needs no GitHub and no external release. Enabled only when a controller-
	// owned media directory exists; authenticity still comes from the signed
	// manifest the installer verifies, never from this route.
	if dir, ok := releasebootstrap.ResolveDir(); ok && releasebootstrap.Mount(rootMux, dir) {
		log.Printf("serving controller release media at %s from %s", releasebootstrap.PublicPath, dir)
	}

	// auth.Middleware best-effort-injects the owner Identity when a valid
	// bearer token is present; owner-gated RPCs fail closed via RequireOwner.
	rootMux.Handle("/", auth.MiddlewareWithAudit(authClient, logger, auth.BreakGlassAuditFunc(func(ctx context.Context, id auth.Identity) error {
		_, err := auditStore.Append(ctx, internalaudit.Record{
			Action: internalaudit.ActionBreakGlass,
			Actor:  id.OwnerID, NodeID: "local-control-plane",
			Scenario: "scenario-authenticator", Verb: "break-glass",
			Outcome: internalaudit.OutcomeAccepted,
		})
		return err
	}))(srv.Handler()))

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	innerHandler := apihttp.TestModeMiddleware(rootMux)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		innerHandler.ServeHTTP(w, r)
	})

	if err := desktopLinks.Start(context.Background(), rootMux); err != nil {
		log.Fatalf("start managed desktop links: %v", err)
	}
	if err := apiserver.Run(apiserver.Config{
		WrapListener: func(l net.Listener) net.Listener { return lanlistener.New(l, privateTLS) },
		Handler:      handler,
		// The dial-out SSE channel and interactive WebSocket sessions are
		// intentionally long-lived. api-core's normal 30-second write
		// timeout is correct for request/response APIs but would silently
		// evict a healthy node channel before the reconnect contract can be
		// exercised. Keep the server bound while the handlers' own idle and
		// lifetime limits remain authoritative.
		WriteTimeout: 24 * time.Hour,
		Cleanup: func(ctx context.Context) error {
			desktopLinks.Close()
			_ = mdnsResponder.Close()
			if retentionManager != nil {
				retentionManager.Stop()
			}
			if retentionDB != nil {
				_ = retentionDB.Close()
			}
			return db.Close()
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// Lifecycle keeps the owner manifest at the scenario source path, including
// when the executable and working directory move to a retained runtime.
func bridgeManifestPath() string {
	for _, key := range []string{"VROOLI_SCENARIO_DIR", "SCENARIO_PATH"} {
		if dir := strings.TrimSpace(os.Getenv(key)); dir != "" {
			return filepath.Join(dir, ".vrooli", "service.json")
		}
	}
	candidates := []string{
		filepath.Join(filepath.Dir(os.Args[0]), "..", ".vrooli", "service.json"),
		filepath.Join(".vrooli", "service.json"),
		filepath.Join("..", ".vrooli", "service.json"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return filepath.Join(".vrooli", "service.json")
}

// dropRedundantIndexes removes indexes whose columns exactly duplicate the
// corresponding composite primary-key indexes. The CREATE statements were
// removed from the declarative schemas; this idempotent cleanup handles
// existing databases without recreating or rewriting their data.
func dropRedundantIndexes(ctx context.Context, db *sql.DB) error {
	for _, name := range []string{
		"idx_run_events_run",
		"idx_onboarding_step_events_op",
		"idx_rollout_results_rollout",
		"idx_gate_os_results_gate",
	} {
		if _, err := db.ExecContext(ctx, "DROP INDEX IF EXISTS "+name); err != nil {
			return fmt.Errorf("drop index %s: %w", name, err)
		}
	}
	return nil
}

// accessDeps finds what the agent of this computer keeps, if it joined another.
func accessDeps(service *internalaccess.Service, proofs accessH.ProofChecker, now func() time.Time, logger *log.Logger) accessH.Deps {
	deps := accessH.Deps{Service: service, Proofs: proofs, Logger: logger, Now: now}
	if home, err := os.UserHomeDir(); err == nil {
		deps.StateDir = nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv)
	}
	if name, err := os.Hostname(); err == nil {
		deps.ThisComputer = name
	}
	return deps
}
