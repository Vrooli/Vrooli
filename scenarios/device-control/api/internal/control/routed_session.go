package control

import (
	"context"
	"log"
	"time"
)

// sessionForRoutedOperation admits either a lease this node already holds or
// a dispatch lease Bridge confirms is currently held by its control plane. The
// latter is verified with Bridge and then replaced with a bounded node-local
// session, so the node never trusts a presented token on its own (D-034).
//
// It returns the original local-session admission error when the token is not
// confirmed by Bridge, and a release function only for the node-local session
// it minted.
func (s *Service) sessionForRoutedOperation(ctx context.Context, deviceID, actor, leaseToken string, ttl time.Duration) (session Session, release func(), routed bool, err error) {
	session, err = s.sessionToken(ctx, deviceID, leaseToken, false)
	if err == nil {
		return session, func() {}, false, nil
	}
	if !s.routedLeaseHeld(ctx, deviceID, leaseToken) {
		return Session{}, nil, false, err
	}
	bridged, acquireErr := s.acquireSession(ctx, deviceID, actor, ttl, false)
	if acquireErr != nil {
		return Session{}, nil, false, acquireErr
	}
	release = func() {
		if _, releaseErr := s.ReleaseContext(context.Background(), bridged.ID); releaseErr != nil {
			log.Printf("release routed session %s: %v", bridged.ID, releaseErr)
		}
	}
	return bridged, release, true, nil
}

// sessionForRoutedObservation admits a read-only observation lease the same
// way, minting an observation-only node-local session so a live viewer never
// occupies the exclusive input lane. A local observation or input lease is
// accepted as-is; a dispatched lease is confirmed with Bridge (D-034).
func (s *Service) sessionForRoutedObservation(ctx context.Context, deviceID, actor, leaseToken string, ttl time.Duration) (session Session, release func(), routed bool, err error) {
	session, err = s.sessionToken(ctx, deviceID, leaseToken, true)
	if err == nil {
		return session, func() {}, false, nil
	}
	if !s.routedLeaseHeld(ctx, deviceID, leaseToken) {
		return Session{}, nil, false, err
	}
	bridged, acquireErr := s.acquireSession(ctx, deviceID, actor, ttl, true)
	if acquireErr != nil {
		return Session{}, nil, false, acquireErr
	}
	release = func() {
		if _, releaseErr := s.ReleaseContext(context.Background(), bridged.ID); releaseErr != nil {
			log.Printf("release routed observation session %s: %v", bridged.ID, releaseErr)
		}
	}
	return bridged, release, true, nil
}
