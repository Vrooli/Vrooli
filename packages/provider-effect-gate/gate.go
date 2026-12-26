// Package effectgate provides the shared, closed-by-default provider effect
// policy. Read-only observation stays available in stub mode; mutations need
// an explicit live setting for that provider.
package effectgate

import (
	"fmt"
	"strings"
)

type Mode string

const (
	Stub Mode = "stub"
	Live Mode = "live"
)

type Config struct {
	Default Mode
	Modes   map[string]Mode
}

type Gate struct {
	defaultMode Mode
	modes       map[string]Mode
}

func New(config Config) (*Gate, error) {
	defaultMode := config.Default
	if defaultMode == "" {
		defaultMode = Stub
	}
	if !validMode(defaultMode) {
		return nil, fmt.Errorf("invalid default effect mode %q", defaultMode)
	}
	modes := make(map[string]Mode, len(config.Modes))
	for provider, mode := range config.Modes {
		provider = strings.TrimSpace(provider)
		if provider == "" || !validMode(mode) {
			return nil, fmt.Errorf("invalid effect mode for provider %q: %q", provider, mode)
		}
		modes[provider] = mode
	}
	return &Gate{defaultMode: defaultMode, modes: modes}, nil
}

func (g *Gate) ModeFor(provider string) Mode {
	if g == nil {
		return Stub
	}
	if mode, ok := g.modes[strings.TrimSpace(provider)]; ok {
		return mode
	}
	return g.defaultMode
}

func (g *Gate) AllowsMutation(provider string) bool { return g.ModeFor(provider) == Live }

func (g *Gate) RequireMutation(provider, operation string) error {
	mode := g.ModeFor(provider)
	if mode != Live {
		return fmt.Errorf("provider %q %s refused: effect mode is %q", provider, operation, mode)
	}
	return nil
}

func validMode(mode Mode) bool { return mode == Stub || mode == Live }
