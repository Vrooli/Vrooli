package offers_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	day    = timestamppb.New(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	digest = strings.Repeat("a", 64)
)

func goodList() *listv1.AppList {
	return &listv1.AppList{Sequence: 1, PublishedAt: day,
		Apps: []*listv1.ListedApp{
			{Id: "bird-song", Name: "Bird Song", Publisher: "Vrooli", Price: listv1.AppPrice_APP_PRICE_BUY},
			{Id: "tide-notes", Name: "Tide Notes", Tagline: "Notes.", Publisher: "Vrooli", Price: listv1.AppPrice_APP_PRICE_INCLUDED, IconUrl: "https://example.test/i.png",
				Packages: []*listv1.AppPackage{{Os: "linux", Arch: "amd64", Version: "1.0.0", ReleasedAt: day, DownloadBytes: 10, Sha256: digest, EntryUrl: offers.EntryURL("https://example.test", "tide-notes", digest)}}},
		},
		Withdrawn: []*listv1.WithdrawnApp{{Id: "old-app", WithdrawnAt: day, Reason: "Its maker stopped."}}}
}

func TestValidateRefusesWhatAComputerCouldNotTrustOrShow(t *testing.T) {
	if err := offers.Validate(goodList()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*listv1.AppList){
		"no number":               func(l *listv1.AppList) { l.Sequence = 0 },
		"no time":                 func(l *listv1.AppList) { l.PublishedAt = nil },
		"an app twice":            func(l *listv1.AppList) { l.Apps[0].Id = l.Apps[1].Id },
		"apps out of order":       func(l *listv1.AppList) { l.Apps[0], l.Apps[1] = l.Apps[1], l.Apps[0] },
		"an id that is a path":    func(l *listv1.AppList) { l.Apps[0].Id = "../bird" },
		"offered and withdrawn":   func(l *listv1.AppList) { l.Withdrawn[0].Id = "bird-song" },
		"no price":                func(l *listv1.AppList) { l.Apps[0].Price = 0 },
		"a price nobody knows":    func(l *listv1.AppList) { l.Apps[0].Price = 9 },
		"no publisher":            func(l *listv1.AppList) { l.Apps[0].Publisher = " " },
		"control characters":      func(l *listv1.AppList) { l.Apps[1].Tagline = "a\x1b[2J" },
		"an icon that is code":    func(l *listv1.AppList) { l.Apps[1].IconUrl = "javascript:alert(1)" },
		"an address without lock": func(l *listv1.AppList) { l.Apps[1].Packages[0].EntryUrl = "http://example.test/x" },
		"a system twice": func(l *listv1.AppList) {
			l.Apps[1].Packages = append(l.Apps[1].Packages, l.Apps[1].Packages[0])
		},
		"a system nobody knows": func(l *listv1.AppList) { l.Apps[1].Packages[0].Os = "beos" },
		"a short fingerprint":   func(l *listv1.AppList) { l.Apps[1].Packages[0].Sha256 = "abc" },
		"an oversize package":   func(l *listv1.AppList) { l.Apps[1].Packages[0].DownloadBytes = component.MaxPackageBytes + 1 },
	} {
		list := proto.CloneOf(goodList())
		change(list)
		if err := offers.Validate(list); err == nil {
			t.Errorf("accepted a list with %s", name)
		}
	}
}

func TestVerifyAcceptsOnlyTheseBytesFromThisKey(t *testing.T) {
	key := releasetest.NewKey(t)
	signed := key.List(t, goodList())
	if _, err := offers.Verify(signed, key.PublicPEM); err != nil {
		t.Fatal(err)
	}
	altered := proto.CloneOf(signed)
	altered.List[len(altered.List)-1] ^= 1
	unsigned := proto.CloneOf(signed)
	unsigned.Signature = nil
	for name, bad := range map[string]*listv1.SignedAppList{"altered": altered, "unsigned": unsigned, "empty": {}, "another key": releasetest.NewKey(t).List(t, goodList())} {
		if _, err := offers.Verify(bad, key.PublicPEM); !errors.Is(err, offers.ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A good signature does not make a bad list good.
	bad := goodList()
	bad.Apps[0].Price = 0
	if _, err := offers.Verify(key.List(t, bad), key.PublicPEM); err == nil || errors.Is(err, offers.ErrSignature) {
		t.Errorf("a signed list with a mistake: %v", err)
	}
}

func TestSiteOfAcceptsOnlyTheAddressOfThisRelease(t *testing.T) {
	entry := component.Entry{ID: "tide-notes", SHA256: digest}
	entry.ArtifactURL = offers.FileURL("https://example.test/", entry.ID, digest)
	if site, err := offers.SiteOf(entry); err != nil || site != "https://example.test" {
		t.Fatalf("site %q: %v", site, err)
	}
	for _, address := range []string{"", offers.FileURL("", entry.ID, digest), offers.FileURL("ftp://example.test", entry.ID, digest), offers.FileURL("https://example.test/sub", entry.ID, digest),
		offers.FileURL("https://example.test", "other", digest), offers.EntryURL("https://example.test", entry.ID, digest)} {
		entry.ArtifactURL = address
		if _, err := offers.SiteOf(entry); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
}
