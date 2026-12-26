package pretend

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Hetzner Cloud, from https://docs.hetzner.cloud/cloud.spec.json and
// https://docs.hetzner.cloud/changelog.

var hetznerSizes = []Size{
	{Name: "cx23", Cores: 2, MemoryGB: 4, DiskGB: 40, Hourly: "0.0080000000", Monthly: "4.9900000000", Regions: []string{"fsn1", "nbg1", "hel1"}},
	{Name: "cx33", Cores: 4, MemoryGB: 8, DiskGB: 80, Hourly: "0.0120000000", Monthly: "7.4900000000", Regions: []string{"fsn1", "nbg1", "hel1"}},
	{Name: "ccx23", Cores: 4, MemoryGB: 16, DiskGB: 160, Hourly: "0.0400000000", Monthly: "24.4900000000", Regions: []string{"fsn1", "ash"}},
}

var hetznerPlaces = []struct{ name, city, country string }{{"fsn1", "Falkenstein", "DE"}, {"nbg1", "Nuremberg", "DE"}, {"hel1", "Helsinki", "FI"}, {"ash", "Ashburn, VA", "US"}}

const (
	// EUR 0.50 a month: https://docs.hetzner.com/cloud/servers/overview/.
	hetznerIPMonth  = "0.5000000000"
	hetznerIPHour   = "0.0008000000"
	hetznerVolumeGB = "0.0440000000"
	hetznerImageGB  = "0.0110000000"
)

var hetznerWire = wire{
	key: bearer,
	id:  strconv.Itoa,
	fail: func(_ int, code, message string) (string, []byte) {
		body, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": message, "details": nil}})
		return "application/json", body
	},
	routes:   hetznerRoutes,
	currency: "EUR",
	// Each started hour counts, up to the monthly price.
	cost: costs{addressHour: number(hetznerIPHour), diskGB: number(hetznerVolumeGB), imageGB: number(hetznerImageGB), server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		size := c.priced(m.Size)
		return min(number(size.Hourly)*startedHours(d), number(size.Monthly))
	}},
}

func hetznerPrice(net string) map[string]string {
	return map[string]string{"net": net, "gross": strconv.FormatFloat(number(net)*1.19, 'f', 16, 64)}
}

func hetznerPlace(name string) map[string]any {
	for i, at := range hetznerPlaces {
		if at.name == name {
			return map[string]any{"id": i + 1, "name": at.name, "description": at.city + " DC Park 1", "city": at.city, "country": at.country, "latitude": 50.4, "longitude": 12.3, "network_zone": "eu-central"}
		}
	}
	return nil
}

func numeric(id string) int { n, _ := strconv.Atoi(id); return n }

// hetznerList answers with one page: 25 rows by default and 50 at most.
func hetznerList[T any](w *reply, r *http.Request, field string, rows []T) {
	total := len(rows)
	rows, at, last := page(r, rows, 25, 50)
	pagination := map[string]any{"page": at, "per_page": 25, "previous_page": nil, "next_page": nil, "last_page": last, "total_entries": total}
	if at > 1 {
		pagination["previous_page"] = at - 1
	}
	if at < last {
		pagination["next_page"] = at + 1
	}
	if rows == nil {
		rows = []T{}
	}
	w.json(200, map[string]any{field: rows, "meta": map[string]any{"pagination": pagination}})
}

func (c *Cloud) hetznerServer(m *Machine) map[string]any {
	status := "running"
	if !m.GoneAt.IsZero() {
		status = "deleting"
	}
	volumes, floats := []int{}, []int{}
	for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
		if d.On == m.ID {
			volumes = append(volumes, numeric(d.ID))
		}
	}
	var v4 any
	for _, a := range present(c, c.ips, func(a *Address) time.Time { return a.GoneAt }) {
		if a.On == m.ID && a.Floating {
			floats = append(floats, numeric(a.ID))
		} else if a.On == m.ID {
			v4 = map[string]any{"id": numeric(a.ID), "ip": a.IP, "blocked": false, "dns_ptr": "static.example.com"}
		}
	}
	size := c.size(m.Size)
	labels := m.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	// "datacenter" is absent since 1 July 2026, per the changelog.
	return map[string]any{
		"id": numeric(m.ID), "name": m.Name, "status": status, "created": m.Created.Format(time.RFC3339),
		"public_net":  map[string]any{"ipv4": v4, "ipv6": nil, "floating_ips": floats, "firewalls": []any{}},
		"private_net": []any{}, "location": hetznerPlace(m.Region), "server_type": c.hetznerType(size),
		"image": map[string]any{"id": 1, "name": m.Image, "type": "system"}, "labels": labels, "volumes": volumes,
		"locked": false, "protection": map[string]bool{"delete": false, "rebuild": false},
	}
}

