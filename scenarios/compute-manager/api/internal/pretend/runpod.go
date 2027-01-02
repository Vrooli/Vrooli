package pretend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RunPod's REST API, from https://docs.runpod.io/api-reference-v2/openapi.json.

var runPodSizes = []Size{
	{Name: "NVIDIA GeForce RTX 4090", Cores: 16, MemoryGB: 64, GPU: "RTX 4090", GPUs: 1, GPUMemoryGB: 24, Hourly: "0.69", Regions: []string{"US-KS-2", "EU-RO-1"}},
	{Name: "NVIDIA A40", Cores: 9, MemoryGB: 50, GPU: "A40", GPUs: 1, GPUMemoryGB: 48, Hourly: "0.44", Regions: []string{"CA-MTL-1"}},
}

const (
	// https://docs.runpod.io/pods/pricing.
	runPodDiskGB   = 0.10
	runPodVolumeGB = 0.07
	runPodMost     = 4
	runPodMonth    = 730
)

var runPodWire = wire{
	key: bearer,
	id:  func(n int) string { return "pod" + strconv.FormatInt(int64(n)*7919, 36) },
	fail: func(status int, _, message string) (string, []byte) {
		body, _ := json.Marshal(map[string]any{"title": http.StatusText(status), "status": status, "detail": message})
		return "application/problem+json", body
	},
	routes:   runPodRoutes,
	currency: "USD",
	cost: costs{diskGB: runPodVolumeGB, server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		graphics, disk := c.podCost(m, d.Hours())
		return graphics + disk
	}},
}

// runPodList cuts pages by an opaque cursor, 1000 rows unless asked otherwise.
func runPodList[T any](w *reply, r *http.Request, field string, all []T) {
	limit, from := 1000, 0
	_, _ = fmt.Sscanf(r.URL.Query().Get("limit"), "%d", &limit)
	_, _ = fmt.Sscanf(r.URL.Query().Get("cursor"), "after-%d", &from)
	from = min(from, len(all))
	to := min(from+limit, len(all))
	var next any
	if to < len(all) {
		next = "after-" + strconv.Itoa(to)
	}
	rows := all[from:to]
	if rows == nil {
		rows = []T{}
	}
	w.json(200, map[string]any{field: rows, "pagination": map[string]any{"nextCursor": next, "hasNextPage": next != nil}})
}

func splitCount(size string) (string, int) {
	var count int
	if n, _ := fmt.Sscanf(size, "%dx ", &count); n == 1 {
		return size[strings.Index(size, " ")+1:], count
	}
	return size, 1
}

func (c *Cloud) runPod(m *Machine) map[string]any {
	gpu, count := splitCount(m.Size)
	size := c.size(gpu)
	mounts := map[string]any{}
	network := []any{}
	for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
		if d.On == m.ID {
			network = append(network, map[string]any{"volumeId": d.ID, "path": "/workspace"})
		}
	}
	if len(network) > 0 {
		mounts["network"] = network
	}
	env := m.Env
	if env == nil {
		env = map[string]string{}
	}
	out := map[string]any{
		"id": m.ID, "name": m.Name, "image": m.Image, "args": "", "disk": 100, "ports": []string{"22/tcp"}, "env": env, "registry": nil,
		"status": "RUNNING", "actions": []string{"stop", "restart", "terminate"}, "mounts": mounts, "cloud": "SECURE", "dataCenterId": m.Region, "cudaVersion": "12.8",
		"ssh":  map[string]any{"proxy": map[string]any{"host": "ssh.runpod.io", "port": 22, "username": m.ID + "-64411eb2"}, "direct": map[string]any{"host": "203.0.113.9", "port": 40022, "username": "root"}},
		"cost": 0.0, "locked": false, "createdAt": m.Created.Format(time.RFC3339), "startedAt": m.Created.Format(time.RFC3339), "stopAt": nil, "template": nil, "runtime": nil,
	}
	if size != nil {
		out["gpu"] = map[string]any{"id": gpu, "count": count, "vcpuCount": size.Cores * count, "memory": int(size.MemoryGB) * count}
		out["cost"] = number(size.Hourly) * float64(count)
	}
	return out
}

func runPodRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "", "resource not found") }
	// Repeating a create with the same key returns what the first one made.
	made := map[string]string{}
	c.handle(mux, "GET /v2/pods", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.runPod(&m))
		}
		runPodList(w, r, "pods", rows)
	})
	c.handle(mux, "GET /v2/pods/{id}", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, c.runPod(m))
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v2/pods", create, func(w *reply, r *http.Request) {
		var body struct {
			Name, Image string
			Centers     []string `json:"dataCenterIds"`
			Env         map[string]string
			Cmd         []string
			GPU         struct {
				ID    string
				Count int
			}
		}
		if decode(r, &body) != nil || body.Name == "" {
			w.fail(422, "", "the body does not match the contract")
			return
		}
		key := strings.ToLower(strings.TrimSpace(r.Header.Get("Idempotency-Key")))
		if m := c.machine(made[key]); key != "" && m != nil {
			w.json(201, c.runPod(m))
			return
		}
		if key != "" && made[key] != "" {
			w.fail(409, "", "what this key created has been deleted")
			return
		}
		count := max(body.GPU.Count, 1)
		size := c.size(body.GPU.ID)
		var at string
		if size != nil {
			for _, center := range body.Centers {
				if slices.Contains(size.Regions, center) && c.inStock(size.Name, center) {
					at = center
					break
				}
			}
		}
		if at == "" || count > runPodMost {
			w.fail(400, "", "this GPU and data center combination could not be placed")
			return
		}
		name := body.GPU.ID
		if count > 1 {
			name = strconv.Itoa(count) + "x " + name
		}
		m := c.add(Machine{Name: body.Name, Size: name, Region: at, Image: body.Image, Env: body.Env, UserData: strings.Join(body.Cmd, " ")})
		if key != "" {
			made[key] = m.ID
		}
		w.json(201, c.runPod(m))
	})
	// Network volumes are only detached:
	// https://docs.runpod.io/api-reference-v2/pods/terminate-a-pod.
	c.handle(mux, "DELETE /v2/pods/{id}", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.status = 204
	})
	volume := func(d *Disk) map[string]any {
		return map[string]any{"id": d.ID, "name": d.Name, "size": d.GB, "dataCenter": d.Region, "type": "STANDARD"}
	}
	c.handle(mux, "GET /v2/network-volumes", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, volume(&d))
		}
		runPodList(w, r, "networkVolumes", rows)
	})
	c.handle(mux, "GET /v2/network-volumes/{id}", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, volume(d))
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/network-volumes/{id}", remove, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			d.GoneAt = c.now()
			w.status = 204
			return
		}
		missing(w)
	})
	c.handle(mux, "GET /v2/account", look, func(w *reply, r *http.Request) {
		w.json(200, map[string]any{"id": c.keys[bearer(r)].Account, "email": nil})
	})
	c.handle(mux, "GET /v2/catalog/gpus", look, func(w *reply, r *http.Request) {
		count := 1
		_, _ = fmt.Sscanf(r.URL.Query().Get("count"), "%d", &count)
		rows := []any{}
		for _, s := range c.sizes {
			row := map[string]any{"id": s.Name, "name": s.GPU, "pool": nil, "manufacturer": "NVIDIA", "memory": s.GPUMemoryGB, "secure": true, "community": false,
				"price": map[string]any{"secure": json.Number(s.Hourly), "community": 0}, "maxCount": map[string]int{"secure": runPodMost, "community": 0}}
			if r.URL.Query().Get("include") == "AVAILABILITY" {
				centers, open := []any{}, false
				for _, at := range s.Regions {
					stock := "NONE"
					if c.inStock(s.Name, at) && count <= runPodMost {
						stock, open = "HIGH", true
					}
					centers = append(centers, map[string]any{"id": at, "name": at, "availability": stock})
				}
				row["dataCenters"], row["availability"] = centers, "NONE"
				// Host figures are left out when there is none to report on.
				if open {
					row["availability"], row["minVcpuCount"], row["minRam"] = "HIGH", s.Cores*count, int(s.MemoryGB)*count
				}
			}
			rows = append(rows, row)
		}
		w.json(200, map[string]any{"gpus": rows})
	})
	c.handle(mux, "GET /v2/catalog/datacenters", look, func(w *reply, _ *http.Request) {
		rows := []any{}
		for _, at := range []string{"US-KS-2", "EU-RO-1", "CA-MTL-1"} {
			rows = append(rows, map[string]any{"id": at, "name": at, "region": "UNKNOWN", "globalNetwork": false, "networkVolumeTypes": []string{"STANDARD"}, "compliance": []any{},
				"networkVolumePrice": map[string]any{"standardPerGbMonth": runPodVolumeGB},
				"podDiskPrice":       map[string]any{"containerDiskPerGbMonth": runPodDiskGB, "volumeDiskRunningPerGbMonth": 0.1, "volumeDiskStoppedPerGbMonth": 0.2}})
		}
		w.json(200, map[string]any{"dataCenters": rows})
	})
	c.runPodUsage(mux)
}

