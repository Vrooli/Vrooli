package access

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func demo() object { return application("demo", shop, policy("bypass", everyone())) }

func openPart() object {
	return application("open part", shop+"/public", policy("bypass", everyone()))
}

func TestAnExactNameBypassIsSavedAndRemoved(t *testing.T) {
	w := liveWorld(t, wildcard(), demo(), openPart())

	first := w.round(t, Order{})
	require.Equal(t, []string{"remove_application waiting " + shop}, did(first))
	require.Empty(t, w.cloudflare.changes(), "one look is not enough")
	require.Empty(t, w.told(t))

	w.clock.Advance(secondLook)
	second := w.round(t, Order{})
	require.Equal(t, []string{"remove_application done " + shop}, did(second))
	require.Equal(t, []string{"DELETE apps/id-demo"}, w.cloudflare.changes())
	require.Equal(t, []string{"all", "open part"}, w.cloudflare.names(), "the public path stays")
	require.Equal(t, Asks, second.Report.Findings[0].State)
	require.True(t, w.tunnel.serves(shop))

	told := w.told(t)
	require.Len(t, told, 1)
	require.Contains(t, told[0].Body, shop)

	require.Empty(t, did(w.round(t, Order{})), "nothing is left to do")
	require.Len(t, w.told(t), 1)
}

func TestWhatIsOpenedByAPathOfItsOwnIsRepaired(t *testing.T) {
	w := liveWorld(t, wildcard(), application("api", shop+"/api", policy("bypass", everyone())))
	w.edge.answers[shop+"/api"] = w.app.pageAt("/api")
	w.round(t, Order{})
	w.clock.Advance(secondLook)
	plan := w.round(t, Order{DryRun: true})
	require.Equal(t, []string{"remove_application planned " + shop}, did(plan))
	delete(w.edge.answers, shop+"/api")
	require.Empty(t, w.cloudflare.changes(), "a plan changes nothing")
}

func TestALostWildcardComesBackAndNothingIsSwitchedOff(t *testing.T) {
	for name, now := range map[string][]object{
		"deleted": {},
		"opened":  {application("all", "*.example.com", policy("bypass", everyone()))},
	} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, wildcard())
			w.publish("one.example.com", "two.example.com")
			w.round(t, Order{})
			w.cloudflare.set(now...)
			done := w.twice(t)
			require.Equal(t, []string{"put_back_wildcard done"}, did(done))
			require.Empty(t, w.closed(t))
			require.Empty(t, w.tunnel.calls)
			require.Equal(t, 3, done.Report.Counts().Asks)
			require.Len(t, w.told(t), 1)
		})
	}
}

func TestWhenTheWildcardCantComeBackAllOpenOnesAreClosedWithOneNotice(t *testing.T) {
	w := liveWorld(t, wildcard())
	w.publish("one.example.com", "two.example.com", "three.example.com")
	w.round(t, Order{})
	w.cloudflare.set()
	w.cloudflare.refuses = map[string]int{"POST": 403}
	w.twice(t)
	require.Equal(t, []string{"one.example.com", shop, "three.example.com", "two.example.com"}, w.closed(t))
	for _, a := range w.addresses {
		require.False(t, w.tunnel.serves(a.Host))
	}
	told := w.told(t)
	require.Len(t, told, 1)
	require.Equal(t, "critical", told[0].Urgency)
	for _, a := range w.addresses {
		require.Contains(t, told[0].Body, a.Host)
	}
	require.Contains(t, told[0].Body, "comes back")

	// The person mends the wildcard, and all of them come back on their own.
	w.cloudflare.set(wildcard())
	w.clock.Advance(DefaultInterval)
	back := w.round(t, Order{})
	require.Len(t, did(back), 4)
	require.Empty(t, w.closed(t))
	require.Equal(t, 4, back.Report.Counts().Asks)
}

// The newest good state is the person's own.
func TestAWildcardThePersonChangedIsTheNewCopy(t *testing.T) {
	w := liveWorld(t, wildcard())
	w.round(t, Order{})
	theirs := application("all", "*.example.com", policy("allow", []object{{"email": object{"email": "b@example.com"}}}))
	w.cloudflare.set(theirs)
	w.round(t, Order{})
	require.Empty(t, w.cloudflare.changes())
	w.cloudflare.set(wildcard())
	w.round(t, Order{})
	w.cloudflare.set(theirs)
	w.round(t, Order{})

	w.cloudflare.set()
	w.twice(t)
	require.Contains(t, encode(w.cloudflare.apps), "b@example.com")
	require.NotContains(t, encode(w.cloudflare.apps), "a@example.com")
}

