package pretend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Vultr, from https://www.vultr.com/api/ and https://www.vultr.com/pricing/.

var vultrSizes = []Size{
	{Name: "vc2-1c-1gb", Cores: 1, MemoryGB: 1, DiskGB: 25, Hourly: "0.007", Monthly: "5", Regions: []string{"ewr", "lax", "ams"}},
	{Name: "vc2-1c-2gb", Cores: 1, MemoryGB: 2, DiskGB: 55, Hourly: "0.012", Monthly: "10", Regions: []string{"ewr", "lax", "ams", "sgp"}},
	{Name: "vc2-2c-4gb", Cores: 2, MemoryGB: 4, DiskGB: 80, Hourly: "0.024", Monthly: "20", Regions: []string{"ewr", "ams"}},
}

var vultrPlaces = []struct{ id, city, country string }{
	{"ewr", "New Jersey", "US"}, {"lax", "Los Angeles", "US"}, {"ams", "Amsterdam", "NL"}, {"sgp", "Singapore", "SG"},
}

const (
	// $0.05 a gigabyte a month for snapshots, $3 a month for a reserved IP:
	// https://www.vultr.com/pricing/.
	vultrSnapshotGB = 0.05
	vultrReservedIP = 3.0
)

// vultrUUID is the shape every Vultr resource has.
func vultrUUID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

var vultrWire = wire{
	key: bearer,
	id:  vultrUUID,
	fail: func(status int, _ string, message string) (string, []byte) {
		body, _ := json.Marshal(map[string]any{"error": message, "status": status})
		return "application/json", body
	},
	routes:   vultrRoutes,
	currency: "USD",
	cost: costs{diskGB: vultrSnapshotGB, imageGB: vultrSnapshotGB, server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		size := c.priced(m.Size)
		return min(number(size.Hourly)*startedHours(d), number(size.Monthly))
	}},
}

func vultrPlace(name string) map[string]any {
	for _, at := range vultrPlaces {
		if at.id == name {
			return map[string]any{"id": at.id, "city": at.city, "country": at.country, "continent": "NA", "options": []string{"ddos_protection"}}
		}
	}
	return nil
}

// vultrList answers with one page and, when more follows, a link carrying the
// next cursor.
func vultrList[T any](w *reply, r *http.Request, path, field string, rows []T) {
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if size <= 0 {
		size = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	size = min(max(size, 1), 500)
	from := min(max(offset, 0), len(rows))
	window := rows[from:min(from+size, len(rows))]
	if window == nil {
		window = []T{}
	}
	links := map[string]any{"next": "", "prev": ""}
	if from+size < len(rows) {
		links["next"] = fmt.Sprintf("https://api.vultr.com/v2%s?per_page=%d&cursor=%d", path, size, from+size)
	}
	w.json(200, map[string]any{field: window, "meta": map[string]any{"total": len(rows), "links": links}})
}

func (c *Cloud) vultrInstance(m *Machine) map[string]any {
	status := "running"
	if !m.GoneAt.IsZero() {
		status = "pending"
	}
	size := c.size(m.Size)
	vcpus, ram, disk := 0, int64(0), int64(0)
	if size != nil {
		vcpus, ram, disk = size.Cores, int64(size.MemoryGB*1024), size.DiskGB
	}
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"id": m.ID, "label": m.Name, "hostname": m.Name, "region": m.Region, "plan": m.Size,
		"os": "Ubuntu 24.04 x64", "os_id": 2284, "app_id": 0, "image_id": "", "snapshot_id": "",
		"main_ip": fmt.Sprintf("198.51.100.%d", numeric(m.ID)%250+1), "v6_main_ip": "2001:19f0::1", "status": status,
		"vcpu_count": vcpus, "ram": ram, "disk": disk, "date_created": m.Created.Format(time.RFC3339), "tags": tags,
		"features": []string{}, "allowed_bandwidth": 1000, "netmask_v4": "255.255.255.0",
	}
}

