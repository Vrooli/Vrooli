package pretend

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Akash, from https://akash.network/docs/ and the Cosmos REST (LCD) market and
// deployment paths it publishes. A lease is not a machine: the client creates a
// deployment, takes a bid, creates a lease, sends the manifest, and reads the
// service's public address from the provider's own gateway.

const akashOwner = "akash1qypqxpq9qcrsszg2pvxq6rs0zqg3yyc5lzv7xu"

// The standard shapes this market answers, with a per-block price in uakt.
var akashSizes = []Size{
	{Name: "akash-cpu-small", Cores: 1, MemoryGB: 2, DiskGB: 10, Hourly: "0.000001", Regions: []string{"us-west", "us-east", "eu-central", "ap-southeast"}},
	{Name: "akash-cpu-medium", Cores: 4, MemoryGB: 8, DiskGB: 40, Hourly: "0.000004", Regions: []string{"us-west", "us-east", "eu-central"}},
	{Name: "akash-gpu-rtx4090", Cores: 4, MemoryGB: 16, DiskGB: 100, GPU: "nvidia-rtx-4090", GPUs: 1, GPUMemoryGB: 24, Hourly: "0.000012", Regions: []string{"us-west", "eu-central"}},
}

// per-block prices, in uakt, by shape and place. A place with no entry has no
// open offer for that shape.
var akashBidPrices = map[string]string{
	"akash-cpu-small@us-west":      "1",
	"akash-cpu-small@us-east":      "2",
	"akash-cpu-small@eu-central":   "1",
	"akash-cpu-medium@us-west":     "4",
	"akash-cpu-medium@eu-central":  "3",
	"akash-gpu-rtx4090@us-west":    "12",
	"akash-gpu-rtx4090@eu-central": "10",
}

var akashWire = wire{
	key: bearer,
	id:  strconv.Itoa,
	fail: func(_ int, _ string, message string) (string, []byte) {
		return "application/json", []byte(fmt.Sprintf(`{"code":2,"message":%q}`, message))
	},
	routes:   akashRoutes,
	currency: "AKT",
}

// akashProvider is the address of the one provider a bid comes from. Akash
// providers are identified by an account address.
const akashProvider = "akash1provider0000000000000000000000000000"

func akashPort(dseq uint64) int { return 30000 + int(dseq%10000) }

func akashHost(dseq uint64) string { return fmt.Sprintf("provider-%d.akash.test", dseq) }

// akashMachine is the lease a deployment carries, kept in the shared machine
// map so the same clock, delete and listing behaviour applies.
func (c *Cloud) akashMachine(dseq string) *Machine {
	for _, m := range c.machines {
		if m.Name == "akash-"+dseq {
			return m
		}
	}
	return nil
}

func (c *Cloud) akashLease(m *Machine) map[string]any {
	dseq := strings.TrimPrefix(m.Name, "akash-")
	state := "active"
	if !m.GoneAt.IsZero() {
		state = "closed"
	}
	return map[string]any{
		"lease_id":   map[string]any{"owner": akashOwner, "dseq": dseq, "gseq": 1, "oseq": 1, "provider": akashProvider},
		"state":      state,
		"created_at": m.Created.Format(time.RFC3339),
		"price":      map[string]any{"denom": "uakt", "amount": "1"},
	}
}