func TestARefusedRemovalClosesTheAddressUntilItAsksAgain(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.cloudflare.refuses = map[string]int{"DELETE": 403}
	w.publish("fine.example.com")
	done := w.twice(t)
	require.Equal(t, []string{"remove_application failed " + shop, "close_address done " + shop}, did(done))
	require.True(t, w.tunnel.serves("fine.example.com"))
	require.False(t, w.tunnel.serves(shop))
	require.Len(t, w.told(t), 1)

	require.Empty(t, did(w.round(t, Order{})), "it stays closed while its rule is there")
	require.False(t, w.tunnel.serves(shop))

	w.cloudflare.set(wildcard())
	back := w.round(t, Order{})
	require.Equal(t, []string{"reopen_address done " + shop}, did(back))
	require.True(t, w.tunnel.serves(shop))
	require.Contains(t, back.Steps[0].Detail, "seconds")
}

func TestAClosedAddressIsTakenOffAgainWhenTheTunnelStillServesIt(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.cloudflare.refuses = map[string]int{"DELETE": 403}
	w.tunnel.refuse = errors.New("the tunnel is busy")
	w.round(t, Order{})
	w.clock.Advance(secondLook)
	_, err := w.service().Repair(context.Background(), Order{})
	require.Error(t, err)
	require.Contains(t, w.told(t)[0].Body, "still open")
	require.True(t, w.tunnel.serves(shop))

	w.tunnel.refuse = nil
	w.round(t, Order{})
	require.False(t, w.tunnel.serves(shop))
	require.Equal(t, []string{shop}, w.closed(t))
}

func TestAnAddressSwitchedOffByThePersonDoesNotComeBack(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.cloudflare.refuses = map[string]int{"DELETE": 403}
	w.twice(t)
	w.addresses[0].Enabled, w.addresses[0].Published = false, false
	w.cloudflare.set(wildcard())
	w.clock.Advance(time.Hour)
	w.round(t, Order{})
	require.False(t, w.tunnel.serves(shop))
	w.addresses[0].InManifest = false
	w.round(t, Order{})
	require.Empty(t, w.closed(t), "without a route there is nothing left to bring back")
}

// What follows must never lead to a change, however long it lasts.
func TestNothingIsChangedWithoutProof(t *testing.T) {
	place := []object{{"ip": object{"ip": "203.0.113.7/32"}}}
	overridden := wildcard()
	overridden["destinations"] = []object{{"type": "public", "uri": "*.example.com",
		"overrides": []object{{"behavior": "public", "path_pattern": "/hook"}}}}
	for name, tc := range map[string]struct {
		apps  []object
		plant func(*world)
		tells bool
	}{
		"Cloudflare answers 530 for everything": {[]object{demo()}, func(w *world) {
			w.edge.live = func(string, string) *page { return shows(530, "error code: 1033") }
		}, true},
		"the network is gone":                 {[]object{demo()}, func(w *world) { w.edge.down, w.dns.down = true, true }, true},
		"only the resolver is gone":           {[]object{demo()}, func(w *world) { w.dns.down = true }, true},
		"the local app is down":               {[]object{demo()}, func(w *world) { w.app.down = true }, true},
		"the answer isn't from Cloudflare":    {[]object{demo()}, func(w *world) { w.edge.noRay = true }, true},
		"this computer goes out through WARP": {[]object{demo()}, func(w *world) { w.edge.trace = "warp=on\ngateway=off\n" }, true},
		"and through Gateway":                 {[]object{demo()}, func(w *world) { w.edge.trace = "warp=off\ngateway=on\n" }, true},
		"the policies can't be read": {[]object{wildcard(), {"id": "x", "name": "x", "type": "self_hosted", "domain": shop}}, func(w *world) {
			w.edge.live = func(_, path string) *page { return w.app.pageAt(path) }
		}, true},
		"the account can't be read":     {[]object{demo()}, func(w *world) { w.cloudflare.fail["apps"] = 500 }, true},
		"a bypass for this network":     {[]object{wildcard(), application("home", shop, policy("bypass", place))}, func(*world) {}, true},
		"everyone who signs in gets in": {[]object{wildcard(), application("own", shop, policy("allow", everyone()))}, func(w *world) { w.edge.live = nil }, true},
		"one path opened on the wildcard": {[]object{overridden}, func(w *world) {
			w.edge.answers[shop+"/hook"] = w.app.pageAt("/hook")
		}, true},
		"a sign-in that isn't ours": {[]object{wildcard()}, func(w *world) {
			w.edge.live = func(host, _ string) *page {
				return to("https://theirs.cloudflareaccess.com/cdn-cgi/access/login/" + host)
			}
		}, true},
		"all is well": {[]object{wildcard(), openPart()}, func(*world) {}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, tc.apps...)
			tc.plant(w)
			for range 20 {
				for _, step := range w.round(t, Order{}).Steps {
					require.Equal(t, Waiting, step.Outcome, step.Detail)
				}
				w.clock.Advance(DefaultInterval)
			}
			require.Empty(t, w.cloudflare.changes())
			require.Empty(t, w.tunnel.calls)
			require.Empty(t, w.closed(t))
			if tc.tells {
				require.Len(t, w.told(t), 1, "the person is told, and once")
			} else {
				require.Empty(t, w.told(t))
			}
		})
	}
}