func (c *Cloud) vultrPlan(s *Size) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	return map[string]any{
		"id": s.Name, "vcpu_count": s.Cores, "ram": int64(s.MemoryGB * 1024), "disk": s.DiskGB,
		"bandwidth": 1000, "monthly_cost": number(s.Monthly), "hourly_cost": number(s.Hourly),
		"type": "vc2", "locations": s.Regions, "gpu_type": s.GPU, "gpu_ram": s.GPUMemoryGB,
	}
}

func (c *Cloud) vultrSnapshot(i *Image) map[string]any {
	status := "complete"
	if c.now().Before(i.Ready) {
		status = "pending"
	}
	return map[string]any{"id": i.ID, "description": i.Name, "size": int64(i.GB), "status": status, "date_created": i.Created.Format(time.RFC3339), "os_id": 2284, "app_id": 0}
}

func vultrRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "Invalid resource", "Invalid resource") }
	c.handle(mux, "GET /v2/instances", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.vultrInstance(&m))
		}
		vultrList(w, r, "/instances", "instances", rows)
	})
	c.handle(mux, "GET /v2/instances/{id}", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, map[string]any{"instance": c.vultrInstance(m)})
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v2/instances", create, func(w *reply, r *http.Request) {
		var body struct {
			Region     string   `json:"region"`
			Plan       string   `json:"plan"`
			Label      string   `json:"label"`
			OSID       int      `json:"os_id"`
			SnapshotID string   `json:"snapshot_id"`
			Tags       []string `json:"tags"`
		}
		if decode(r, &body) != nil || body.Label == "" || c.size(body.Plan) == nil || vultrPlace(body.Region) == nil || (body.OSID == 0 && body.SnapshotID == "") {
			w.fail(400, "Invalid request", "Invalid request")
			return
		}
		if !c.inStock(body.Plan, body.Region) {
			w.fail(400, "Out of stock", "This plan is not available in this region")
			return
		}
		m := c.add(Machine{Name: body.Label, Size: body.Plan, Region: body.Region, Image: strconv.Itoa(body.OSID), Tags: body.Tags})
		w.json(202, map[string]any{"instance": c.vultrInstance(m)})
	})
	c.handle(mux, "DELETE /v2/instances/{id}", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.status = 204
	})
	c.handle(mux, "POST /v2/instances/{id}/snapshot", create, func(w *reply, r *http.Request) {
		var body struct{ Description string }
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if decode(r, &body) != nil || body.Description == "" {
			w.fail(400, "Invalid request", "Invalid request")
			return
		}
		i := &Image{ID: c.newID(), Name: body.Description, From: m.ID, Region: m.Region, GB: 2.5, Created: c.now(), Ready: c.now().Add(c.imageTakes)}
		c.images[i.ID] = i
		w.json(201, map[string]any{})
	})
	c.handle(mux, "GET /v2/snapshots", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, i := range present(c, c.images, func(i *Image) time.Time { return i.GoneAt }) {
			if !c.now().Before(i.Ready) {
				rows = append(rows, c.vultrSnapshot(&i))
			}
		}
		vultrList(w, r, "/snapshots", "snapshots", rows)
	})
	c.handle(mux, "GET /v2/snapshots/{id}", look, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			w.json(200, map[string]any{"snapshot": c.vultrSnapshot(i)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/snapshots/{id}", remove, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			i.GoneAt = c.now()
			w.status = 204
			return
		}
		missing(w)
	})
	c.vultrBlocks(mux, missing)
	c.vultrAddresses(mux, missing)
	c.handle(mux, "GET /v2/plans", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for i := range c.sizes {
			rows = append(rows, c.vultrPlan(&c.sizes[i]))
		}
		vultrList(w, r, "/plans", "plans", rows)
	})
	c.handle(mux, "GET /v2/regions", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, at := range vultrPlaces {
			rows = append(rows, vultrPlace(at.id))
		}
		vultrList(w, r, "/regions", "regions", rows)
	})
	c.handle(mux, "GET /v2/os", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{{"id": 2284, "name": "Ubuntu 24.04 x64", "arch": "x64", "family": "ubuntu"}}
		vultrList(w, r, "/os", "os", rows)
	})
	c.handle(mux, "GET /v2/ssh-keys", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, k := range c.sshKeys {
			rows = append(rows, map[string]any{"id": vultrUUID(k.ID), "name": k.Name, "ssh_key": k.PublicKey, "date_created": c.now().Format(time.RFC3339)})
		}
		vultrList(w, r, "/ssh-keys", "ssh_keys", rows)
	})
	c.handle(mux, "POST /v2/ssh-keys", create, func(w *reply, r *http.Request) {
		var body struct {
			Name   string `json:"name"`
			SSHKey string `json:"ssh_key"`
		}
		if decode(r, &body) != nil || body.Name == "" || body.SSHKey == "" {
			w.fail(400, "Invalid request", "Invalid request")
			return
		}
		blob := keyBlob(body.SSHKey)
		for _, k := range c.sshKeys {
			if keyBlob(k.PublicKey) == blob {
				w.json(201, map[string]any{"ssh_key": map[string]any{"id": vultrUUID(k.ID), "name": k.Name, "ssh_key": k.PublicKey, "date_created": c.now().Format(time.RFC3339)}})
				return
			}
		}
		c.next++
		k := SSHKey{ID: c.next, Name: body.Name, PublicKey: body.SSHKey, Fingerprint: fmt.Sprintf("pretend:%d", c.next)}
		c.sshKeys = append(c.sshKeys, k)
		w.json(201, map[string]any{"ssh_key": map[string]any{"id": vultrUUID(k.ID), "name": k.Name, "ssh_key": k.PublicKey, "date_created": c.now().Format(time.RFC3339)}})
	})
}

