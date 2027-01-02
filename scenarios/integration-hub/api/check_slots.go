package main

import (
	"net/http"
	"sync"
)

// Each class of health checks has a separate budget. A slow earlier request
// must not overwrite a newer observation for the same owner and target.
// Never hold the mutex during provider I/O or credential rotation.
type checkSlots struct {
	mu     sync.Mutex
	active map[checkKey]bool
}
type checkKey struct{ owner, target string }

func (s *checkSlots) reserve(w http.ResponseWriter, owner, target string) (release func(), ok bool) {
	key := checkKey{owner, target}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[key] || len(s.active) >= 3 {
		w.Header().Set("Retry-After", "12")
		http.Error(w, "checks busy", http.StatusTooManyRequests)
		return nil, false
	}
	if s.active == nil {
		s.active = make(map[checkKey]bool)
	}
	s.active[key] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.active, key)
	}, true
}
