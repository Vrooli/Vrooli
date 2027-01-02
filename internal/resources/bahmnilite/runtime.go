package bahmnilite

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
)

func (o *Owner) Start(ctx context.Context, id string) (Receipt, error) {
	if _, err := o.Acquire(ctx); err != nil {
		return Receipt{}, err
	}
	var result Receipt
	err := o.withDiskAdmission(ctx, "start-"+id, []capacity.DiskJobPath{{Path: "/var/lib/docker", Role: "Bahmni Lite containers and writable layers", PeakBytes: 2 << 30, DockerRootDir: true}, {Path: o.DataRoot, Role: "Bahmni Lite persistent instance state", PeakBytes: 2 << 30}}, func() error {
		_, e := o.createEnv(id)
		if e != nil {
			return e
		}
		if _, e = o.compose(ctx, id, "up", "-d"); e != nil {
			_, _ = o.compose(ctx, id, "stop")
			return e
		}
		deadline := time.Now().Add(o.ReadyTimeout)
		if o.ReadyTimeout <= 0 {
			deadline = time.Now().Add(10 * time.Minute)
		}
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				_, _ = o.compose(context.Background(), id, "stop")
				return ctx.Err()
			default:
			}
			url, e := o.URL(ctx, id)
			if e == nil {
				if healthy, e := o.httpHealthy(ctx, url); e == nil && healthy {
					services, failed, _ := o.serviceStates(ctx, id)
					status, health := "healthy", "all-services-and-web-ready"
					if len(failed) > 0 {
						status = "degraded"
						health = "web-ready"
					}
					result = Receipt{InstanceID: id, Status: status, Version: o.Images.SourceTag, URL: url, Services: services, Health: health, Details: strings.Join(failed, ",")}
					return nil
				}
			}
			wait := o.PollEvery
			if wait <= 0 {
				wait = 2 * time.Second
			}
			time.Sleep(wait)
		}
		logs, _ := o.compose(ctx, id, "logs", "--tail", "80", "--no-color")
		_, env, _ := o.paths(id)
		values, _ := readEnv(env)
		_, _ = o.compose(context.Background(), id, "stop")
		result = Receipt{InstanceID: id, Status: "starting", Version: o.Images.SourceTag, Details: redact(string(logs), values)}
		return errors.New("Bahmni Lite did not become ready before timeout")
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
func (o *Owner) runningServices(ctx context.Context, id string) ([]string, error) {
	out, e := o.compose(ctx, id, "ps", "--services", "--status", "running")
	if e != nil {
		return nil, e
	}
	var xs []string
	for _, s := range strings.Fields(string(out)) {
		xs = append(xs, s)
	}
	sort.Strings(xs)
	return xs, nil
}
func (o *Owner) serviceStates(ctx context.Context, id string) ([]string, []string, error) {
	idsOut, err := o.runner().Run(ctx, "ps", "-aq", "--filter", "label="+resourceLabel+"=bahmni-lite", "--filter", "label="+instanceLabel+"="+id)
	if err != nil {
		return nil, nil, err
	}
	ids := strings.Fields(string(idsOut))
	if len(ids) == 0 {
		return nil, nil, nil
	}
	b, err := o.runner().Run(ctx, append([]string{"inspect"}, ids...)...)
	if err != nil {
		return nil, nil, err
	}
	var rows []inspectContainer
	if err = json.Unmarshal(b, &rows); err != nil {
		return nil, nil, err
	}
	var running, failed []string
	for _, row := range rows {
		service := row.Config.Labels["com.docker.compose.service"]
		if service == "" {
			service = strings.TrimPrefix(row.Name, "/")
		}
		state := row.State.Status
		if state == "running" && row.State.Health.Status != "unhealthy" {
			running = append(running, service)
		} else {
			failed = append(failed, service+"="+state)
		}
	}
	sort.Strings(running)
	sort.Strings(failed)
	return running, failed, nil
}
func (o *Owner) URL(ctx context.Context, id string) (string, error) {
	out, err := o.compose(ctx, id, "ps", "-q", "proxy")
	if err != nil {
		return "", err
	}
	ids := strings.Fields(string(out))
	if len(ids) != 1 {
		return "", errors.New("expected exactly one owner proxy container")
	}
	b, err := o.runner().Run(ctx, "inspect", ids[0])
	if err != nil {
		return "", err
	}
	var rows []inspectContainer
	if err = json.Unmarshal(b, &rows); err != nil || len(rows) != 1 {
		return "", errors.New("could not inspect owner proxy network")
	}
	for name, n := range rows[0].NetworkSettings.Networks {
		_ = name
		if n.IPAddress != "" {
			return "https://" + n.IPAddress, nil
		}
	}
	return "", errors.New("owner proxy has no network IP")
}
func (o *Owner) httpHealthy(ctx context.Context, url string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/bahmni/home/index.html", nil)
	if err != nil {
		return false, err
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode >= 200 && resp.StatusCode < 400, nil
}
func (o *Owner) Status(ctx context.Context, id string) (Receipt, error) {
	services, failed, err := o.serviceStates(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if len(services) == 0 && allContainersExited(failed) {
		return Receipt{InstanceID: id, Status: "stopped", Version: o.Images.SourceTag, Services: []string{}, Health: "stopped", Details: strings.Join(failed, ",")}, nil
	}
	if len(services)+len(failed) == 0 {
		return Receipt{InstanceID: id, Status: "stopped", Version: o.Images.SourceTag}, nil
	}
	url, err := o.URL(ctx, id)
	if err != nil {
		return Receipt{InstanceID: id, Status: "running", Version: o.Images.SourceTag, Services: services, Details: err.Error()}, nil
	}
	ok, e := o.httpHealthy(ctx, url)
	if e != nil || !ok {
		return Receipt{InstanceID: id, Status: "degraded", Version: o.Images.SourceTag, URL: url, Services: services, Health: "not-ready", Details: strings.Join(failed, ",")}, nil
	}
	if len(failed) > 0 {
		return Receipt{InstanceID: id, Status: "degraded", Version: o.Images.SourceTag, URL: url, Services: services, Health: "web-ready", Details: strings.Join(failed, ",")}, nil
	}
	return Receipt{InstanceID: id, Status: "healthy", Version: o.Images.SourceTag, URL: url, Services: services, Health: "all-services-and-web-ready"}, nil
}
