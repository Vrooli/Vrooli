package pretend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Linode, from https://www.linode.com/docs/api/ and
// https://www.linode.com/pricing/.

var linodeSizes = []Size{
	{Name: "g6-nanode-1", Cores: 1, MemoryGB: 1, DiskGB: 25, Hourly: "0.0075", Monthly: "5", Regions: []string{"us-east", "us-west", "eu-west"}},
	{Name: "g6-standard-1", Cores: 1, MemoryGB: 2, DiskGB: 50, Hourly: "0.018", Monthly: "12", Regions: []string{"us-east", "us-west", "eu-west", "ap-south"}},
	{Name: "g6-standard-2", Cores: 2, MemoryGB: 4, DiskGB: 80, Hourly: "0.036", Monthly: "24", Regions: []string{"us-east", "eu-west"}},
}

var linodePlaces = []struct{ id, label string }{
	{"us-east", "Newark, NJ"}, {"us-west", "Fremont, CA"}, {"eu-west", "London, UK"}, {"ap-south", "Singapore, SG"},
}

// $0.10 a month for a gigabyte: https://www.linode.com/pricing/.
const linodeVolumeGB = 0.10

var linodeWire = wire{
	key: bearer,
	id:  strconv.Itoa,
	fail: func(_ int, _ string, message string) (string, []byte) {
		body, _ := json.Marshal(map[string]any{"errors": []any{map[string]any{"reason": message, "field": nil}}})
		return "application/json", body
	},
	routes:   linodeRoutes,
	currency: "USD",
	// Whole started hours, up to the monthly cap.
	cost: costs{diskGB: linodeVolumeGB, server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		size := c.priced(m.Size)
		return min(number(size.Hourly)*startedHours(d), number(size.Monthly))
	}},
}

func linodePlace(name string) map[string]any {
	for _, at := range linodePlaces {
		if at.id == name {
			return map[string]any{"id": at.id, "label": at.label, "country": "us", "status": "ok", "capabilities": []string{"Linodes", "NodeBalancers", "Block Storage", "Object Storage"}, "resolvers": map[string]any{}}
		}
	}
	return nil
}

// linodeList answers with one page. Linode reads "page_size" and says how many
// pages there are.
func linodeList[T any](w *reply, r *http.Request, rows []T) {
	size, at := 100, 1
	_, _ = fmt.Sscanf(r.URL.Query().Get("page_size"), "%d", &size)
	_, _ = fmt.Sscanf(r.URL.Query().Get("page"), "%d", &at)
	size, at = min(max(size, 1), 500), max(at, 1)
	pages := max((len(rows)+size-1)/size, 1)
	from := min((at-1)*size, len(rows))
	window := rows[from:min(from+size, len(rows))]
	if window == nil {
		window = []T{}
	}
	w.json(200, map[string]any{"data": window, "page": at, "pages": pages, "results": len(rows)})
}

func (c *Cloud) linodeInstance(m *Machine) map[string]any {
	status := "running"
	if !m.GoneAt.IsZero() {
		status = "deleting"
	}
	size := c.size(m.Size)
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	specs := map[string]any{"vcpus": 0, "memory": 0, "disk": 0, "gpus": 0, "transfer": 1000}
	if size != nil {
		specs = map[string]any{"vcpus": size.Cores, "memory": int64(size.MemoryGB * 1024), "disk": size.DiskGB * 1024, "gpus": size.GPUs, "transfer": 1000}
	}
	return map[string]any{
		"id": numeric(m.ID), "label": m.Name, "region": m.Region, "type": m.Size, "image": m.Image,
		"status": status, "created": m.Created.Format(time.RFC3339),
		// A private address first, so the adapter has to pick the public one.
		"ipv4": []string{fmt.Sprintf("192.168.138.%d", numeric(m.ID)%250+1), fmt.Sprintf("198.51.100.%d", numeric(m.ID)%250+1)},
		"ipv6": "2600:3c03::/64", "tags": tags, "specs": specs, "hypervisor": "kvm", "watchdog_enabled": true,
	}
}

func (c *Cloud) linodeType(s *Size) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	prices := []any{}
	for _, at := range s.Regions {
		prices = append(prices, map[string]any{"id": at, "hourly": number(s.Hourly), "monthly": number(s.Monthly)})
	}
	return map[string]any{
		"id": s.Name, "label": strings.ToUpper(s.Name), "class": "standard", "vcpus": s.Cores,
		"memory": int64(s.MemoryGB * 1024), "disk": s.DiskGB * 1024, "gpus": s.GPUs, "transfer": 1000,
		"price": map[string]any{"hourly": number(s.Hourly), "monthly": number(s.Monthly)}, "region_prices": prices,
	}
}

func (c *Cloud) linodeImage(i *Image) map[string]any {
	status := "available"
	if c.now().Before(i.Ready) {
		status = "creating"
	}
	return map[string]any{
		"id": i.ID, "label": i.Name, "description": i.Name, "type": "manual", "status": status,
		"size": int64(i.GB * 1024), "is_public": false, "created": i.Created.Format(time.RFC3339), "regions": []string{i.Region},
	}
}

func linodeRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "Not found", "Not found") }
	c.handle(mux, "GET /v4/linode/instances", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.linodeInstance(&m))
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "GET /v4/linode/instances/{id}", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, c.linodeInstance(m))
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v4/linode/instances", create, func(w *reply, r *http.Request) {
		var body struct {
			Label          string   `json:"label"`
			Region         string   `json:"region"`
			Type           string   `json:"type"`
			Image          string   `json:"image"`
			AuthorizedKeys []string `json:"authorized_keys"`
			RootPass       string   `json:"root_pass"`
			Tags           []string `json:"tags"`
		}
		if decode(r, &body) != nil || body.Label == "" || body.Image == "" || c.size(body.Type) == nil || linodePlace(body.Region) == nil {
			w.fail(400, "invalid", "Invalid request")
			return
		}
		// Linode takes a root password unless it is given a key to trust.
		if len(body.AuthorizedKeys) == 0 && body.RootPass == "" {
			w.fail(400, "invalid", "root_pass is required if authorized_keys is not provided")
			return
		}
		if !c.inStock(body.Type, body.Region) {
			w.fail(400, "invalid", "Linode is currently out of stock in this region.")
			return
		}
		m := c.add(Machine{Name: body.Label, Size: body.Type, Region: body.Region, Image: body.Image, Tags: body.Tags})
		w.json(200, c.linodeInstance(m))
	})
	c.handle(mux, "DELETE /v4/linode/instances/{id}", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.json(200, map[string]any{})
	})
	c.handle(mux, "POST /v4/linode/instances/{id}/snapshot", create, func(w *reply, r *http.Request) {
		var body struct{ Label string }
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if decode(r, &body) != nil || body.Label == "" {
			w.fail(400, "invalid", "Invalid request")
			return
		}
		i := &Image{ID: c.newID(), Name: body.Label, From: m.ID, Region: m.Region, GB: 2.5, Created: c.now(), Ready: c.now().Add(c.imageTakes)}
		c.images[i.ID] = i
		w.json(200, map[string]any{})
	})
	c.handle(mux, "GET /v4/images", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		manual := r.URL.Query().Get("type") == "manual"
		for _, i := range present(c, c.images, func(i *Image) time.Time { return i.GoneAt }) {
			if !manual || !c.now().Before(i.Ready) {
				rows = append(rows, c.linodeImage(&i))
			}
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "GET /v4/images/{id...}", look, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			w.json(200, c.linodeImage(i))
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v4/images/{id...}", remove, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			i.GoneAt = c.now()
			w.json(200, map[string]any{})
			return
		}
		missing(w)
	})
	c.linodeVolumes(mux, missing)
	c.handle(mux, "GET /v4/linode/types", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for i := range c.sizes {
			rows = append(rows, c.linodeType(&c.sizes[i]))
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "GET /v4/regions", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, at := range linodePlaces {
			rows = append(rows, linodePlace(at.id))
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "GET /v4/profile/sshkeys", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, k := range c.sshKeys {
			rows = append(rows, map[string]any{"id": k.ID, "label": k.Name, "ssh_key": k.PublicKey, "created": c.now().Format(time.RFC3339)})
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "POST /v4/profile/sshkeys", create, func(w *reply, r *http.Request) {
		var body struct {
			Label  string `json:"label"`
			SSHKey string `json:"ssh_key"`
		}
		if decode(r, &body) != nil || body.Label == "" || body.SSHKey == "" {
			w.fail(400, "invalid", "Invalid request")
			return
		}
		blob := keyBlob(body.SSHKey)
		for _, k := range c.sshKeys {
			if keyBlob(k.PublicKey) == blob {
				w.json(200, map[string]any{"id": k.ID, "label": k.Name, "ssh_key": k.PublicKey, "created": c.now().Format(time.RFC3339)})
				return
			}
		}
		c.next++
		k := SSHKey{ID: c.next, Name: body.Label, PublicKey: body.SSHKey, Fingerprint: fmt.Sprintf("pretend:%d", c.next)}
		c.sshKeys = append(c.sshKeys, k)
		w.json(200, map[string]any{"id": k.ID, "label": k.Name, "ssh_key": k.PublicKey, "created": c.now().Format(time.RFC3339)})
	})
}

func (c *Cloud) linodeVolumes(mux *http.ServeMux, missing func(*reply)) {
	show := func(d *Disk) map[string]any {
		var on any
		if d.On != "" {
			on = numeric(d.On)
		}
		return map[string]any{"id": numeric(d.ID), "label": d.Name, "status": "active", "size": d.GB, "region": d.Region, "linode_id": on, "tags": []string{}, "created": d.Created.Format(time.RFC3339), "filesystem_path": "/dev/disk/by-id/scsi-0Linode_Volume_" + d.Name}
	}
	c.handle(mux, "GET /v4/volumes", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, show(&d))
		}
		linodeList(w, r, rows)
	})
	c.handle(mux, "GET /v4/volumes/{id}", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, show(d))
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v4/volumes/{id}", remove, func(w *reply, r *http.Request) {
		d := c.disk(r.PathValue("id"))
		switch {
		case d == nil:
			missing(w)
		case d.On != "":
			w.fail(400, "invalid", "Volume is attached to a Linode")
		default:
			d.GoneAt = c.now()
			w.json(200, map[string]any{})
		}
	})
}
