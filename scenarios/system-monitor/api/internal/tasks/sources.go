package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	repocontract "github.com/vrooli/repo-contract-go"
	agentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	agentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	agentdomain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Source is another app whose work belongs on the list. It stays the owner:
// its rows are shown here and opened there.
type Source interface {
	// App is the owner's scenario name.
	App() string
	// Tasks lists its current work. here is this computer. An error means the
	// app could not be read, which the list says by name.
	Tasks(ctx context.Context, here Place) ([]*tasksv1.Task, error)
}

type appRows struct {
	rows []*tasksv1.Task
	err  error
	at   time.Time
}

const appsAge = 15 * time.Second

// InstalledHere answers whether this computer has an app, on or off, by the
// rule that starts and lists apps. When that cannot be told, it has it: its
// tasks may exist.
func InstalledHere(app string) bool {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return true
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return true
	}
	_, err = contract.LocateApp(root, home, app)
	return !errors.Is(err, fs.ErrNotExist)
}

// elsewhere reads the other apps side by side. An app that does not answer
// keeps its last rows, marked old, and is named. One that is not installed has
// no work to miss.
func (s *Service) elsewhere(ctx context.Context, who Caller) (rows []*tasksv1.Task, unread []string) {
	here := s.here(ctx)
	results := make([]appRows, len(s.sources))
	var wg sync.WaitGroup
	for i, source := range s.sources {
		if who.agent() {
			// They are read with the person's own sign-in, which an agent
			// must not see through.
			results[i].err = errNoProof
			continue
		}
		wg.Go(func() {
			s.mu.Lock()
			known := s.apps[source.App()]
			s.mu.Unlock()
			if known.err == nil && !known.at.IsZero() && time.Since(known.at) < appsAge {
				results[i] = known
				return
			}
			fresh, err := source.Tasks(ctx, here)
			if err == nil {
				known = appRows{rows: fresh, at: time.Now()}
			}
			known.err = err
			s.mu.Lock()
			s.apps[source.App()] = known
			s.mu.Unlock()
			results[i] = known
		})
	}
	wg.Wait()
	host := discovery.ExternalHostFromContext(ctx)
	for i, result := range results {
		app := s.sources[i].App()
		if result.err != nil && !s.installed(app) {
			continue
		}
		if result.err != nil {
			unread = append(unread, app)
		}
		base := ""
		if len(result.rows) > 0 && host != "" {
			base, _ = discovery.ResolveExternalURL(ctx, app, host)
		}
		for _, row := range result.rows {
			shown := cloneTask(row)
			shown.OwnerApp, shown.ObservedAt, shown.Stale = app, stamp(result.at), result.err != nil
			if base != "" {
				shown.OwnerUrl = strings.TrimRight(base, "/") + row.GetOwnerUrl()
			} else {
				shown.OwnerUrl = ""
			}
			rows = append(rows, shown)
		}
	}
	return rows, unread
}

// Local reaches the other apps on this computer with the sign-in of the
// person it belongs to. It only ever reads.
type Local struct {
	Resolve func(context.Context, string) (string, error)
	Session func(context.Context) (string, error)
}

