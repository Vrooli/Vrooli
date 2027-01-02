package settings

import (
	"testing"
	"time"
)

// [REQ:SEO-CONTROLS]
func TestAccessLevelsAndIntegrationDenials(t *testing.T) {
	p := DefaultPolicy()
	if p.Validate() != nil || !p.Allows(Browser) || !p.Allows(Draft) || !p.Allows(Investigate) || p.Allows("spend") {
		t.Fatal("unexpected default limits")
	}
	p.Grant = Investigate
	if !p.Allows(Browser) || p.Allows(Draft) {
		t.Fatal("investigate permitted private edits or denied public reading")
	}
	p.Exposure = "private"
	if p.Allows(Browser) {
		t.Fatal("browser opened a private preview")
	}
	p.Exposure = "public"
	p.Grant = "off"
	if p.Allows(Investigate) || p.Allows(Draft) || p.Allows(Browser) {
		t.Fatal("agent is still enabled")
	}
	for _, peer := range integrations {
		policy := DefaultPolicy()
		if !policy.Allows(peer) {
			t.Fatalf("new project blocked %s", peer)
		}
		policy.Disabled = []string{peer}
		if policy.Allows(peer) {
			t.Fatalf("revoked access to %s still available", peer)
		}
	}
}

func TestInvalidInputs(t *testing.T) {
	a := DefaultAccount()
	if a.Validate() != nil || a.Cap != 0 {
		t.Fatal("new owner must start with zero limit")
	}
	for _, edit := range []func(*Account){
		func(a *Account) { a.Zone = "Mars/Unknown" },
		func(a *Account) { a.Portrait = "../outside" },
		func(a *Account) { a.Name = " " },
		func(a *Account) { a.Cap = 100001 },
		func(a *Account) { a.Warn = 72 },
	} {
		x := a
		edit(&x)
		if x.Validate() == nil {
			t.Errorf("accepted invalid preference %+v", x)
		}
	}
	for _, edit := range []func(*Policy){
		func(p *Policy) { p.Grant = "deploy" },
		func(p *Policy) { p.Exposure = "anything" },
		func(p *Policy) { p.Disabled = []string{Browser, Browser} },
		func(p *Policy) { p.Disabled = []string{"other"} },
		func(p *Policy) { p.Alerts["results"] = "email" },
		func(p *Policy) { p.ReadAt = time.Now().Add(24 * time.Hour) },
		func(p *Policy) { p.QuietEnd = 24 },
	} {
		x := DefaultPolicy()
		edit(&x)
		if x.Validate() == nil {
			t.Errorf("accepted invalid policy %+v", x)
		}
	}
}
