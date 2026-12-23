package session

import "reflect"

// SurfaceState is the leader's declared window composition: where its terminal
// sits inside its viewport, as fractions of that viewport, and which chrome the
// leader currently shows.
//
// This is the domain-side twin of the wire message. The transport maps between
// the two, exactly as it does for the other leader-presentation fields, so the
// session package never depends on the wire contract.
type SurfaceState struct {
	View   string
	TX     float64
	TY     float64
	TW     float64
	TH     float64
	Aspect float64
	Chrome []string
}

func surfacesEqual(a, b *SurfaceState) bool {
	return reflect.DeepEqual(a, b)
}

// SetClientSurface records how this connection's window composes its terminal.
// It is presentational only. Only the lease owner's surface reaches followers,
// but it is stored for every connection so a lease handover carries the current
// surface immediately rather than waiting for the new leader's next event.
func (s *Session) SetClientSurface(client chan []byte, surface *SurfaceState) {
	s.clientsMu.Lock()
	s.emuMu.Lock()
	if info := s.clients[client]; info != nil && !surfacesEqual(info.Surface, surface) {
		info.Surface = surface
		// A follower's own surface is nobody else's business; only the leader's
		// presentation is broadcast.
		if info == s.clients[s.leaseOwner] {
			s.publishAllPresenceLocked()
		}
	}
	s.emuMu.Unlock()
	s.clientsMu.Unlock()
}
