package pretend

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DigitalOcean, from its published OpenAPI document:
// https://api-engineering.nyc3.cdn.digitaloceanspaces.com/spec-ci/DigitalOcean-public.v2.yaml.

// Prices for the two middle sizes: https://www.digitalocean.com/pricing/droplets.
var digitalOceanSizes = []Size{
	{Name: "s-1vcpu-1gb", Cores: 1, MemoryGB: 1, DiskGB: 25, Hourly: "0.00893", Monthly: "6", Regions: []string{"nyc3", "ams3", "fra1"}},
	{Name: "s-2vcpu-4gb", Cores: 2, MemoryGB: 4, DiskGB: 80, Hourly: "0.03571", Monthly: "24", Regions: []string{"nyc3", "ams3", "fra1"}},
	{Name: "s-4vcpu-8gb", Cores: 4, MemoryGB: 8, DiskGB: 160, Hourly: "0.07143", Monthly: "48", Regions: []string{"nyc3", "ams3"}},
	{Name: "gpu-4000adax1-20gb", Cores: 8, MemoryGB: 32, DiskGB: 500, GPU: "nvidia_rtx4000_ada", GPUs: 1, GPUMemoryGB: 20, Hourly: "0.76", Monthly: "565.44", Regions: []string{"nyc3"}},
}

var digitalOceanPlaces = []struct{ slug, name string }{{"nyc3", "New York 3"}, {"ams3", "Amsterdam 3"}, {"fra1", "Frankfurt 1"}}

const (
	// https://docs.digitalocean.com/products/volumes/details/pricing/
	doVolumeGB = 0.10
	// https://docs.digitalocean.com/products/snapshots/details/pricing/
	doSnapshotGB = 0.06
	// https://docs.digitalocean.com/products/networking/reserved-ips/details/pricing/
	doIdleIP = 5.0
	// A bundled Droplet is charged for at most this many hours a month:
	// https://docs.digitalocean.com/products/droplets/details/pricing/.
	doCapHours = 672
)

var digitalOceanWire = wire{
	key: bearer,
	id:  strconv.Itoa,
	// Volumes go by UUID, unlike everything else here.
	disk: func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) },
	fail: func(_ int, code, message string) (string, []byte) {
		if code == "unauthorized" {
			code = "Unauthorized"
		}
		body, _ := json.Marshal(map[string]string{"id": code, "message": message, "request_id": "00000000-0000-0000-0000-000000000000"})
		return "application/json", body
	},
	routes:   digitalOceanRoutes,
	currency: "USD",
	cost: costs{diskGB: doVolumeGB, imageGB: doSnapshotGB, server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		return c.dropletCost(c.priced(m.Size), d.Hours())
	}},
}

// digitalOceanList answers with one page: 20 rows by default and 200 at most.
func digitalOceanList[T any](w *reply, r *http.Request, field string, all []T, extra map[string]any) {
	rows, at, last := page(r, all, 20, 200)
	if rows == nil {
		rows = []T{}
	}
	pages := map[string]string{}
	if at < last {
		pages["next"] = fmt.Sprintf("https://api.digitalocean.com%s?page=%d", r.URL.Path, at+1)
		pages["last"] = fmt.Sprintf("https://api.digitalocean.com%s?page=%d", r.URL.Path, last)
	}
	out := map[string]any{field: rows, "links": map[string]any{"pages": pages}, "meta": map[string]any{"total": len(all)}}
	for name, value := range extra {
		out[name] = value
	}
	w.json(200, out)
}

// digitalOceanKey renders one registered account key, as the account endpoint
// does.
func (c *Cloud) digitalOceanKey(k SSHKey) map[string]any {
	return map[string]any{"id": k.ID, "fingerprint": k.Fingerprint, "public_key": k.PublicKey, "name": k.Name}
}

