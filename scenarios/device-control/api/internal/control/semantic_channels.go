package control

import (
	"context"
	"errors"
)

type semanticChannelCloser interface {
	CloseSemanticChannel(context.Context) error
}

// CloseSemanticChannels releases host-side ADB forwards held by optional
// persistent observers. It leaves device-side services and their user consent
// state untouched.
func (s *Service) CloseSemanticChannels(ctx context.Context) error {
	adapters := s.registry.Strategies()
	s.mu.Lock()
	for _, adapter := range s.transportStrategies {
		adapters = append(adapters, adapter)
	}
	s.mu.Unlock()
	var failures []error
	for _, adapter := range adapters {
		closer, ok := adapter.(semanticChannelCloser)
		if !ok {
			continue
		}
		if err := closer.CloseSemanticChannel(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