func (c *Cloud) vultrBlocks(mux *http.ServeMux, missing func(*reply)) {
	show := func(d *Disk) map[string]any {
		var on any
		if d.On != "" {
			on = d.On
		}
		return map[string]any{"id": d.ID, "label": d.Name, "size_gb": d.GB, "region": d.Region, "cost": number(fmt.Sprintf("%.2f", vultrSnapshotGB*float64(d.GB))), "attached_to_instance": on, "date_created": d.Created.Format(time.RFC3339), "block_type": "high_perf", "mount_id": ""}
	}
	c.handle(mux, "GET /v2/blocks", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, show(&d))
		}
		vultrList(w, r, "/blocks", "blocks", rows)
	})
	c.handle(mux, "GET /v2/blocks/{id}", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, map[string]any{"block": show(d)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/blocks/{id}", remove, func(w *reply, r *http.Request) {
		d := c.disk(r.PathValue("id"))
		switch {
		case d == nil:
			missing(w)
		case d.On != "":
			w.fail(400, "Invalid request", "Block storage is attached to an instance")
		default:
			d.GoneAt = c.now()
			w.status = 204
		}
	})
}

func (c *Cloud) vultrAddresses(mux *http.ServeMux, missing func(*reply)) {
	show := func(a *Address) map[string]any {
		var on any
		if a.On != "" {
			on = a.On
		}
		return map[string]any{"id": a.ID, "ip": a.IP, "region": a.Region, "instance_id": on, "label": "reserved-" + a.ID}
	}
	c.handle(mux, "GET /v2/reserved-ips", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, a := range present(c, c.ips, func(a *Address) time.Time { return a.GoneAt }) {
			rows = append(rows, show(&a))
		}
		vultrList(w, r, "/reserved-ips", "reserved_ips", rows)
	})
	c.handle(mux, "GET /v2/reserved-ips/{id}", look, func(w *reply, r *http.Request) {
		if a := c.address(r.PathValue("id")); a != nil {
			w.json(200, map[string]any{"reserved_ip": show(a)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/reserved-ips/{id}", remove, func(w *reply, r *http.Request) {
		a := c.address(r.PathValue("id"))
		switch {
		case a == nil:
			missing(w)
		case a.On != "":
			w.fail(400, "Invalid request", "Reserved IP is attached to an instance")
		default:
			a.GoneAt = c.now()
			w.status = 204
		}
	})
}