// digitalOceanKeyBlob is the key material of an authorized-key line, without
// its type, options or comment: two keys are the same exactly when it matches.
func digitalOceanKeyBlob(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

func (c *Cloud) digitalOceanRegion(slug string) map[string]any {
	for _, at := range digitalOceanPlaces {
		if at.slug == slug {
			sizes := []string{}
			for _, s := range c.sizes {
				for _, region := range s.Regions {
					if region == slug && c.inStock(s.Name, slug) {
						sizes = append(sizes, s.Name)
					}
				}
			}
			return map[string]any{"slug": slug, "name": at.name, "available": true, "features": []string{"metadata"}, "sizes": sizes}
		}
	}
	return nil
}

// A size leaves "regions" where it cannot be made, and is not "available" when
// it can be made nowhere.
func (c *Cloud) digitalOceanSize(s *Size) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	regions := []string{}
	for _, at := range s.Regions {
		if c.inStock(s.Name, at) {
			regions = append(regions, at)
		}
	}
	available := len(regions) > 0
	if !available {
		regions = s.Regions
	}
	out := map[string]any{"slug": s.Name, "memory": int(s.MemoryGB * 1024), "vcpus": s.Cores, "disk": s.DiskGB, "transfer": 1, "price_monthly": json.Number(s.Monthly), "price_hourly": json.Number(s.Hourly), "regions": regions, "available": available, "description": "Basic"}
	if s.GPU != "" {
		out["gpu_info"] = map[string]any{"count": s.GPUs, "model": s.GPU, "vram": map[string]any{"amount": s.GPUMemoryGB, "unit": "gib"}}
	}
	return out
}

func (c *Cloud) droplet(m *Machine) map[string]any {
	volumes := []string{}
	for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
		if d.On == m.ID {
			volumes = append(volumes, d.ID)
		}
	}
	size := c.digitalOceanSize(c.size(m.Size))
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"id": numeric(m.ID), "name": m.Name, "memory": size["memory"], "vcpus": size["vcpus"], "disk": size["disk"], "locked": false, "status": "active",
		"created_at": m.Created.Format(time.RFC3339), "volume_ids": volumes, "snapshot_ids": []int{}, "backup_ids": []int{}, "features": []string{},
		"image": map[string]any{"id": 1, "slug": m.Image, "name": m.Image, "type": "base"}, "size": size, "size_slug": m.Size,
		"networks": map[string]any{"v4": []any{map[string]any{"ip_address": "10.0.0.2", "type": "private"}, map[string]any{"ip_address": fmt.Sprintf("198.51.100.%d", numeric(m.ID)%250+1), "type": "public"}}, "v6": []any{}},
		"region":   c.digitalOceanRegion(m.Region), "tags": tags,
	}
}

func digitalOceanRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) {
		w.fail(404, "not_found", "The resource you were accessing could not be found.")
	}
	c.handle(mux, "GET /v2/droplets", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.droplet(&m))
		}
		digitalOceanList(w, r, "droplets", rows, nil)
	})
	c.handle(mux, "GET /v2/droplets/{id}", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, map[string]any{"droplet": c.droplet(m)})
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v2/droplets", create, func(w *reply, r *http.Request) {
		var body struct {
			Name, Region, Size string
			Image              json.RawMessage
			UserData           string `json:"user_data"`
			Tags               []string
		}
		if decode(r, &body) != nil || body.Name == "" || len(body.Image) == 0 || c.size(body.Size) == nil || c.digitalOceanRegion(body.Region) == nil {
			w.fail(422, "unprocessable_entity", "The request could not be processed.")
			return
		}
		// A snapshot goes by its number. As text it is an unknown slug.
		image := strings.Trim(string(body.Image), `"`)
		if _, err := strconv.Atoi(image); err == nil && (string(body.Image) != image || c.image(image) == nil) {
			w.fail(422, "unprocessable_entity", "You specified an invalid image for Droplet creation.")
			return
		}
		// The words are not in the document. The adapter relies on them.
		if !c.inStock(body.Size, body.Region) {
			w.fail(422, "unprocessable_entity", "Size is not available in this region.")
			return
		}
		m := c.add(Machine{Name: body.Name, Size: body.Size, Region: body.Region, Image: image, UserData: body.UserData, Tags: body.Tags})
		w.json(202, map[string]any{"droplet": c.droplet(m), "links": map[string]any{"actions": []any{map[string]any{"id": c.next, "rel": "create", "href": "https://api.digitalocean.com/v2/actions/1"}}}})
	})
	// Volumes, snapshots and reserved IPs stay and go on being charged:
	// https://docs.digitalocean.com/products/droplets/how-to/destroy/.
	c.handle(mux, "DELETE /v2/droplets/{id}", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.status = 204
	})
	action := func(i *Image) map[string]any {
		status := "completed"
		if c.now().Before(i.Ready) {
			status = "in-progress"
		}
		return map[string]any{"id": numeric(i.Action), "status": status, "type": "snapshot", "started_at": i.Created.Format(time.RFC3339), "resource_id": numeric(i.From), "resource_type": "droplet"}
	}
	c.handle(mux, "POST /v2/droplets/{id}/actions", create, func(w *reply, r *http.Request) {
		var body struct{ Type, Name string }
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if decode(r, &body) != nil || body.Type != "snapshot" {
			w.fail(422, "unprocessable_entity", "The pretend provider only takes snapshots.")
			return
		}
		i := &Image{Action: c.newID(), ID: c.newID(), Name: body.Name, From: m.ID, Region: m.Region, GB: 2.34, Created: c.now(), Ready: c.now().Add(c.imageTakes)}
		c.images[i.ID] = i
		w.json(201, map[string]any{"action": action(i)})
	})
	c.handle(mux, "GET /v2/droplets/{id}/actions/{action}", look, func(w *reply, r *http.Request) {
		for _, i := range c.images {
			if i.Action != "" && i.Action == r.PathValue("action") && i.From == r.PathValue("id") {
				w.json(200, map[string]any{"action": action(i)})
				return
			}
		}
		missing(w)
	})
	// The number is a number in a Droplet's own list and text elsewhere.
	snapshot := func(i *Image, id any) map[string]any {
		return map[string]any{"id": id, "name": i.Name, "created_at": i.Created.Format(time.RFC3339), "regions": []string{i.Region}, "min_disk_size": 25, "size_gigabytes": i.GB, "resource_id": i.From, "resource_type": "droplet", "tags": []string{}}
	}
	ready := func() []Image {
		var out []Image
		for _, i := range present(c, c.images, func(i *Image) time.Time { return i.GoneAt }) {
			if !c.now().Before(i.Ready) {
				out = append(out, i)
			}
		}
		return out
	}
	c.handle(mux, "GET /v2/droplets/{id}/snapshots", look, func(w *reply, r *http.Request) {
		if c.machine(r.PathValue("id")) == nil {
			missing(w)
			return
		}
		rows := []map[string]any{}
		for _, i := range ready() {
			if i.From == r.PathValue("id") {
				rows = append(rows, snapshot(&i, numeric(i.ID)))
			}
		}
		digitalOceanList(w, r, "snapshots", rows, nil)
	})
	c.handle(mux, "GET /v2/snapshots", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, i := range ready() {
			rows = append(rows, snapshot(&i, i.ID))
		}
		digitalOceanList(w, r, "snapshots", rows, nil)
	})
	c.handle(mux, "GET /v2/snapshots/{id}", look, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			w.json(200, map[string]any{"snapshot": snapshot(i, i.ID)})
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
	c.digitalOceanStorage(mux, missing)
	c.handle(mux, "GET /v2/sizes", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for i := range c.sizes {
			rows = append(rows, c.digitalOceanSize(&c.sizes[i]))
		}
		digitalOceanList(w, r, "sizes", rows, nil)
	})
	c.handle(mux, "GET /v2/regions", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, at := range digitalOceanPlaces {
			rows = append(rows, c.digitalOceanRegion(at.slug))
		}
		digitalOceanList(w, r, "regions", rows, nil)
	})
	c.handle(mux, "GET /v2/account", look, func(w *reply, r *http.Request) {
		key := c.keys[bearer(r)]
		w.json(200, map[string]any{"account": map[string]any{"uuid": "person-" + key.Account, "status": "active", "droplet_limit": 25, "team": map[string]any{"uuid": key.Account, "name": "Pretend team"}}})
	})
	c.handle(mux, "GET /v2/account/keys", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, k := range c.sshKeys {
			rows = append(rows, c.digitalOceanKey(k))
		}
		digitalOceanList(w, r, "ssh_keys", rows, nil)
	})
	c.handle(mux, "POST /v2/account/keys", create, func(w *reply, r *http.Request) {
		var body struct {
			Name      string `json:"name"`
			PublicKey string `json:"public_key"`
		}
		if decode(r, &body) != nil || body.Name == "" || body.PublicKey == "" {
			w.fail(422, "unprocessable_entity", "The request could not be processed.")
			return
		}
		// Registering the same material twice reuses the key, as the real
		// account does; the adapter also looks before it registers.
		blob := digitalOceanKeyBlob(body.PublicKey)
		for _, k := range c.sshKeys {
			if digitalOceanKeyBlob(k.PublicKey) == blob {
				w.json(201, map[string]any{"ssh_key": c.digitalOceanKey(k)})
				return
			}
		}
		c.next++
		k := SSHKey{ID: c.next, Name: body.Name, PublicKey: body.PublicKey, Fingerprint: fmt.Sprintf("pretend:%d", c.next)}
		c.sshKeys = append(c.sshKeys, k)
		w.json(201, map[string]any{"ssh_key": c.digitalOceanKey(k)})
	})
	c.digitalOceanBills(mux, missing)
}

