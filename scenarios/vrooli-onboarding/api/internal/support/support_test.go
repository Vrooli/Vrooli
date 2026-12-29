package support

import (
	"context"
	"errors"
	"testing"
	"time"

	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

type fakeAccount struct {
	support  entitlementclient.Support
	amounts  []monetization.SupportAmount
	offline  bool
	signedIn bool
	readErr  error
}

func (f *fakeAccount) Current(context.Context) (entitlementclient.Support, error) {
	return f.support, f.readErr
}

func (f *fakeAccount) Refresh(context.Context) (entitlementclient.Support, error) {
	if f.offline {
		return entitlementclient.Support{}, errors.New("cable out")
	}
	return f.support, nil
}

func (f *fakeAccount) SignedIn(context.Context) bool { return f.signedIn }

func (f *fakeAccount) Amounts(context.Context) ([]monetization.SupportAmount, error) {
	if f.offline {
		return nil, errors.New("cable out")
	}
	return f.amounts, nil
}

func TestBalloonPassesAtMostTwiceAYearAndNeverWhenItShouldNot(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	account := &fakeAccount{amounts: []monetization.SupportAmount{{ID: "five", Label: "$5", PayURL: "https://example.test/pay"}}}
	needs := false
	service := &Service{
		Account:     account,
		NeedsPerson: func(context.Context) (bool, error) { return needs, nil },
		Dir:         func(context.Context) (string, error) { return dir, nil },
		Now:         func() time.Time { return now },
	}
	may := func() bool {
		t.Helper()
		view, err := service.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return view.MayInvite
	}

	if !may() {
		t.Fatal("a free, quiet computer with something to pay for may be asked")
	}
	needs = true
	if may() {
		t.Fatal("asked while something needs the person")
	}
	needs = false
	service.NeedsPerson = func(context.Context) (bool, error) { return false, errors.New("library unreadable") }
	if may() {
		t.Fatal("asked without knowing whether something needs the person")
	}
	service.NeedsPerson = func(context.Context) (bool, error) { return needs, nil }

	if _, err := service.SetInvitation(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(invitationGap - time.Hour)
	if may() {
		t.Fatal("asked again within half a year")
	}
	now = now.Add(2 * time.Hour)
	if !may() {
		t.Fatal("half a year later it may pass again")
	}

	account.support = entitlementclient.Support{Supporter: true, Through: entitlementclient.SupporterBySupport}
	if may() {
		t.Fatal("asked a supporter")
	}
	account.support = entitlementclient.Support{}

	if _, err := service.SetInvitation(ctx, false, true); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(5, 0, 0)
	if _, err := service.SetInvitation(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(5, 0, 0)
	if may() {
		t.Fatal("asked after not again")
	}
}

func TestNothingToPayForAndNoAccountNeverAsk(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	quiet := func(context.Context) (bool, error) { return false, nil }
	folder := func(context.Context) (string, error) { return dir, nil }
	for name, account := range map[string]Account{
		"no real product": &fakeAccount{},
		"cable out":       &fakeAccount{offline: true},
		"no account":      nil,
	} {
		view, err := (&Service{Account: account, NeedsPerson: quiet, Dir: folder, Now: time.Now}).Get(ctx)
		if err != nil || view.MayInvite || view.Support.Supporter || len(view.Amounts) != 0 {
			t.Fatalf("%s: %+v %v", name, view, err)
		}
	}
	offline := &Service{Account: &fakeAccount{offline: true}, NeedsPerson: quiet, Dir: folder, Now: time.Now}
	if _, err := offline.Refresh(ctx); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("refresh offline = %v", err)
	}
}

func TestDoNotAskPeopleToPayWhenTheRecordIsUncertain(t *testing.T) {
	dir := t.TempDir()
	account := &fakeAccount{amounts: []monetization.SupportAmount{{ID: "price"}}}
	s := &Service{Account: account, Now: time.Now, NeedsPerson: func(context.Context) (bool, error) { return false, nil }, Dir: func(context.Context) (string, error) { return dir, nil }}
	assert := func(wantSupport, wantOffers bool) {
		t.Helper()
		got, err := s.Get(t.Context())
		if err != nil || got.Support.Supporter != wantSupport || got.MayInvite != wantOffers || (len(got.Amounts) > 0) != wantOffers {
			t.Fatalf("support %t, offers %t: %+v, %v", wantSupport, wantOffers, got, err)
		}
	}
	assert(false, true) // Cache the real offers before the problem appears.
	account.signedIn = true
	assert(false, false)
	account.support = entitlementclient.Support{CheckedAt: time.Now()}
	assert(false, true)
	account.support.Supporter = true
	account.support.Through = "support"
	assert(true, false)
	account.readErr = entitlementclient.ErrLeaseMalformed
	assert(false, false)
	account.readErr = entitlementclient.ErrSupportStale
	assert(false, false)
	account.readErr = nil
	account.support = entitlementclient.Support{CheckedAt: time.Now()}
	assert(false, true)
}

func TestMissingInvitationPreferencesSuppressTheBalloonOnly(t *testing.T) {
	account := &fakeAccount{amounts: []monetization.SupportAmount{{ID: "price"}}}
	s := &Service{Account: account, Now: time.Now, NeedsPerson: func(context.Context) (bool, error) { return false, nil }, Dir: func(context.Context) (string, error) { return "", errors.New("unavailable") }}
	got, err := s.Get(t.Context())
	if err != nil || got.MayInvite || len(got.Amounts) != 1 {
		t.Fatalf("preference unavailable: %+v, %v", got, err)
	}
	if _, err := s.SetInvitation(t.Context(), false, true); err == nil {
		t.Fatal("opt-out incorrectly reported as saved")
	}
}
