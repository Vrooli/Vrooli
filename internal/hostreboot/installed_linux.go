package hostreboot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"connectrpc.com/connect"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const scenarioAPIStep = "start-api"

// InstalledParticipants resolves only the broker's setup-owned account. Each
// check reconnects to the authoritative native runtime, so stale sockets and
// replaced providers cannot qualify a host.
func InstalledParticipants(uid uint32) (Participant, error) {
	steward, err := newStewardParticipant(uid)
	if err != nil {
		return nil, err
	}
	owner, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return nil, err
	}
	dbPath, err := scenarioruntime.DefaultDBPath(owner.HomeDir)
	if err != nil {
		return nil, err
	}
	resolve := func(scenario string) scenarioOwner {
		return scenarioOwner{scenario: scenario, connect: func(ctx context.Context) (scenarioEndpoint, error) {
			return connectRegisteredOwner(ctx, uid, owner.HomeDir, dbPath, scenario)
		}}
	}
	return owners{
		{"portfolio-steward", steward},
		{"web-console", resolve("web-console")},
		{"agent-manager", resolve("agent-manager")},
	}, nil
}

func connectRegisteredOwner(ctx context.Context, uid uint32, home, dbPath, scenario string) (scenarioEndpoint, error) {
	instance, record, err := registeredOwner(ctx, uid, home, dbPath, scenario)
	if err != nil {
		return scenarioEndpoint{}, err
	}
	handle, err := process.PinRecord(record)
	if err != nil {
		return scenarioEndpoint{}, err
	}
	closeHandle := true
	defer func() {
		if closeHandle {
			_ = handle.Close()
		}
	}()
	scope, err := platform.ProcessScope(record.PID)
	expectedScope := scenarioruntime.ServiceLaunchScopeName(scenario, record.Step, record.Generation) + ".scope"
	userRoot := fmt.Sprintf("/user.slice/user-%d.slice/user@%d.service/", uid, uid)
	if err != nil || !strings.HasPrefix(scope, userRoot) || path.Base(scope) != expectedScope ||
		path.Base(path.Dir(scope)) != platform.ServicesSlice {
		return scenarioEndpoint{}, errors.New("lifecycle owner lacks its registered native service scope")
	}

	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		conn, err := apilifecycle.DialHostLifecycle(ctx, uid, scenario, record.PID)
		if err != nil {
			return nil, err
		}
		if alive, err := handle.Alive(); err != nil || !alive {
			_ = conn.Close()
			return nil, errors.New("lifecycle owner incarnation changed during authentication")
		}
		return conn, nil
	}
	transport := &http.Transport{DialContext: dial, DisableKeepAlives: true}
	// Verify connectivity independently of state, even when only inspecting
	// configured adapters. RPCs each authenticate their own connection.
	conn, err := dial(ctx, "", "")
	if err != nil {
		return scenarioEndpoint{}, err
	}
	_ = conn.Close()
	client, err := apilifecycle.NewClient(&http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, "http://host-lifecycle", connect.WithReadMaxBytes(2<<20), connect.WithSendMaxBytes(64<<10))
	if err != nil {
		return scenarioEndpoint{}, err
	}
	closeHandle = false
	return scenarioEndpoint{instance: instance, client: client, close: func() {
		transport.CloseIdleConnections()
		_ = handle.Close()
	}}, nil
}

func registeredOwner(ctx context.Context, uid uint32, home, dbPath, scenario string) (string, process.Record, error) {
	boot := hostsession.CurrentBootID()
	if boot == "" {
		return "", process.Record{}, errors.New("kernel boot identity unavailable")
	}
	if info, err := os.Lstat(dbPath); err != nil || !ownedRegularFile(info, uid) {
		return "", process.Record{}, errors.New("owner runtime registry identity unavailable")
	}
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{DBPath: dbPath, ReadOnly: true})
	if err != nil {
		return "", process.Record{}, errors.New("owner runtime registry unavailable")
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{
		Scenario: scenario, Variant: scenarioruntime.DefaultVariant, Statuses: []string{scenarioruntime.StatusRunning},
	})
	if err != nil {
		return "", process.Record{}, err
	}
	if len(instances) != 1 || instances[0].HostBootID != boot {
		return "", process.Record{}, errors.New("no unique running owner in the current boot")
	}
	instance := instances[0].InstanceID
	refs, err := store.ListProcessRefs(ctx, instance)
	if err != nil {
		return "", process.Record{}, err
	}
	record, err := registeredAPIRecord(uid, home, scenario)
	if err != nil || record.Step != scenarioAPIStep || record.Scenario != scenario ||
		record.RuntimeInstanceID != instance || record.Generation == "" || record.Status != process.RecordStatusRunning {
		return "", process.Record{}, errors.New("owner API does not have a current launch registration")
	}
	for _, ref := range refs {
		if ref.Step == record.Step && ref.RefID == process.LaunchRefID(record.Generation) &&
			ref.Status == scenarioruntime.ProcessRefStatusRunning && ref.HostBootID == boot &&
			ref.PID != nil && *ref.PID == record.PID {
			return instance, record, nil
		}
	}
	return "", process.Record{}, errors.New("owner API does not have a matching runtime process reference")
}

func registeredAPIRecord(uid uint32, home, scenario string) (process.Record, error) {
	dir, err := process.ScenarioProcessDir(home, scenario)
	if err != nil {
		return process.Record{}, err
	}
	relative, err := filepath.Rel(home, filepath.Join(dir, scenarioAPIStep+".json"))
	if err != nil || !filepath.IsLocal(relative) {
		return process.Record{}, errors.New("owner API launch registration is outside its home")
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return process.Record{}, err
	}
	defer root.Close()
	file, err := root.OpenFile(relative, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return process.Record{}, err
	}
	defer file.Close()
	const limit = 64 << 10
	info, err := file.Stat()
	if err != nil || !ownedRegularFile(info, uid) || info.Size() > limit {
		return process.Record{}, errors.New("owner launch registration identity unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit {
		return process.Record{}, errors.New("owner launch registration cannot be read within its limit")
	}
	var record process.Record
	if err := json.Unmarshal(raw, &record); err != nil {
		return process.Record{}, err
	}
	return record, nil
}

func ownedRegularFile(info os.FileInfo, uid uint32) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uid && info.Mode().Perm()&0022 == 0
}