func TestOneFlickerIsForgotten(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.round(t, Order{})
	w.cloudflare.set(wildcard())
	w.clock.Advance(secondLook)
	require.Empty(t, did(w.round(t, Order{})))
	w.cloudflare.set(wildcard(), demo())
	w.clock.Advance(secondLook)
	require.Equal(t, []string{"remove_application waiting " + shop}, did(w.round(t, Order{})), "it counts from the start again")
	require.Empty(t, w.cloudflare.changes())
}

func TestNotKnownInBetweenDoesNotForgetWhatWasSeen(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.round(t, Order{})
	w.edge.down = true
	w.clock.Advance(secondLook)
	require.Empty(t, did(w.round(t, Order{})))
	w.edge.down = false
	require.Equal(t, []string{"remove_application done " + shop}, did(w.round(t, Order{})))
}

func TestACrashBetweenSavingAndRemovingLeavesOneCopy(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.round(t, Order{})
	account, err := w.service().deps.Setup.Account(context.Background())
	require.NoError(t, err)
	_, err = w.store.Save(context.Background(), SavedRemoved, account.Applications[1], shop, "", w.clock.Now())
	require.NoError(t, err)

	w.one = nil // the program starts again
	w.clock.Advance(secondLook)
	require.Equal(t, []string{"remove_application done " + shop}, did(w.round(t, Order{})))
	h, err := w.service().History(context.Background(), 0)
	require.NoError(t, err)
	kinds := map[SavedKind]int{}
	for _, s := range h.Saved {
		kinds[s.Kind]++
	}
	require.Equal(t, 1, kinds[SavedRemoved])
}

func TestAnApplicationIsLeftAloneWhenItIsNotOnlyOurs(t *testing.T) {
	shared := demo()
	shared["destinations"] = []object{{"type": "public", "uri": shop}, {"type": "public", "uri": "somebody.example.com"}}
	w := liveWorld(t, wildcard(), shared)
	done := w.twice(t)
	require.Empty(t, w.cloudflare.changes())
	require.Equal(t, []string{"close_address done " + shop}, did(done))
}

func TestANameThatIsNotInTheManifestIsOnlyTold(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.addresses[0].InManifest = false
	w.twice(t)
	require.Empty(t, w.cloudflare.changes())
	require.Empty(t, w.tunnel.calls)
	require.Len(t, w.told(t), 1)
}