func akashRoutes(c *Cloud, mux *http.ServeMux) {
	missing := func(w *reply) { w.fail(404, "not_found", "not found") }
	c.handle(mux, "GET /status", look, func(w *reply, r *http.Request) {
		w.json(200, map[string]any{"result": map[string]any{"node_info": map[string]any{"network": "akashnet-2"}}})
	})
	c.handle(mux, "GET /cosmos/auth/v1beta1/accounts/me", look, func(w *reply, r *http.Request) {
		w.json(200, map[string]any{"account": map[string]any{"address": akashOwner}})
	})
	c.handle(mux, "GET /akash/market/v1beta5/offers/list", look, func(w *reply, r *http.Request) {
		offers := []map[string]any{}
		for key, amount := range akashBidPrices {
			shape, place, _ := strings.Cut(key, "@")
			offers = append(offers, map[string]any{
				"id":    map[string]any{"owner": akashOwner, "dseq": "0", "gseq": 1, "oseq": 1, "provider": akashProvider},
				"shape": shape, "region": place, "available": true,
				"price": map[string]any{"denom": "uakt", "amount": amount},
			})
		}
		w.json(200, map[string]any{"offers": offers, "pagination": map[string]any{"next_key": ""}})
	})
	c.handle(mux, "POST /akash/deployment/v1beta4/deployments", create, func(w *reply, r *http.Request) {
		var body struct {
			Deployment struct {
				ID struct {
					Owner string `json:"owner"`
					DSeq  string `json:"dseq"`
				} `json:"id"`
			} `json:"deployment"`
			Hash string `json:"hash"`
		}
		if decode(r, &body) != nil || body.Deployment.ID.DSeq == "" || body.Hash == "" {
			w.fail(400, "invalid_request", "invalid deployment")
			return
		}
		c.akashDeployments[body.Deployment.ID.DSeq] = true
		w.json(200, map[string]any{"deployment": map[string]any{"id": map[string]any{"owner": akashOwner, "dseq": body.Deployment.ID.DSeq}}})
	})
	c.handle(mux, "GET /akash/market/v1beta5/bids/list", look, func(w *reply, r *http.Request) {
		dseq := r.URL.Query().Get("filters.dseq")
		if !c.akashDeployments[dseq] {
			w.json(200, map[string]any{"bids": []any{}, "pagination": map[string]any{"next_key": ""}})
			return
		}
		amount := "1"
		if c.akashSoldOut {
			w.json(200, map[string]any{"bids": []any{}, "pagination": map[string]any{"next_key": ""}})
			return
		}
		w.json(200, map[string]any{"bids": []map[string]any{{
			"bid_id": map[string]any{"owner": akashOwner, "dseq": dseq, "gseq": 1, "oseq": 1, "provider": akashProvider},
			"state":  "open", "price": map[string]any{"denom": "uakt", "amount": amount},
		}}, "pagination": map[string]any{"next_key": ""}})
	})
	c.handle(mux, "POST /akash/market/v1beta5/leases", create, func(w *reply, r *http.Request) {
		var body struct {
			Lease struct {
				ID struct {
					DSeq     string `json:"dseq"`
					Provider string `json:"provider"`
				} `json:"lease_id"`
			} `json:"lease"`
		}
		if decode(r, &body) != nil || body.Lease.ID.DSeq == "" || !c.akashDeployments[body.Lease.ID.DSeq] {
			w.fail(400, "invalid_request", "no such deployment")
			return
		}
		m := c.add(Machine{Name: "akash-" + body.Lease.ID.DSeq, Size: "akash-cpu-small", Region: "us-west"})
		w.json(200, map[string]any{"lease": c.akashLease(m)})
	})
	c.handle(mux, "PUT /akash/deployment/v1beta4/deployments/{dseq}/manifests", create, func(w *reply, r *http.Request) {
		var body struct{ Manifest string }
		if decode(r, &body) != nil || body.Manifest == "" {
			w.fail(400, "invalid_request", "empty manifest")
			return
		}
		if _, err := base64.StdEncoding.DecodeString(body.Manifest); err != nil {
			w.fail(400, "invalid_request", "manifest is not base64")
			return
		}
		if c.akashMachine(r.PathValue("dseq")) == nil {
			missing(w)
			return
		}
		w.json(200, map[string]any{})
	})
	c.handle(mux, "GET /akash/market/v1beta5/leases/list", look, func(w *reply, r *http.Request) {
		leases := []map[string]any{}
		for _, m := range c.machines {
			if strings.HasPrefix(m.Name, "akash-") {
				leases = append(leases, c.akashLease(m))
			}
		}
		w.json(200, map[string]any{"leases": leases, "pagination": map[string]any{"next_key": ""}})
	})
	c.handle(mux, "POST /akash/market/v1beta5/leases/close", remove, func(w *reply, r *http.Request) {
		var body struct {
			ID struct {
				DSeq string `json:"dseq"`
			} `json:"id"`
		}
		if decode(r, &body) != nil {
			w.fail(400, "invalid_request", "invalid close")
			return
		}
		m := c.akashMachine(body.ID.DSeq)
		if m == nil {
			missing(w)
			return
		}
		c.end(m)
		w.json(200, map[string]any{})
	})
	c.handle(mux, "GET /akash/provider/v1beta4/providers/{provider}", look, func(w *reply, r *http.Request) {
		w.json(200, map[string]any{"provider": map[string]any{"owner": r.PathValue("provider"), "host_uri": c.publicURL}})
	})
	c.handle(mux, "GET /lease/{dseq}/{gseq}/{oseq}/status", look, func(w *reply, r *http.Request) {
		m := c.akashMachine(r.PathValue("dseq"))
		if m == nil {
			missing(w)
			return
		}
		if c.now().Before(m.Created.Add(c.akashReady)) {
			w.json(200, map[string]any{"services": map[string]any{}})
			return
		}
		dseq, _ := strconv.ParseUint(r.PathValue("dseq"), 10, 64)
		uri := fmt.Sprintf("%s:%d", akashHost(dseq), akashPort(dseq))
		w.json(200, map[string]any{"services": map[string]any{"vrooli": map[string]any{"uris": []string{uri}}}})
	})
}

// akashSoldOut makes the market answer a deployment with no bids.
func (c *Cloud) SellOutAkash(soldOut bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.akashSoldOut = soldOut
}
