package livechange

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
)

func TestWatchRenewalAtIngress(t *testing.T) {
	for _, c := range []struct {
		name             string
		source           identity.AuthSource
		configured, want time.Duration
	}{
		{"anonymous", "", 0, 8 * time.Second},
		{"local", identity.SourcePersonalLocal, 0, 8 * time.Second},
		{"remote", identity.SourceCloudflareAccess, 0, 2 * time.Second},
		{"account", identity.SourceScenarioAuthenticator, WaitTimeout, 2 * time.Second},
		{"shorter", identity.SourceScenarioAuthenticator, 50 * time.Millisecond, 50 * time.Millisecond},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if c.source != "" {
					ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "owner", Source: c.source, ExpiresAt: time.Now().Add(time.Minute)})
				}
				start := time.Now()
				svc := changeFeedService{timeout: c.configured, read: func(ctx context.Context) (string, error) {
					if deadline, ok := ctx.Deadline(); !ok || deadline.Sub(start) != c.want {
						t.Fatalf("reader deadline in %v, want %v", deadline.Sub(start), c.want)
					}
					return "same", nil
				}}
				res, err := svc.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: "same"}))
				if err != nil || res.Msg.Cursor != "same" || time.Since(start) != c.want {
					t.Fatalf("renewal after %v, want %v, got %v (%v)", time.Since(start), c.want, res, err)
				}
			})
		})
	}
}

func TestWatchNeverReturnsCursorAfterExpiry(t *testing.T) {
	for _, c := range []struct {
		name      string
		source    identity.AuthSource
		lifetime  time.Duration
		late      bool
		interrupt connect.Code
		wantReads int
	}{
		{"expired", identity.SourceCloudflareAccess, -time.Second, false, 0, 0},
		{"local expiry", identity.SourcePersonalLocal, 100 * time.Millisecond, false, 0, 1},
		{"during hold", identity.SourceCloudflareAccess, 500 * time.Millisecond, false, 0, 2},
		{"slow change", identity.SourceCloudflareAccess, 500 * time.Millisecond, true, 0, 2},
		{"caller canceled", identity.SourceCloudflareAccess, -time.Second, false, connect.CodeCanceled, 0},
		{"shorter caller deadline", identity.SourceCloudflareAccess, time.Second, false, connect.CodeDeadlineExceeded, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "private owner", Source: c.source, ExpiresAt: time.Now().Add(c.lifetime)})
				if c.interrupt != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
					defer cancel()
					if c.interrupt == connect.CodeCanceled {
						cancel()
					}
				}
				calls := 0
				svc := changeFeedService{read: func(context.Context) (string, error) {
					calls++
					if calls == 2 && c.late {
						time.Sleep(200 * time.Millisecond) // A driver ignores its canceled context.
						return "private change", nil
					}
					return "same", nil
				}}
				response, err := svc.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: "same"}))
				want := c.interrupt
				if want == 0 {
					want = connect.CodeUnauthenticated
				}
				if response != nil || connect.CodeOf(err) != want || calls != c.wantReads || strings.Contains(err.Error(), "private") {
					t.Fatalf("response %v, error %v, reads %d, want no cursor, %v and %d reads", response, err, calls, want, c.wantReads)
				}
			})
		})
	}
}