func TestADeclaredNameStaysOpen(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	declared, err := w.service().DeclarePublic(context.Background(), Declaration{Host: "Shop.example.com", Reason: "a public site", DeclaredBy: "me"})
	require.NoError(t, err)
	require.Equal(t, shop, declared.Host)
	w.twice(t)
	require.Empty(t, w.cloudflare.changes())
	require.Empty(t, w.told(t))

	_, err = w.service().DeclarePublic(context.Background(), Declaration{Host: shop})
	require.NoError(t, err)
	require.Equal(t, []string{"remove_application done " + shop}, did(w.twice(t)))

	_, err = w.service().DeclarePublic(context.Background(), Declaration{Host: "unknown.example.com", Reason: "why not"})
	require.ErrorAs(t, err, &ErrUnknownAddress{})
}

func (w *world) switchedOff() *world {
	w.addresses[0].Published, w.addresses[0].Enabled, w.addresses[0].OnTunnel = false, false, false
	w.tunnel.on[shop] = false
	return w
}

// This is how the first real finding looks: a bypass on a route that a person
// switched off, and a wildcard whose group can't be read.
func TestAnAgentRemovesACertainBypassByNameWithoutServingIt(t *testing.T) {
	w := liveWorld(t, familyOnly(), demo()).switchedOff()
	w.cloudflare.fail["groups"] = 403
	const agent = "an agent (run 1)"

	require.Empty(t, did(w.twice(t)), "nothing by itself")
	_, err := w.service().Repair(context.Background(), Order{Host: shop})
	require.ErrorAs(t, err, &ErrNotVerified{})
	require.Equal(t, []string{"remove_application planned " + shop}, did(w.round(t, Order{Host: shop, DryRun: true})))
	require.Empty(t, w.cloudflare.changes())

	done := w.round(t, Order{Host: shop, By: agent})
	require.Equal(t, []string{"remove_application done " + shop}, did(done))
	require.Equal(t, []string{"all"}, w.cloudflare.names())
	require.Equal(t, Asks, done.Report.Findings[0].State)
	require.Empty(t, w.tunnel.calls, "it was never switched on to prove anything")

	history, err := w.service().History(context.Background(), 0)
	require.NoError(t, err)
	require.Contains(t, history.Events[0].Text, agent)
	require.Equal(t, "demo", history.Saved[0].Application.Name)
	told := w.told(t)
	require.Contains(t, told[len(told)-1].Body, "saved and removed")
}

func TestWhatTakesAPersonsWord(t *testing.T) {
	unread := application("own", shop, policy("bypass", family()))
	for name, rule := range map[string]object{
		"a bypass for one network":       application("own", shop, policy("bypass", []object{{"ip": object{"ip": "203.0.113.7/32"}}})),
		"everyone who signs in":          application("own", shop, policy("allow", everyone())),
		"a bypass for a group unread":    unread,
		"a path for one country":         application("own", shop+"/api", policy("bypass", []object{{"geo": object{"country_code": "XX"}}})),
		"a path for everyone signing in": application("own", shop+"/api", policy("allow", everyone())),
	} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, familyOnly(), rule).switchedOff()
			w.cloudflare.fail["groups"] = 403
			for _, order := range []Order{{Host: shop, By: "an agent"}, {Host: shop}, {Host: shop, DryRun: true}} {
				_, err := w.service().Repair(context.Background(), order)
				require.ErrorAs(t, err, &ErrNeedsPerson{})
			}
			require.Empty(t, did(w.twice(t)))
			require.Empty(t, w.cloudflare.changes())
			require.Equal(t, []string{"remove_application done " + shop}, did(w.round(t, Order{Host: shop, By: "a person", ByPerson: true})))
			require.Equal(t, []string{"all"}, w.cloudflare.names())
		})
	}
	_, err := liveWorld(t, wildcard()).service().Repair(context.Background(), Order{Host: "unknown.example.com"})
	require.ErrorAs(t, err, &ErrUnknownAddress{})
}

// Two rules for one name: what is certain goes, and what a person has to judge
// stays, whoever finds it.
func TestOnlyTheCertainRuleGoesWithoutAPerson(t *testing.T) {
	signedIn := application("signed in", shop, policy("allow", everyone()))
	for name, order := range map[string]Order{"by itself": {}, "ordered by an agent": {Host: shop, By: "an agent"}} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, wildcard(), signedIn, application("api", shop+"/api", policy("bypass", everyone()))).letIn("/api")
			w.round(t, order)
			w.clock.Advance(secondLook)
			w.round(t, Order{})
			require.Equal(t, []string{"all", "signed in"}, w.cloudflare.names())
			require.True(t, w.tunnel.serves(shop))
		})
	}
}

