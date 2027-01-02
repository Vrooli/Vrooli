package keeper

import (
	"net/http"
	"sync"
	"time"
)

// ClockTolerance is how far two clocks may differ before one is called wrong.
// Provider dates have whole seconds and a request takes time to answer.
const ClockTolerance = 2 * time.Minute

// slowReply is a round trip too long to tell the time by.
const slowReply = 20 * time.Second

// clocks compares this computer's clock with others. A provider's date wins
// over the sender's, because the sender is one more computer that can be wrong.
type clocks struct {
	mu               sync.Mutex
	now              func() time.Time
	provider, sender *time.Duration
}

func (c *clocks) heardProvider(date, sent, received time.Time) {
	if received.Sub(sent) > slowReply || received.Before(sent) {
		return
	}
	ahead := sent.Add(received.Sub(sent) / 2).Sub(date)
	c.mu.Lock()
	c.provider = &ahead
	c.mu.Unlock()
}

func (c *clocks) heardSender(date time.Time) {
	ahead := c.now().Sub(date)
	c.mu.Lock()
	c.sender = &ahead
	c.mu.Unlock()
}

// ahead is how fast this clock runs against the best other clock.
func (c *clocks) ahead() (by time.Duration, provider, known bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.provider != nil:
		return *c.provider, true, true
	case c.sender != nil:
		return *c.sender, false, true
	}
	return 0, false, false
}

// reached says whether at has passed. While the clocks disagree, early picks
// the later of the two answers, so nothing ends too soon.
func (c *clocks) reached(at time.Time) (maybe, surely bool) {
	local := !c.now().Before(at)
	by, _, known := c.ahead()
	if !known || by.Abs() <= ClockTolerance {
		return local, local
	}
	adjusted := !c.now().Add(-by).Before(at)
	return local || adjusted, local && adjusted
}

// DateReader is a transport that notes the Date of every reply. Give it to the
// HTTP client of the adapter it reads for.
type DateReader struct {
	Base http.RoundTripper

	mu    sync.Mutex
	last  time.Time
	now   func() time.Time
	heard func(date, sent, received time.Time)
}

func (r *DateReader) listen(now func() time.Time, heard func(date, sent, received time.Time)) {
	r.mu.Lock()
	r.now, r.heard = now, heard
	r.mu.Unlock()
}

// forget drops the latest date, so a later read can only see a fresh one.
func (r *DateReader) forget() {
	r.mu.Lock()
	r.last = time.Time{}
	r.mu.Unlock()
}

func (r *DateReader) latest() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func (r *DateReader) RoundTrip(req *http.Request) (*http.Response, error) {
	base := r.Base
	if base == nil {
		base = http.DefaultTransport
	}
	r.mu.Lock()
	now, heard := r.now, r.heard
	r.mu.Unlock()
	if now == nil {
		now = time.Now
	}
	sent := now()
	resp, err := base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	date, parseErr := http.ParseTime(resp.Header.Get("Date"))
	if parseErr != nil {
		return resp, nil
	}
	r.mu.Lock()
	r.last = date
	r.mu.Unlock()
	if heard != nil {
		heard(date, sent, now())
	}
	return resp, nil
}
