package pretend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Shadeform, from https://api.shadeform.ai/v1/openapi.json.

var shadeformSizes = []Size{
	{Name: "hyperstack:A6000", Cores: 16, MemoryGB: 64, DiskGB: 500, GPU: "A6000", GPUs: 1, GPUMemoryGB: 48, Hourly: "0.50", Regions: []string{"canada-1"}},
	{Name: "lambdalabs:H100", Cores: 26, MemoryGB: 200, DiskGB: 1000, GPU: "H100", GPUs: 1, GPUMemoryGB: 80, Hourly: "2.49", Regions: []string{"us-east-1"}},
}

var shadeformWire = wire{
	key:      func(r *http.Request) string { return r.Header.Get("X-API-KEY") },
	id:       shadeformID,
	currency: "USD",
	cost: costs{server: func(c *Cloud, m *Machine, d time.Duration) float64 {
		return number(c.priced(m.Size).Hourly) * d.Hours()
	}},
	// A refused key answers in problem+json, a conflict in JSON with a code,
	// and most other failures in plain words.
	fail: func(status int, code, message string) (string, []byte) {
		switch status {
		case 401, 403:
			body, _ := json.Marshal(map[string]any{"title": http.StatusText(status), "status": status, "detail": message})
			return "application/problem+json", body
		case 409:
			body, _ := json.Marshal(map[string]string{"error": message, "error_code": code})
			return "application/json", body
		}
		return "text/plain; charset=utf-8", []byte(message)
	},
	routes: shadeformRoutes,
}

func shadeformID(n int) string { return fmt.Sprintf("d290f1ee-6c54-4b01-90e6-%012d", n) }

func (c *Cloud) shadeform(m *Machine) map[string]any {
	cloud, kind, _ := strings.Cut(m.Size, ":")
	status, volumes := "active", []string{}
	if !m.GoneAt.IsZero() {
		status = "deleting"
	}
	for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
		if d.On == m.ID {
			volumes = append(volumes, d.ID)
		}
	}
	size := c.size(m.Size)
	if size == nil {
		size = &Size{Hourly: "0"}
	}
	var end any
	if !m.EndAt.IsZero() || m.SpendCents > 0 {
		dates := map[string]any{"date_threshold": nil, "spend_threshold": nil}
		if !m.EndAt.IsZero() {
			dates["date_threshold"] = m.EndAt.Format(time.RFC3339)
		}
		if m.SpendCents > 0 {
			dates["spend_threshold"] = fmt.Sprintf("%.2f", float64(m.SpendCents)/100)
		}
		end = dates
	}
	cost := number(size.Hourly) * c.now().Sub(m.Created).Hours()
	return map[string]any{
		"id": m.ID, "cloud": cloud, "region": m.Region, "shade_instance_type": kind, "cloud_instance_type": kind, "cloud_assigned_id": "assigned-" + m.ID, "shade_cloud": true, "flex_vm": false,
		"name": m.Name, "configuration": c.shadeformHardware(size, m.Image), "ip": "203.0.113.20", "ssh_user": "shadeform", "ssh_port": 22, "ssh_key_id": shadeformID(1),
		"status": status, "status_details": "", "cost_estimate": fmt.Sprintf("%.2f", cost), "hourly_price": int(number(size.Hourly)*100 + 0.5), "created_at": m.Created.Format(time.RFC3339), "active_at": m.Created.Format(time.RFC3339), "deleted_at": nil,
		"boot_time": map[string]int{"min_boot_in_sec": 120, "max_boot_in_sec": 300}, "tags": m.Tags, "volume_ids": volumes, "auto_delete": end, "rental_terms": map[string]any{},
	}
}

func (c *Cloud) shadeformHardware(s *Size, os string) map[string]any {
	return map[string]any{"memory_in_gb": int(s.MemoryGB), "storage_in_gb": s.DiskGB, "vcpus": s.Cores, "num_gpus": s.GPUs, "gpu_type": s.GPU, "gpu_manufacturer": "nvidia", "interconnect": "pcie", "nvlink": false, "vram_per_gpu_in_gb": s.GPUMemoryGB, "os": os, "os_options": []string{"ubuntu22.04_cuda12.2_shade_os"}}
}

// ends reads the thresholds given and leaves the others as they are.
func (m *Machine) ends(date, spend *string) bool {
	if date != nil {
		at, err := time.Parse(time.RFC3339, *date)
		if err != nil {
			return false
		}
		m.EndAt = at.UTC()
	}
	if spend != nil {
		m.SpendCents = int64(number(*spend)*100 + 0.5)
	}
	return true
}

func shadeformRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "", "no such resource on this account") }
	type autoDelete struct {
		Date  *string `json:"date_threshold"`
		Spend *string `json:"spend_threshold"`
	}
	c.handle(mux, "GET /v1/instances", look, func(w *reply, _ *http.Request) {
		// An empty list is null in the document.
		var rows []map[string]any
		for _, m := range present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt }) {
			rows = append(rows, c.shadeform(&m))
		}
		w.json(200, map[string]any{"instances": rows})
	})
	c.handle(mux, "GET /v1/instances/{id}/info", look, func(w *reply, r *http.Request) {
		if m := c.machine(r.PathValue("id")); m != nil {
			w.json(200, c.shadeform(m))
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v1/instances/create", create, func(w *reply, r *http.Request) {
		var body struct {
			Cloud, Name, Region, OS string
			Type                    string `json:"shade_instance_type"`
			Tags                    []string
			AutoDelete              *autoDelete `json:"auto_delete"`
			Launch                  struct {
				Script struct {
					Base64 string `json:"base64_script"`
				} `json:"script_configuration"`
			} `json:"launch_configuration"`
		}
		if decode(r, &body) != nil || body.Name == "" || len(body.Name) > 50 || c.size(body.Cloud+":"+body.Type) == nil {
			w.fail(400, "", "the body could not be read")
			return
		}
		size := body.Cloud + ":" + body.Type
		// The document names no code for this. The adapter reads the words.
		if !c.inStock(size, body.Region) {
			w.fail(409, "INSTANCE_TYPE_UNAVAILABLE", "the instance type is unavailable in this region")
			return
		}
		m := Machine{Name: body.Name, Size: size, Region: body.Region, Image: body.OS, Tags: body.Tags, UserData: body.Launch.Script.Base64}
		if body.AutoDelete != nil && !m.ends(body.AutoDelete.Date, body.AutoDelete.Spend) {
			w.fail(400, "", "the body could not be read")
			return
		}
		w.json(200, map[string]string{"id": c.add(m).ID, "status": "creating"})
	})
	c.handle(mux, "POST /v1/instances/{id}/update", create, func(w *reply, r *http.Request) {
		var body struct {
			AutoDelete autoDelete `json:"auto_delete"`
		}
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		if decode(r, &body) != nil || !m.ends(body.AutoDelete.Date, body.AutoDelete.Spend) {
			w.fail(400, "", "the body could not be read")
			return
		}
		w.status = 200
	})
	// Charging ends once an instance is "deleting":
	// https://docs.shadeform.ai/api-reference/instances/instances-delete.
	c.handle(mux, "POST /v1/instances/{id}/delete", remove, func(w *reply, r *http.Request) {
		m := c.machine(r.PathValue("id"))
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.status = 200
	})
	// The price list needs no key: "security: []" in the document.
	c.handle(mux, "GET /v1/instances/types", nothing, func(w *reply, _ *http.Request) {
		rows := []any{}
		for i := range c.sizes {
			s := &c.sizes[i]
			cloud, kind, _ := strings.Cut(s.Name, ":")
			where := []any{}
			for _, at := range s.Regions {
				where = append(where,
					map[string]any{"region": at, "display_name": at, "available": c.inStock(s.Name, at), "rental_type": "on_demand"},
					map[string]any{"region": at, "display_name": at, "available": true, "rental_type": "spot"})
			}
			rows = append(rows, map[string]any{"cloud": cloud, "shade_instance_type": kind, "cloud_instance_type": kind, "configuration": c.shadeformHardware(s, ""), "hourly_price": int(number(s.Hourly)*100 + 0.5), "deployment_type": "vm", "availability": where, "boot_time": map[string]int{"min_boot_in_sec": 120, "max_boot_in_sec": 300}})
		}
		w.json(200, map[string]any{"instance_types": rows})
	})
	volume := func(d *Disk) map[string]any {
		on := []string{}
		if d.On != "" {
			on = append(on, d.On)
		}
		return map[string]any{"id": d.ID, "cloud": "hyperstack", "cloud_assigned_id": "assigned-" + d.ID, "name": d.Name, "region": d.Region, "size_in_gb": d.GB, "fixed_size": true, "supports_multi_mount": false, "cost_estimate": "0.10", "mounted_by": on}
	}
	c.handle(mux, "GET /v1/volumes", look, func(w *reply, _ *http.Request) {
		var rows []map[string]any
		for _, d := range present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt }) {
			rows = append(rows, volume(&d))
		}
		w.json(200, map[string]any{"volumes": rows})
	})
	c.handle(mux, "GET /v1/volumes/{id}/info", look, func(w *reply, r *http.Request) {
		if d := c.disk(r.PathValue("id")); d != nil {
			w.json(200, volume(d))
			return
		}
		missing(w)
	})
	c.handle(mux, "POST /v1/volumes/{id}/delete", remove, func(w *reply, r *http.Request) {
		d := c.disk(r.PathValue("id"))
		switch {
		case d == nil:
			missing(w)
		case d.On != "":
			w.fail(409, "VOLUME_MOUNTED", "the volume is still mounted")
		default:
			d.GoneAt = c.now()
			w.status = 200
		}
	})
}
