// Package studioreview reconciles a studio's pending owner reviews with Personal Planner.
package studioreview

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Settings struct {
	Enabled        bool `json:"enabled"`
	Notifications  bool `json:"notifications"`
	Sessions       int  `json:"sessions"`
	MinutesPerItem int  `json:"minutesPerItem"`
	MaxMinutes     int  `json:"maxMinutes"`
}

func Defaults(minutes int) Settings { return Settings{true, true, 1, minutes, 30} }
func (s Settings) Validate() error {
	if s.Sessions < 1 || s.Sessions > 3 || s.MinutesPerItem < 1 || s.MinutesPerItem > 60 || s.MaxMinutes < 10 || s.MaxMinutes > 120 {
		return fmt.Errorf("choose 1–3 sessions, 1–60 minutes per review and a 10–120 minute limit")
	}
	return nil
}

type Status struct {
	Pending   int       `json:"pending"`
	State     string    `json:"state"`
	Minutes   int       `json:"minutes"`
	CheckedAt time.Time `json:"checkedAt"`
	Schedule  string    `json:"schedule"`
	Reminder  string    `json:"reminder"`
}
type Service struct {
	mu     sync.Mutex
	status Status
	wake   chan struct{}
}

func (s *Service) Status() Status { s.mu.Lock(); defer s.mu.Unlock(); return s.status }
func (s *Service) Refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type Load func(context.Context) (Settings, int, error)
type Credential func(address, field string) func(context.Context) (string, error)