// runPodUsage gives one record for each thing in each bucket, with the bucket
// still running included.
func (c *Cloud) runPodUsage(mux *http.ServeMux) {
	serve := func(path string, records func(from, to time.Time) []map[string]any) {
		c.handle(mux, "GET "+path, look, func(w *reply, r *http.Request) {
			step := map[string]time.Duration{"hour": time.Hour, "": 24 * time.Hour, "day": 24 * time.Hour}[r.URL.Query().Get("bucketSize")]
			from, fromErr := time.Parse(time.RFC3339, r.URL.Query().Get("startTime"))
			to, toErr := time.Parse(time.RFC3339, r.URL.Query().Get("endTime"))
			if step == 0 || fromErr != nil || toErr != nil {
				w.fail(422, "", "the pretend provider needs startTime, endTime and an hour or day bucketSize")
				return
			}
			rows := []map[string]any{}
			for at := from.UTC().Truncate(step); at.Before(to) && at.Before(c.now()); at = at.Add(step) {
				for _, row := range records(at, at.Add(step)) {
					row["startTime"], row["endTime"] = at.Format(time.RFC3339), at.Add(step).Format(time.RFC3339)
					rows = append(rows, row)
				}
			}
			w.json(200, map[string]any{"records": rows, "metadata": map[string]any{"recordCount": len(rows)}})
		})
	}
	used := func(created, gone, from, to time.Time) float64 {
		if created.After(from) {
			from = created
		}
		if !gone.IsZero() && gone.Before(to) {
			to = gone
		}
		if now := c.now(); now.Before(to) {
			to = now
		}
		return max(to.Sub(from).Hours(), 0)
	}
	serve("/v2/billing/pods", func(from, to time.Time) []map[string]any {
		var rows []map[string]any
		for _, m := range c.machines {
			hours := used(m.Created, m.GoneAt, from, to)
			if hours == 0 {
				continue
			}
			graphics, disk := c.podCost(m, hours)
			rows = append(rows, map[string]any{"podId": m.ID, "totalAmount": graphics + disk, "gpuAmount": graphics, "cpuAmount": 0, "diskAmount": disk, "timeBilledMs": int64(hours * 3_600_000), "diskSpaceBilledGb": 100})
		}
		return rows
	})
	serve("/v2/billing/network-volumes", func(from, to time.Time) []map[string]any {
		var rows []map[string]any
		for _, d := range c.disks {
			if hours := used(d.Created, d.GoneAt, from, to); hours > 0 {
				cost := float64(d.GB) * runPodVolumeGB / runPodMonth * hours
				rows = append(rows, map[string]any{"networkVolumeId": d.ID, "totalAmount": cost, "standardAmount": cost, "highPerformanceAmount": 0, "timeBilledMs": int64(hours * 3_600_000), "diskSpaceBilledGb": d.GB})
			}
		}
		return rows
	})
}

// podCost is what a pod's graphics cards and its disk cost for some hours.
func (c *Cloud) podCost(m *Machine, hours float64) (graphics, disk float64) {
	gpu, count := splitCount(m.Size)
	return number(c.priced(gpu).Hourly) * float64(count) * hours, 100 * runPodDiskGB / runPodMonth * hours
}