func (c *Cloud) digitalOceanStorage(mux *http.ServeMux, missing func(*reply)) {
	volume := func(d *Disk) map[string]any {
		on := []int{}
		if d.On != "" {
			on = append(on, numeric(d.On))
		}
		return map[string]any{"id": d.ID, "name": d.Name, "droplet_ids": on, "size_gigabytes": d.GB, "created_at": d.Created.Format(time.RFC3339), "region": c.digitalOceanRegion(d.Region), "tags": []string{}}
	}
	c.handle(mux, "GET /v2/volumes", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, volume(&d))
		}
		digitalOceanList(w, r, "volumes", rows, nil)
	})
	c.handle(mux, "GET /v2/volumes/{id}", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, map[string]any{"volume": volume(d)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/volumes/{id}", remove, func(w *reply, r *http.Request) {
		d := c.disk(r.PathValue("id"))
		switch {
		case d == nil:
			missing(w)
		case d.On != "":
			w.fail(409, "conflict", "volume is attached to a Droplet")
		default:
			d.GoneAt = c.now()
			w.status = 204
		}
	})
	address := func(a *Address) map[string]any {
		var on any
		if m := c.machine(a.On); m != nil {
			on = c.droplet(m)
		}
		return map[string]any{"ip": a.IP, "region": c.digitalOceanRegion(a.Region), "droplet": on, "locked": false}
	}
	byIP := func(ip string) *Address {
		for id, a := range c.ips {
			if a.IP == ip && c.address(id) != nil {
				return a
			}
		}
		return nil
	}
	c.handle(mux, "GET /v2/reserved_ips", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, a := range present(c, c.ips, func(a *Address) time.Time { return a.GoneAt }) {
			rows = append(rows, address(&a))
		}
		digitalOceanList(w, r, "reserved_ips", rows, nil)
	})
	c.handle(mux, "GET /v2/reserved_ips/{ip}", look, func(w *reply, r *http.Request) {
		if a := byIP(r.PathValue("ip")); a != nil {
			w.json(200, map[string]any{"reserved_ip": address(a)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v2/reserved_ips/{ip}", remove, func(w *reply, r *http.Request) {
		if a := byIP(r.PathValue("ip")); a != nil {
			a.GoneAt = c.now()
			w.status = 204
			return
		}
		missing(w)
	})
}

// billLine is one resource in one month.
type billLine struct {
	product, id, uuid, name string
	from, to                time.Time
	dollars                 float64
}

func monthOf(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// dropletCost is one Droplet's price for some hours of one month.
func (c *Cloud) dropletCost(size *Size, hours float64) float64 {
	if size.GPU == "" && hours >= doCapHours {
		return number(size.Monthly)
	}
	return max(number(size.Hourly)*max(hours, 1.0/60), 0.01)
}

// bill works out one UTC month the way the pricing pages say: Droplets by the
// second, at least a minute and a cent, at most the monthly price.
func (c *Cloud) bill(month time.Time) []billLine {
	end := month.AddDate(0, 1, 0)
	hours := end.Sub(month).Hours()
	if now := c.now(); now.Before(end) {
		end = now
	}
	span := func(created, gone time.Time) (from, to time.Time, ok bool) {
		from, to = created, end
		if from.Before(month) {
			from = month
		}
		if !gone.IsZero() && gone.Before(to) {
			to = gone
		}
		return from, to, to.After(from)
	}
	var out []billLine
	for _, m := range c.machines {
		size := c.size(m.Size)
		from, to, ok := span(m.Created, m.GoneAt)
		if !ok || size == nil {
			continue
		}
		out = append(out, billLine{product: "Droplets", id: m.ID, name: m.Name, from: from, to: to, dollars: c.dropletCost(size, to.Sub(from).Hours())})
	}
	for _, d := range c.disks {
		if from, to, ok := span(d.Created, d.GoneAt); ok {
			out = append(out, billLine{product: "Volumes", id: strings.TrimLeft(d.ID[24:], "0"), uuid: d.ID, name: d.Name, from: from, to: to, dollars: doVolumeGB * float64(d.GB) * to.Sub(from).Hours() / hours})
		}
	}
	for _, i := range c.images {
		if from, to, ok := span(i.Ready, i.GoneAt); ok {
			out = append(out, billLine{product: "Droplet Snapshots", id: i.ID, name: i.Name, from: from, to: to, dollars: doSnapshotGB * i.GB * to.Sub(from).Hours() / hours})
		}
	}
	return out
}

// digitalOceanBills lists one invoice for each finished month with anything in
// it, and a preview of the month still running.
func (c *Cloud) digitalOceanBills(mux *http.ServeMux, missing func(*reply)) {
	uuid := func(month time.Time) string { return "invoice-" + month.Format("2006-01") }
	summary := func(month time.Time) map[string]any {
		total := 0.0
		for _, line := range c.bill(month) {
			total += line.dollars
		}
		return map[string]any{"invoice_uuid": uuid(month), "invoice_id": month.Format("200601"), "amount": strconv.FormatFloat(total, 'f', 2, 64), "invoice_period": month.Format("2006-01")}
	}
	first := func() time.Time {
		month := monthOf(c.now())
		for _, m := range c.machines {
			if at := monthOf(m.Created); at.Before(month) {
				month = at
			}
		}
		for _, d := range c.disks {
			if at := monthOf(d.Created); at.Before(month) {
				month = at
			}
		}
		return month
	}
	c.handle(mux, "GET /v2/customers/my/invoices", look, func(w *reply, r *http.Request) {
		current := monthOf(c.now())
		rows := []map[string]any{}
		for month := first(); month.Before(current); month = month.AddDate(0, 1, 0) {
			rows = append(rows, summary(month))
		}
		preview := summary(current)
		preview["updated_at"] = c.now().Format(time.RFC3339)
		digitalOceanList(w, r, "invoices", rows, map[string]any{"invoice_preview": preview})
	})
	c.handle(mux, "GET /v2/customers/my/invoices/{uuid}", look, func(w *reply, r *http.Request) {
		for month := first(); !month.After(c.now()); month = month.AddDate(0, 1, 0) {
			if uuid(month) != r.PathValue("uuid") {
				continue
			}
			rows := []map[string]any{}
			for _, line := range c.bill(month) {
				rows = append(rows, map[string]any{"product": line.product, "resource_id": line.id, "resource_uuid": line.uuid, "group_description": "", "description": line.name, "amount": strconv.FormatFloat(line.dollars, 'f', 2, 64), "duration": strconv.Itoa(int(math.Ceil(line.to.Sub(line.from).Hours()))), "duration_unit": "Hours", "start_time": line.from.Format(time.RFC3339), "end_time": line.to.Format(time.RFC3339), "project_name": "pretend"})
			}
			digitalOceanList(w, r, "invoice_items", rows, nil)
			return
		}
		missing(w)
	})
}