func (c *Cloud) hetznerType(s *Size) map[string]any {
	if s == nil {
		return map[string]any{"id": 0, "name": ""}
	}
	prices, places := []any{}, []any{}
	index := 0
	for i := range c.sizes {
		if c.sizes[i].Name == s.Name {
			index = i + 1
		}
	}
	for _, at := range s.Regions {
		prices = append(prices, map[string]any{"location": at, "price_hourly": hetznerPrice(s.Hourly), "price_monthly": hetznerPrice(s.Monthly), "included_traffic": 21990232555520, "price_per_tb_traffic": hetznerPrice("1.0000000000")})
		places = append(places, map[string]any{"id": hetznerPlace(at)["id"], "name": at, "deprecation": nil, "recommended": true, "available": c.inStock(s.Name, at)})
	}
	return map[string]any{"id": index, "name": s.Name, "description": strings.ToUpper(s.Name), "cores": s.Cores, "memory": s.MemoryGB, "disk": s.DiskGB, "architecture": "x86", "cpu_type": "shared", "storage_type": "local", "deprecation": nil, "prices": prices, "locations": places}
}

func hetznerRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "not_found", "resource not found") }
	action := func(command string) map[string]any {
		return map[string]any{"id": c.next, "command": command, "status": "running", "progress": 0, "started": c.now().Format(time.RFC3339), "finished": nil, "resources": []any{}, "error": nil}
	}
	c.handle(mux, "GET /v1/servers", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.hetznerServer(&m))
		}
		hetznerList(w, r, "servers", rows)
	})
	c.handle(mux, "GET /v1/servers/{id}", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, map[string]any{"server": c.hetznerServer(m)})
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v1/servers", create, func(w *reply, r *http.Request) {
		var body struct {
			Name      string            `json:"name"`
			Type      string            `json:"server_type"`
			Image     string            `json:"image"`
			Location  string            `json:"location"`
			UserData  string            `json:"user_data"`
			Labels    map[string]string `json:"labels"`
			PublicNet struct {
				IPv4 *bool `json:"enable_ipv4"`
			} `json:"public_net"`
		}
		if decode(r, &body) != nil || body.Name == "" || body.Image == "" || c.size(body.Type) == nil || hetznerPlace(body.Location) == nil {
			w.fail(422, "invalid_input", "invalid input")
			return
		}
		if !c.inStock(body.Type, body.Location) {
			w.fail(412, "resource_unavailable", "server type is not available for order in this location")
			return
		}
		m := c.add(Machine{Name: body.Name, Size: body.Type, Region: body.Location, Image: body.Image, UserData: body.UserData, Labels: body.Labels})
		if body.PublicNet.IPv4 == nil || *body.PublicNet.IPv4 {
			c.addAddress(Address{Region: m.Region, On: m.ID, AutoDelete: !c.addressStays})
		}
		w.json(201, map[string]any{"server": c.hetznerServer(m), "action": action("create_server"), "next_actions": []any{}, "root_password": nil})
	})
	// Volumes and addresses that are not set to go with it are only detached.
	c.handle(mux, "DELETE /v1/servers/{id}", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if !m.GoneAt.IsZero() {
			w.fail(423, "locked", "server is locked")
			return
		}
		c.end(m)
		w.json(200, map[string]any{"action": action("delete_server")})
	})
	c.handle(mux, "POST /v1/servers/{id}/actions/create_image", create, func(w *reply, r *http.Request) {
		var body struct {
			Type, Description string
		}
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if decode(r, &body) != nil || body.Type != "snapshot" {
			w.fail(422, "invalid_input", "invalid input")
			return
		}
		i := &Image{ID: c.newID(), Name: body.Description, From: m.ID, Region: m.Region, GB: 2.5, Created: c.now(), Ready: c.now().Add(c.imageTakes)}
		c.images[i.ID] = i
		w.json(201, map[string]any{"image": c.hetznerImage(i), "action": action("create_image")})
	})
	c.handle(mux, "GET /v1/images", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, i := range present(c, c.images, func(i *Image) time.Time { return i.GoneAt }) {
			rows = append(rows, c.hetznerImage(&i))
		}
		hetznerList(w, r, "images", rows)
	})
	c.handle(mux, "GET /v1/images/{id}", look, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			w.json(200, map[string]any{"image": c.hetznerImage(i)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v1/images/{id}", remove, func(w *reply, r *http.Request) {
		if i := c.image(r.PathValue("id")); i != nil {
			i.GoneAt = c.now()
			w.status = 204
			return
		}
		missing(w)
	})
	c.hetznerDisks(mux, missing)
	c.hetznerAddresses(mux, missing)
	c.handle(mux, "GET /v1/locations", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, at := range hetznerPlaces {
			rows = append(rows, hetznerPlace(at.name))
		}
		hetznerList(w, r, "locations", rows)
	})
	c.handle(mux, "GET /v1/server_types", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for i := range c.sizes {
			rows = append(rows, c.hetznerType(&c.sizes[i]))
		}
		hetznerList(w, r, "server_types", rows)
	})
	c.handle(mux, "GET /v1/pricing", look, func(w *reply, _ *http.Request) {
		addresses := []any{}
		for _, at := range hetznerPlaces {
			addresses = append(addresses, map[string]any{"location": at.name, "price_hourly": hetznerPrice(hetznerIPHour), "price_monthly": hetznerPrice(hetznerIPMonth)})
		}
		w.json(200, map[string]any{"pricing": map[string]any{
			"currency": "EUR", "vat_rate": "19.000000",
			"primary_ips":  []any{map[string]any{"type": "ipv4", "prices": addresses}},
			"floating_ips": []any{map[string]any{"type": "ipv4", "prices": addresses}},
			"image":        map[string]any{"price_per_gb_month": hetznerPrice(hetznerImageGB)},
			"volume":       map[string]any{"price_per_gb_month": hetznerPrice(hetznerVolumeGB)},
		}})
	})
}