func TestAnOrderNeverTouchesWhatIsPublicOnPurpose(t *testing.T) {
	order := Order{Host: shop, By: "a person", ByPerson: true}
	w := liveWorld(t, wildcard(), application("ours", shop+"/public", policy("bypass", everyone())))
	require.Empty(t, did(w.round(t, order)))
	require.Empty(t, w.cloudflare.changes())

	both := demo()
	both["self_hosted_domains"] = []string{shop, "second.example.com"}
	w = liveWorld(t, wildcard(), both)
	w.publish(shop, "second.example.com")
	_, err := w.service().DeclarePublic(context.Background(), Declaration{Host: "second.example.com", Reason: "a public site"})
	require.NoError(t, err)
	w.round(t, order)
	require.Empty(t, w.cloudflare.changes(), "it also opens a name that a person declared public")
}

func TestAnOrderThatFailsClosesNothingBeforeASecondLook(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.cloudflare.refuses = map[string]int{"DELETE": 403}
	require.Equal(t, []string{"remove_application failed " + shop}, did(w.round(t, Order{Host: shop, By: "an agent"})))
	require.True(t, w.tunnel.serves(shop))
	w.twice(t)
	require.False(t, w.tunnel.serves(shop))
}

func TestTheAccountsRemarkIsNotedOnceAndNoNotice(t *testing.T) {
	w := liveWorld(t, familyOnly())
	w.cloudflare.fail["groups"] = 403
	for range 3 {
		w.round(t, Order{})
	}
	history, err := w.service().History(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, history.Events, 1)
	require.Contains(t, history.Events[0].Text, "may not read groups")
	require.Empty(t, w.told(t))
	require.NoError(t, w.service().Healthy(context.Background()))
	require.Equal(t, SavedWildcard, history.Saved[0].Kind, "the wildcard is saved all the same")

	w.cloudflare.set(demo())
	w.twice(t)
	require.Equal(t, []string{"all"}, w.cloudflare.names(), "and comes back")
}

func TestRestorePutsBackWhatWasSavedUnlessItOpensAnAddress(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.twice(t)
	h, err := w.service().History(context.Background(), 0)
	require.NoError(t, err)
	var id string
	for _, s := range h.Saved {
		if s.Kind == SavedRemoved {
			id = s.ID
		}
	}
	before := len(w.cloudflare.changes())
	_, _, err = w.service().Restore(context.Background(), id)
	require.ErrorAs(t, err, &ErrRefused{})
	require.Len(t, w.cloudflare.changes(), before)

	_, err = w.service().DeclarePublic(context.Background(), Declaration{Host: shop, Reason: "a public site"})
	require.NoError(t, err)
	saved, found, err := w.service().Restore(context.Background(), id)
	require.NoError(t, err)
	require.False(t, saved.RestoredAt.IsZero())
	require.Equal(t, shop, found.Address.Host)
	require.Contains(t, w.cloudflare.names(), "demo")

	_, _, err = w.service().Restore(context.Background(), "nothing")
	require.ErrorAs(t, err, &ErrNotSaved{})
}

func TestANewNameIsRefusedUnlessItAsks(t *testing.T) {
	const fresh = "fresh.example.com"
	refused := func(w *world) map[string]string {
		w.addresses = append(w.addresses, Address{Host: fresh, Target: "http://localhost:4000", HealthPath: "/health", Enabled: true, InManifest: true})
		out, err := w.service().Refuse(context.Background(), []string{fresh}, true)
		require.NoError(t, err)
		return out
	}
	require.Empty(t, refused(liveWorld(t, wildcard())), "Access asks before the tunnel serves anything")
	require.Contains(t, refused(liveWorld(t)), fresh, "no wildcard")
	require.Contains(t, refused(liveWorld(t, wildcard(), application("f", fresh, policy("bypass", everyone())))), fresh)

	gone := liveWorld(t, wildcard())
	gone.edge.down = true
	require.Contains(t, refused(gone), fresh, "without proof it isn't published")

	declared := liveWorld(t)
	require.NoError(t, declared.store.setDeclaration(context.Background(), Declaration{Host: fresh, Reason: "r", DeclaredAt: declared.clock.Now()}))
	require.Empty(t, refused(declared))
	private, err := declared.service().Refuse(context.Background(), []string{fresh}, false)
	require.NoError(t, err)
	require.Contains(t, private, fresh)
}