func (l Local) client(ctx context.Context, app string) (session, string, error) {
	base, err := l.Resolve(ctx, app)
	if err != nil {
		return session{}, "", err
	}
	token, err := l.Session(ctx)
	if err != nil {
		return session{}, "", err
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return session{client, token}, strings.TrimRight(base, "/"), nil
}

// Sources are the apps whose work is listed.
func Sources(l Local) []Source { return []Source{deployments{l}, agentRuns{l}, deviceSchedules{l}} }

type deployments struct{ Local }

func (deployments) App() string { return "scenario-to-cloud" }

func (d deployments) Tasks(ctx context.Context, _ Place) ([]*tasksv1.Task, error) {
	client, base, err := d.client(ctx, d.App())
	if err != nil {
		return nil, err
	}
	api := deploymentsconnect.NewDeploymentsServiceClient(client, base)
	var out []*tasksv1.Task
	for token := ""; ; {
		reply, err := api.ListDeployments(ctx, connect.NewRequest(&deploymentsv1.ListDeploymentsRequest{PageSize: 100, PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, one := range reply.Msg.GetDeployments() {
			if one.GetStatus() != "deployed" {
				continue
			}
			title := one.GetDomain()
			if title == "" {
				title = one.GetName()
			}
			row := &tasksv1.Task{
				Id: "app:scenario-to-cloud/" + one.GetRef().GetId(), State: tasksv1.TaskState_TASK_STATE_ALWAYS_ON, OwnerUrl: "/#deployments/" + one.GetRef().GetId(),
				Spec: &tasksv1.TaskSpec{Title: title, KindId: "website", AlwaysOn: true}, StartedAt: one.GetLastDeployedAt(),
			}
			if node := one.GetRef().GetTarget().GetNodeId(); node != "" {
				row.ComputerId = "node:" + node
			}
			out = append(out, row)
		}
		if token = reply.Msg.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

type agentRuns struct{ Local }

func (agentRuns) App() string { return "agent-manager" }

func (a agentRuns) Tasks(ctx context.Context, here Place) ([]*tasksv1.Task, error) {
	client, base, err := a.client(ctx, a.App())
	if err != nil {
		return nil, err
	}
	api := agentconnect.NewAgentManagerServiceClient(client, base)
	status, limit, top := agentdomain.RunStatus_RUN_STATUS_RUNNING, int32(200), true
	reply, err := api.ListRuns(ctx, connect.NewRequest(&agentv1.ListRunsRequest{Status: &status, Limit: &limit, TopLevel: &top}))
	if err != nil {
		return nil, err
	}
	var out []*tasksv1.Task
	for _, one := range reply.Msg.GetRuns() {
		title := one.GetTag()
		if title == "" {
			title = "Agent run"
		}
		out = append(out, &tasksv1.Task{
			Id: "app:agent-manager/" + one.GetId(), State: tasksv1.TaskState_TASK_STATE_RUNNING, OwnerUrl: "/runs/" + one.GetId(),
			Spec: &tasksv1.TaskSpec{Title: title}, Who: &tasksv1.Who{Kind: agent, Id: one.GetId(), Name: title}, StartedAt: one.GetStartedAt(),
			ComputerId: here.ComputerID, ComputerName: here.Name,
		})
	}
	return out, nil
}

type deviceSchedules struct{ Local }

func (deviceSchedules) App() string { return "device-control" }

func (d deviceSchedules) Tasks(ctx context.Context, here Place) ([]*tasksv1.Task, error) {
	client, base, err := d.client(ctx, d.App())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/workbench/jobs", nil)
	if err != nil {
		return nil, err
	}
	reply, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Device Control answered %s", reply.Status)
	}
	var list struct {
		Jobs *[]struct {
			ID     string `json:"id"`
			Active bool   `json:"active"`
			NextAt int64  `json:"next_at"`
			Spec   struct {
				Name    string `json:"name"`
				Seconds int    `json:"seconds"`
			} `json:"spec"`
			Upcoming []int64 `json:"upcoming"`
		} `json:"jobs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, reply.Body, maxReplySize)).Decode(&list); err != nil {
		return nil, err
	}
	if list.Jobs == nil {
		return nil, errors.New("Device Control's schedules could not be read")
	}
	var out []*tasksv1.Task
	for _, one := range *list.Jobs {
		if !one.Active || one.NextAt <= 0 {
			continue
		}
		next := time.UnixMilli(one.NextAt)
		row := &tasksv1.Task{
			Id: "app:device-control/" + one.ID, State: tasksv1.TaskState_TASK_STATE_PLANNED, Hold: "not_due", OwnerUrl: "/schedules",
			Spec: &tasksv1.TaskSpec{Title: one.Spec.Name}, StartsAt: timestamppb.New(next), EndsAt: timestamppb.New(next.Add(time.Duration(one.Spec.Seconds) * time.Second)),
			ComputerId: here.ComputerID, ComputerName: here.Name,
		}
		for _, round := range one.Upcoming[:min(7, len(one.Upcoming))] {
			row.NextRounds = append(row.NextRounds, timestamppb.New(time.UnixMilli(round)))
		}
		out = append(out, row)
	}
	return out, nil
}