func (c *Cloud) hetznerImage(i *Image) map[string]any {
	status, size := "available", any(i.GB)
	if c.now().Before(i.Ready) {
		status, size = "creating", nil
	}
	return map[string]any{"id": numeric(i.ID), "type": "snapshot", "status": status, "name": nil, "description": i.Name, "image_size": size, "disk_size": 40, "created": i.Created.Format(time.RFC3339), "labels": map[string]string{}, "architecture": "x86", "created_from": map[string]any{"id": numeric(i.From), "name": "server"}}
}

func (c *Cloud) hetznerDisks(mux *http.ServeMux, missing func(*reply)) {
	show := func(d *Disk) map[string]any {
		var server, assignee any
		if d.On != "" {
			server, assignee = numeric(d.On), map[string]any{"id": numeric(d.On), "type": "server"}
		}
		return map[string]any{"id": numeric(d.ID), "name": d.Name, "created": d.Created.Format(time.RFC3339), "server": server, "assignee": assignee, "location": hetznerPlace(d.Region), "size": d.GB, "status": "available", "labels": map[string]string{}}
	}
	c.handle(mux, "GET /v1/volumes", look, func(w *reply, r *http.Request) {
		rows := []map[string]any{}
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, show(&d))
		}
		hetznerList(w, r, "volumes", rows)
	})
	c.handle(mux, "GET /v1/volumes/{id}", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, map[string]any{"volume": show(d)})
			return
		}
		missing(w)
	})
	c.handle(mux, "DELETE /v1/volumes/{id}", remove, func(w *reply, r *http.Request) {
		d := c.disk(r.PathValue("id"))
		switch {
		case d == nil:
			missing(w)
		case d.On != "":
			w.fail(423, "locked", "volume is attached to a server")
		default:
			d.GoneAt = c.now()
			w.status = 204
		}
	})
}

func (c *Cloud) hetznerAddresses(mux *http.ServeMux, missing func(*reply)) {
	show := func(a *Address) map[string]any {
		var on any
		if a.On != "" {
			on = numeric(a.On)
		}
		out := map[string]any{"id": numeric(a.ID), "name": "ip-" + a.ID, "type": "ipv4", "ip": a.IP, "created": a.Created.Format(time.RFC3339), "labels": map[string]string{}}
		if a.Floating {
			out["home_location"], out["server"] = hetznerPlace(a.Region), on
			return out
		}
		// "unassigned" is a type of its own since 23 September 2026.
		out["location"], out["auto_delete"], out["assignee_id"], out["assignee_type"] = hetznerPlace(a.Region), a.AutoDelete, on, "server"
		if on == nil {
			out["assignee_type"] = "unassigned"
		}
		return out
	}
	for _, kind := range []struct {
		path, one string
		floating  bool
	}{{"primary_ips", "primary_ip", false}, {"floating_ips", "floating_ip", true}} {
		c.handle(mux, "GET /v1/"+kind.path, look, func(w *reply, r *http.Request) {
			rows := []map[string]any{}
			for _, a := range present(c, c.ips, func(a *Address) time.Time { return a.GoneAt }) {
				if a.Floating == kind.floating {
					rows = append(rows, show(&a))
				}
			}
			hetznerList(w, r, kind.path, rows)
		})
		c.handle(mux, "GET /v1/"+kind.path+"/{id}", look, func(w *reply, r *http.Request) {
			if a := c.address(r.PathValue("id")); a != nil && a.Floating == kind.floating {
				w.json(200, map[string]any{kind.one: show(a)})
				return
			}
			missing(w)
		})
		c.handle(mux, "DELETE /v1/"+kind.path+"/{id}", remove, func(w *reply, r *http.Request) {
			a := c.address(r.PathValue("id"))
			switch {
			case a == nil || a.Floating != kind.floating:
				missing(w)
			case a.On != "" && !a.Floating:
				// Refused since 1 May 2026, per the changelog.
				w.fail(422, "must_be_unassigned", "primary IP must be unassigned")
			default:
				a.GoneAt = c.now()
				w.status = 204
			}
		})
	}
}