type hub struct {
	down bool
	got  []Notice
}

func (h *hub) Send(_ context.Context, n Notice) error {
	if h.down {
		return errors.New("not reachable")
	}
	h.got = append(h.got, n)
	return nil
}

func TestTheWatcherLooksAgainSoonAndLosesNoNotice(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	to := &hub{down: true}
	watcher := NewWatcher(WatcherConfig{Service: w.service(), Notifier: to})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var waits []time.Duration
	watcher.after = func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		w.clock.Advance(d)
		to.down = len(waits) < 3
		if len(waits) == 4 {
			cancel()
		}
		now := make(chan time.Time, 1)
		now <- w.clock.Now()
		return now
	}
	watcher.Run(ctx)
	require.Less(t, waits[0], 2*secondLook)
	require.Equal(t, DefaultInterval, waits[1])
	require.Equal(t, []string{"all"}, w.cloudflare.names(), "it repairs by itself")
	require.Len(t, to.got, 1, "kept until it was accepted, and sent once")
	require.Empty(t, w.told(t))
}

func TestHealthSaysWhatIsWrong(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	ctx := context.Background()
	require.ErrorContains(t, w.service().Healthy(ctx), "haven't been checked")
	w.round(t, Order{})
	require.ErrorContains(t, w.service().Healthy(ctx), "1 address is open")
	w.clock.Advance(secondLook)
	w.round(t, Order{})
	require.NoError(t, w.service().Healthy(ctx))
	w.clock.Advance(time.Hour)
	require.ErrorContains(t, w.service().Healthy(ctx), "last checked")
}

func TestARoundOfFortyStaysOneNotice(t *testing.T) {
	w := liveWorld(t)
	for i := range 40 {
		w.publish(fmt.Sprintf("n%d.example.com", i))
	}
	w.twice(t)
	require.Len(t, w.closed(t), 41)
	require.Len(t, w.told(t), 1)
}

func TestAnAddressThatOpensOnceItIsServedGoesOffAgainAndIsTriedLess(t *testing.T) {
	w := liveWorld(t, wildcard())
	w.tunnel.on[shop] = false
	require.NoError(t, w.store.setClosure(context.Background(), Closure{Host: shop, Reason: "It was open.", ClosedAt: w.clock.Now()}))
	w.edge.live = func(_, path string) *page {
		if w.tunnel.serves(shop) {
			return w.app.pageAt(path)
		}
		return nil
	}
	require.Equal(t, []string{"reopen_address failed " + shop}, did(w.round(t, Order{})))
	require.Equal(t, []string{shop + " true", shop + " false"}, w.tunnel.calls)
	require.Equal(t, []string{shop}, w.closed(t))

	require.Empty(t, did(w.round(t, Order{})), "not again at once")
	w.clock.Advance(DefaultInterval)
	require.NotEmpty(t, did(w.round(t, Order{})))
	w.clock.Advance(DefaultInterval)
	require.Empty(t, did(w.round(t, Order{})), "and later each time")
	require.False(t, w.tunnel.serves(shop))
	require.Len(t, w.told(t), 1)
}

func TestARuleIsKeptWhenOnlyTheLostWildcardWouldReplaceIt(t *testing.T) {
	w := liveWorld(t, wildcard())
	w.round(t, Order{})
	w.cloudflare.set(demo())
	w.cloudflare.refuses = map[string]int{"POST": 403}
	w.twice(t)
	require.Equal(t, []string{"demo"}, w.cloudflare.names())
	require.Equal(t, []string{shop}, w.closed(t))
}

func TestAClosedAddressStaysOffWhileNobodyCanLook(t *testing.T) {
	w := liveWorld(t, wildcard())
	w.tunnel.on[shop] = false
	require.NoError(t, w.store.setClosure(context.Background(), Closure{Host: shop, Reason: "It was open.", ClosedAt: w.clock.Now()}))
	w.edge.live = func(string, string) *page { return shows(530, "error code: 1033") }
	w.round(t, Order{})
	require.Empty(t, w.tunnel.calls, "not even for a moment")
}

