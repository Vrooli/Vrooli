package pretend

import (
	"maps"
	"math"
	"slices"
	"time"
)

// Charge is what one thing has cost at this provider since it was made. It
// comes from the provider's own rules and clock, so a rehearsal can compare it
// with what a person is told.
type Charge struct {
	ID, Kind, Currency string
	Amount             float64
	// Zero while it exists.
	GoneAt time.Time
}

// Charges lists everything that was ever made here, gone or not.
func (c *Cloud) Charges() []Charge {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	out := []Charge{}
	start := monthOf(c.now())
	month := start.AddDate(0, 1, 0).Sub(start).Hours()
	add := func(kind, id string, created, gone time.Time, cost func(time.Duration) float64) {
		to := c.now()
		if !gone.IsZero() && gone.Before(to) {
			to = gone
		}
		out = append(out, Charge{ID: id, Kind: kind, Currency: c.wire.currency, Amount: cost(max(to.Sub(created), 0)), GoneAt: gone})
	}
	for _, id := range slices.Sorted(maps.Keys(c.machines)) {
		m := c.machines[id]
		// A server has a highest price for each calendar month.
		add("server", id, m.Created, m.GoneAt, func(d time.Duration) (sum float64) {
			for from, end := m.Created, m.Created.Add(d); ; {
				next := monthOf(from).AddDate(0, 1, 0)
				if !next.Before(end) {
					return sum + c.wire.cost.server(c, m, end.Sub(from))
				}
				sum += c.wire.cost.server(c, m, next.Sub(from))
				from = next
			}
		})
	}
	for _, id := range slices.Sorted(maps.Keys(c.disks)) {
		disk := c.disks[id]
		add("disk", id, disk.Created, disk.GoneAt, func(d time.Duration) float64 { return c.wire.cost.diskGB * float64(disk.GB) * d.Hours() / month })
	}
	for _, id := range slices.Sorted(maps.Keys(c.ips)) {
		a := c.ips[id]
		add("address", id, a.Created, a.GoneAt, func(d time.Duration) float64 { return c.wire.cost.addressHour * startedHours(d) })
	}
	for _, id := range slices.Sorted(maps.Keys(c.images)) {
		i := c.images[id]
		add("image", id, i.Ready, i.GoneAt, func(d time.Duration) float64 { return c.wire.cost.imageGB * i.GB * d.Hours() / month })
	}
	return out
}

// costs is how one provider charges: a server for a time, a gigabyte kept for a
// month, and an address for each started hour.
type costs struct {
	server                       func(*Cloud, *Machine, time.Duration) float64
	diskGB, imageGB, addressHour float64
}

// priced is a size that may no longer be for sale, which then costs nothing.
func (c *Cloud) priced(name string) *Size {
	if size := c.size(name); size != nil {
		return size
	}
	return &Size{}
}

// Age makes everything here older, as if this had begun that much earlier.
func (c *Cloud) Age(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	older := func(times ...*time.Time) {
		for _, at := range times {
			if !at.IsZero() {
				*at = at.Add(-by)
			}
		}
	}
	for _, m := range c.machines {
		older(&m.Created, &m.GoneAt)
	}
	for _, d := range c.disks {
		older(&d.Created, &d.GoneAt)
	}
	for _, a := range c.ips {
		older(&a.Created, &a.GoneAt)
	}
	for _, i := range c.images {
		older(&i.Created, &i.Ready, &i.GoneAt)
	}
}

func startedHours(d time.Duration) float64 { return max(math.Ceil(d.Hours()), 1) }
