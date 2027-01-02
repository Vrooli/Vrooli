package componentrelease

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const site = "https://apps.example.test"

// throwawaySigner stands in for the release key's owner.
type throwawaySigner struct {
	t   *testing.T
	key releasetest.Key
	// change alters the list before it is signed.
	change func(*listv1.AppList)
}

func (s throwawaySigner) SignComponent(_ context.Context, stage string) error {
	raw, err := os.ReadFile(filepath.Join(stage, "entry.json"))
	if err != nil {
		return err
	}
	var entry component.Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return err
	}
	encoded, err := json.Marshal(s.key.Entry(s.t, entry))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, "entry.signed.json"), encoded, 0o600)
}

func (s throwawaySigner) SignAppList(_ context.Context, stage string) error {
	raw, err := os.ReadFile(filepath.Join(stage, appListFile))
	if err != nil {
		return err
	}
	list, err := offers.Decode(raw)
	if err != nil {
		return err
	}
	if s.change != nil {
		s.change(list)
	}
	encoded, err := protojson.Marshal(s.key.List(s.t, list))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, appListSignedFile), encoded, 0o600)
}

func anchorOf(t *testing.T, key releasetest.Key) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vrooli-release.pub")
	if err := os.WriteFile(path, key.PublicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func stagedApp(t *testing.T) string {
	t.Helper()
	tree, stage := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, ".vrooli", "service.json"), []byte(`{"service":{"name":"tide-notes"},"components":{"api":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entry, err := component.PackApp(tree, filepath.Join(stage, "component.tar.gz"), component.Entry{Version: "1.0.0", Publisher: component.VrooliPublisher,
		OS: "linux", Arch: "amd64", License: "MIT", ReleasedAt: "2026-12-24T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "entry.json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	sayStarted(t, stage, component.StartCheck{SHA256: entry.SHA256, Started: true})
	return stage
}

func sayStarted(t *testing.T, stage string, check component.StartCheck) {
	t.Helper()
	encoded, err := json.Marshal(check)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, component.StartCheckFile), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

// appDigest is the plan that a person says yes to.
func appDigest(t *testing.T, request AppRequest) string {
	t.Helper()
	plan, err := PlanApp(request)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("plan %+v: %v", plan, err)
	}
	return plan.Digest
}

func TestPublishAppGivesItItsAddressAndSignsIt(t *testing.T) {
	key, publisher := releasetest.NewKey(t), &fixturePublisher{}
	stage := stagedApp(t)
	request := AppRequest{StageDir: stage, Site: site, TrustAnchor: anchorOf(t, key), RemoteProfile: "shop"}
	if _, err := PublishApp(t.Context(), throwawaySigner{t: t, key: key}, publisher, request, ""); !errors.Is(err, ErrPlanChanged) || publisher.calls != 0 {
		t.Fatalf("published without a plan: %v", err)
	}
	digest := appDigest(t, request)
	for range 2 { // A second try after a lost connection.
		if _, err := PublishApp(t.Context(), throwawaySigner{t: t, key: key}, publisher, request, digest); err != nil {
			t.Fatal(err)
		}
	}
	entry := publisher.entry.Entry
	if entry.ArtifactURL != offers.FileURL(site, "tide-notes", publisher.digest) {
		t.Fatalf("address is %s", entry.ArtifactURL)
	}
	if err := publisher.entry.Verify(string(key.PublicPEM)); err != nil {
		t.Fatal(err)
	}
	request.Site = "https://elsewhere.example.test"
	if _, err := PublishApp(t.Context(), throwawaySigner{t: t, key: key}, publisher, request, digest); err == nil {
		t.Fatal("a package signed for one site went to another")
	}
	request = AppRequest{StageDir: stagedApp(t), Site: site, TrustAnchor: anchorOf(t, key), RemoteProfile: "shop"}
	before := publisher.calls
	if _, err := PublishApp(t.Context(), throwawaySigner{t: t, key: releasetest.NewKey(t)}, publisher, request, appDigest(t, request)); err == nil || publisher.calls != before {
		t.Fatalf("a package with a signature nobody trusts was uploaded: %v", err)
	}
}

func TestAnAppThatDidNotStartIsNeverPublished(t *testing.T) {
	key, publisher, stage := releasetest.NewKey(t), &fixturePublisher{}, stagedApp(t)
	request := AppRequest{StageDir: stage, Site: site, TrustAnchor: anchorOf(t, key), RemoteProfile: "shop"}
	agreed := appDigest(t, request)
	raw, err := os.ReadFile(filepath.Join(stage, "entry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entry component.Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}
	sayStarted(t, stage, component.StartCheck{SHA256: entry.SHA256, Reason: "it has no database driver"})
	plan, err := PlanApp(request)
	if err != nil || !strings.Contains(plan.Blocked, "it has no database driver") {
		t.Fatalf("plan %+v: %v", plan, err)
	}
	for _, digest := range []string{agreed, plan.Digest} {
		if _, err := PublishApp(t.Context(), throwawaySigner{t: t, key: key}, publisher, request, digest); err == nil || publisher.calls != 0 {
			t.Fatalf("an app that did not start was published: %v", err)
		}
	}
}

type shop struct {
	list      *listv1.AppList
	seen      *listv1.AppList
	leftOut   []*listv1.LeftOutApp
	unchanged bool
	published *listv1.SignedAppList
}

func (s *shop) PrepareAppList(context.Context, string) (*listv1.PrepareAppListResponse, error) {
	encoded, err := proto.Marshal(s.list)
	if err != nil {
		return nil, err
	}
	response := &listv1.PrepareAppListResponse{List: encoded, Changed: !s.unchanged, LeftOut: s.leftOut}
	if s.seen != nil {
		response.Published, err = proto.Marshal(s.seen)
	}
	return response, err
}

func (s *shop) PublishAppList(_ context.Context, _ string, signed *listv1.SignedAppList) (*listv1.PublishAppListResponse, error) {
	s.published = signed
	return &listv1.PublishAppListResponse{Sequence: s.list.GetSequence(), Apps: int32(len(s.list.GetApps()))}, nil
}

func listDigest(t *testing.T, publisher ListPublisher) string {
	t.Helper()
	plan, err := PlanList(t.Context(), publisher, "shop")
	if err != nil {
		t.Fatal(err)
	}
	return plan.Digest
}

func listOf(sequence uint64, apps ...string) *listv1.AppList {
	list := &listv1.AppList{Sequence: sequence, PublishedAt: timestamppb.New(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))}
	for _, id := range apps {
		list.Apps = append(list.Apps, &listv1.ListedApp{Id: id, Name: id, Publisher: component.VrooliPublisher, Price: listv1.AppPrice_APP_PRICE_INCLUDED})
	}
	return list
}

func TestPublishListPublishesExactlyWhatTheWebsitePrepared(t *testing.T) {
	key := releasetest.NewKey(t)
	anchor, list := anchorOf(t, key), listOf(3, "tide-notes")

	good := &shop{list: list}
	digest := listDigest(t, good)
	// The website says a new time with every answer, and that is no change.
	list.PublishedAt = timestamppb.New(list.PublishedAt.AsTime().Add(time.Hour))
	result, err := PublishList(t.Context(), throwawaySigner{t: t, key: key}, good, anchor, "shop", digest)
	if err != nil || result.Sequence != 3 {
		t.Fatalf("result %+v: %v", result, err)
	}
	if got, err := offers.Verify(good.published, key.PublicPEM); err != nil || !proto.Equal(got, list) {
		t.Fatalf("a computer refuses the published list: %v", err)
	}

	same := &shop{list: list, unchanged: true}
	if _, err := PublishList(t.Context(), throwawaySigner{t: t, key: key}, same, anchor, "shop", listDigest(t, same)); err == nil || same.published != nil {
		t.Fatalf("a list that says nothing new was published: %v", err)
	}
	other := &shop{list: listOf(3, "bird-song", "tide-notes")}
	if _, err := PublishList(t.Context(), throwawaySigner{t: t, key: key}, other, anchor, "shop", digest); !errors.Is(err, ErrPlanChanged) || other.published != nil {
		t.Fatalf("another list than the agreed one was published: %v", err)
	}

	for name, signer := range map[string]throwawaySigner{
		"another key": {t: t, key: releasetest.NewKey(t)},
		"another price": {t: t, key: key, change: func(l *listv1.AppList) {
			l.Apps[0].Price = listv1.AppPrice_APP_PRICE_BUY
		}},
	} {
		refused := &shop{list: list}
		if _, err := PublishList(t.Context(), signer, refused, anchor, "shop", listDigest(t, refused)); err == nil || refused.published != nil {
			t.Errorf("%s: a wrong list was published: %v", name, err)
		}
	}
	if _, err := PublishList(t.Context(), throwawaySigner{t: t, key: key}, brokenShop{}, anchor, "shop", digest); err == nil {
		t.Error("a website that does not answer is a success")
	}
}

func TestTheListPlanSaysWhatPeopleWillNotice(t *testing.T) {
	next := listOf(4, "bird-song", "tide-notes", "whale-map")
	next.Apps[1].Tagline = "Now with moons"
	next.Withdrawn = []*listv1.WithdrawnApp{{Id: "old-log", Reason: "Its maker stopped.", WithdrawnAt: next.PublishedAt}}
	plan, err := PlanList(t.Context(), &shop{list: next, seen: listOf(3, "lost-app", "old-log", "tide-notes", "whale-map"),
		leftOut: []*listv1.LeftOutApp{{Id: "paid-app", Reason: "nobody has said what it costs"}}}, "shop")
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(plan.Sentences, "\n")
	for _, want := range []string{"bird-song is new", "tide-notes changes", "old-log is no longer offered: Its maker stopped.", "lost-app is no longer on the list", "paid-app is not on it: nobody has said what it costs", "People see 3 apps"} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan does not say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "whale-map") {
		t.Errorf("an app that stays the same is mentioned:\n%s", said)
	}
}

type brokenShop struct{ shop }

func (brokenShop) PrepareAppList(context.Context, string) (*listv1.PrepareAppListResponse, error) {
	return nil, errors.New("no answer")
}

func (brokenShop) PublishAppList(context.Context, string, *listv1.SignedAppList) (*listv1.PublishAppListResponse, error) {
	return nil, errors.New("no answer")
}