func TestARuleSomebodyChangedJustNowIsLeftAlone(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	w.cloudflare.single["id-demo"] = application("demo", shop, policy("allow", person()))
	done := w.twice(t)
	require.Equal(t, "remove_application failed "+shop, did(done)[0])
	require.Contains(t, w.cloudflare.names(), "demo")
}

func TestWhatCannotBeSavedIsNotRemoved(t *testing.T) {
	w := liveWorld(t, wildcard(), demo())
	_, err := w.store.db.ExecContext(context.Background(), `CREATE TRIGGER full BEFORE INSERT ON access_saved_applications
		WHEN NEW.kind = 'removed' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	require.NoError(t, err)
	require.Equal(t, []string{"remove_application failed " + shop}, did(w.round(t, Order{Host: shop, By: "an agent"})))
	require.Empty(t, w.cloudflare.changes())
}

// What makes a stranger's view wrong must never close an address, however long
// it lasts. Here the setup is open to everyone, so only the view stands
// between a mistake and a closure, and the app says exactly what Cloudflare
// says.
func TestAWrongViewFromOutsideClosesNothing(t *testing.T) {
	const generic = "<title>Just a moment...</title> please wait while we are checking your browser"
	same := func(answer *page) func(*world) {
		return func(w *world) {
			w.app.always = &page{status: answer.status, body: answer.body}
			w.edge.live = func(string, string) *page { return answer }
		}
	}
	for name, plant := range map[string]func(*world){
		"the resolver names an address at home": func(w *world) { w.dns.address = "192.168.1.5" },
		"the resolver names our own network":    func(w *world) { w.dns.address = "192.0.2.9" },
		"a proxy at home answers for the name":  func(w *world) { w.edge.noRay = true },
		"a challenge":                           same(&page{status: 403, body: generic, own: true, challenge: true}),
		"a challenge that looks passed on":      same(&page{status: 403, body: generic, challenge: true}),
		"a waiting page with status 200":        same(cloudflares(200, generic)),
		"a block":                               same(cloudflares(403, generic)),
		"Cloudflare's own 404":                  same(cloudflares(404, generic)),
		"Cloudflare's 502":                      same(cloudflares(502, "Bad gateway")),
		"the tunnel's 502, passed on":           same(shows(502, "Bad gateway")),
		"a 503 of the app itself":               same(shows(503, "Service unavailable for now")),
		"an empty 404 from the tunnel":          same(shows(404, "")),
	} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, demo())
			plant(w)
			for range 20 {
				require.Empty(t, w.round(t, Order{}).Steps)
				w.clock.Advance(DefaultInterval)
			}
			require.Empty(t, w.cloudflare.changes())
			require.Empty(t, w.tunnel.calls)
			require.Empty(t, w.closed(t))
			require.Len(t, w.told(t), 1, "the open setup is told, once")
		})
	}
}

// While Notification Hub can't be reached, things go on. What is sent in the
// end is one message about how they are then.
func TestADelayedNoticeSaysHowThingsAreNow(t *testing.T) {
	shut := func(w *world) { w.edge.live = func(string, string) *page { return shows(530, "error code: 1033") } }
	for name, tc := range map[string]struct {
		meanwhile func(t *testing.T, w *world, rounds func(int))
		title     string
		says, not []string
	}{
		"it couldn't be checked for a while, and all is well again": {func(_ *testing.T, w *world, rounds func(int)) {
			live := w.edge.live
			shut(w)
			rounds(20)
			w.edge.live = live
		}, "", nil, nil},
		"a rule was removed, and then it couldn't be checked for a while": {func(_ *testing.T, w *world, rounds func(int)) {
			w.cloudflare.set(wildcard(), demo())
			rounds(3)
			live := w.edge.live
			shut(w)
			rounds(20)
			w.edge.live = live
		}, "The sign-in of your addresses was repaired", []string{"\"demo\" was saved and removed"}, []string{"checked"}},
		"it still can't be checked": {func(_ *testing.T, w *world, rounds func(int)) {
			shut(w)
			rounds(40)
		}, "It can't be checked whether 1 address asks for the sign-in", nil, nil},
		"it was closed and is back": {func(_ *testing.T, w *world, rounds func(int)) {
			w.cloudflare.set(demo())
			w.cloudflare.refuses = map[string]int{"POST": 403, "DELETE": 403}
			rounds(4)
			w.cloudflare.refuses = nil
			w.cloudflare.set(wildcard())
			rounds(4)
		}, "The sign-in of your addresses was repaired", []string{"Back on the tunnel"}, []string{"Taken off", "couldn't"}},
		"it is still closed": {func(_ *testing.T, w *world, rounds func(int)) {
			w.cloudflare.set(demo())
			w.cloudflare.refuses = map[string]int{"POST": 403, "DELETE": 403}
			rounds(20)
		}, "1 address is closed because anyone could get in", []string{"Closed.", comesBack}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := liveWorld(t, wildcard())
			to := &hub{down: true}
			watcher := NewWatcher(WatcherConfig{Service: w.service(), Notifier: to})
			rounds := func(n int) {
				for range n {
					watcher.once(context.Background())
					w.clock.Advance(DefaultInterval)
					require.LessOrEqual(t, len(w.told(t)), 2)
				}
			}
			rounds(1)
			tc.meanwhile(t, w, rounds)
			rounds(1)
			to.down = false
			rounds(3)
			require.Empty(t, w.told(t))
			if tc.title == "" {
				require.Empty(t, to.got)
				return
			}
			require.Len(t, to.got, 1)
			require.Equal(t, tc.title, to.got[0].Title)
			for _, words := range tc.says {
				require.Contains(t, to.got[0].Body, words)
			}
			for _, words := range tc.not {
				require.NotContains(t, to.got[0].Body, words)
			}
		})
	}
}

// The Hub refuses a repeated notice only while its words stay the same, so one
// that waits unchanged keeps its identity.
func TestAWaitingNoticeKeepsItsIdentityWhileNothingChanges(t *testing.T) {
	w := liveWorld(t, wildcard(), application("home", shop, policy("bypass", []object{{"ip": object{"ip": "203.0.113.7/32"}}})))
	watcher := NewWatcher(WatcherConfig{Service: w.service(), Notifier: &hub{down: true}})
	var ids []string
	for range 4 {
		watcher.once(context.Background())
		w.clock.Advance(DefaultInterval)
		require.Len(t, w.told(t), 1)
		ids = append(ids, w.told(t)[0].ID)
	}
	require.Equal(t, ids[1], ids[3])
}

func TestUnknownNoticeRequiresAContinuousGapAndResetsAfterRecovery(t *testing.T) {
	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	r := &repair{order: Order{DryRun: true}, watch: map[string]watched{}}
	var n noticeSummary
	check := func(at time.Duration, state State) {
		r.now = start.Add(at)
		f := Finding{Address: Address{Host: shop, Published: true}, State: state, Detail: "no response"}
		require.NoError(t, r.recordFinding(context.Background(), f, &n))
	}
	check(0, NotKnown)
	check(unknownLasts-time.Second, NotKnown)
	require.Empty(t, n.lines)
	check(unknownLasts, NotKnown)
	check(2*unknownLasts, NotKnown)
	require.Equal(t, 1, n.unchecked)
	check(3*unknownLasts, Asks)
	check(4*unknownLasts, NotKnown)
	require.Equal(t, 1, n.unchecked)
	check(5*unknownLasts, NotKnown)
	require.Equal(t, 2, n.unchecked)
}

func TestDelayedNoticeKeepsCurrentClosureAndMostRecentRepairPerHost(t *testing.T) {
	since := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	var n noticeSummary
	closed := Finding{Address: Address{Host: shop}, Closed: &Closure{Reason: "review", ComesBack: "check"}}
	require.True(t, n.currentIssue(closed, watched{}))
	completed := func(host, detail string) Event {
		return Event{At: since, Host: host, Step: &Step{Outcome: Done, Detail: detail}}
	}
	n.completed([]Event{completed(shop, "old repair"), completed("notes", "latest"), completed("notes", "previous")}, since, map[string]bool{shop: true})
	notice := n.notice(since)
	require.Equal(t, "critical", notice.Urgency)
	require.Equal(t, shop+": Closed. review check\n\nnotes: latest", notice.Body)
}
