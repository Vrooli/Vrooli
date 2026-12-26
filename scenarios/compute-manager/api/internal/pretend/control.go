package pretend

import (
	"encoding/json"
	"net/http"
	"time"
)

// Control is what a rehearsal in another process asks of the pretend
// providers. Every field is optional.
type Control struct {
	Provider string `json:"provider"`
	// Seconds to move the clock on.
	Advance int64 `json:"advance"`
	// Seconds by which everything here becomes older.
	Age int64 `json:"age"`
	// How long a delete takes from now on.
	DeleteSeconds *int64          `json:"delete_seconds"`
	Fault         *Fault          `json:"fault"`
	ClearFaults   bool            `json:"clear_faults"`
	Keys          map[string]Key  `json:"keys"`
	SoldOut       map[string]bool `json:"sold_out"`
	// What a size costs from now on.
	Price *Price   `json:"price"`
	Plant *Machine `json:"plant"`
	// On in a planted disk or address attaches it to a machine.
	PlantDisk    *Disk    `json:"plant_disk"`
	PlantAddress *Address `json:"plant_address"`
	// A machine whose labels and tags someone removed by hand.
	Unmark string `json:"unmark"`
}

// Price is a size's new price, in decimal text.
type Price struct {
	Size    string `json:"size"`
	Hourly  string `json:"hourly"`
	Monthly string `json:"monthly"`
}

// State is what one pretend provider holds now.
type State struct {
	Now       time.Time
	Machines  []Machine
	Disks     []Disk
	Addresses []Address
	Images    []Image
	Writes    []Request
	// Everything that was ever made here, and what it cost.
	Charges []Charge
}

func (c *Cloud) apply(order Control) {
	c.Advance(time.Duration(order.Advance) * time.Second)
	c.Age(time.Duration(order.Age) * time.Second)
	if order.DeleteSeconds != nil {
		c.DeletesTake(time.Duration(*order.DeleteSeconds) * time.Second)
	}
	if order.ClearFaults {
		c.ClearFaults()
	}
	if order.Fault != nil {
		c.AddFault(*order.Fault)
	}
	for value, key := range order.Keys {
		c.SetKey(value, key)
	}
	c.mu.Lock()
	for at, soldOut := range order.SoldOut {
		c.soldOut[at] = soldOut
	}
	if m := c.machines[order.Unmark]; m != nil {
		m.Labels, m.Tags = nil, nil
	}
	c.mu.Unlock()
	if p := order.Price; p != nil {
		c.SetPrice(p.Size, p.Hourly, p.Monthly)
	}
	if order.Plant != nil {
		c.Plant(*order.Plant)
	}
	if order.PlantDisk != nil {
		c.PlantDisk(*order.PlantDisk)
	}
	if order.PlantAddress != nil {
		c.PlantAddress(*order.PlantAddress)
	}
}

// All serves every pretend provider from one address: /hetzner/v1,
// /digitalocean/v2, /runpod and /shadeform/v1. GET /_pretend/<provider> shows
// its state and POST /_pretend takes a Control.
func All(clouds map[string]*Cloud) http.Handler {
	mux := http.NewServeMux()
	for name, cloud := range clouds {
		mux.Handle("/"+name+"/", http.StripPrefix("/"+name, cloud.Handler()))
	}
	mux.HandleFunc("GET /_pretend/{provider}", func(w http.ResponseWriter, r *http.Request) {
		cloud := clouds[r.PathValue("provider")]
		if cloud == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(State{cloud.Now(), cloud.Machines(), cloud.Disks(), cloud.Addresses(), cloud.Images(), cloud.Writes(), cloud.Charges()})
	})
	mux.HandleFunc("POST /_pretend", func(w http.ResponseWriter, r *http.Request) {
		var order Control
		if decode(r, &order) != nil || clouds[order.Provider] == nil {
			http.Error(w, "name a pretend provider", http.StatusBadRequest)
			return
		}
		clouds[order.Provider].apply(order)
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
