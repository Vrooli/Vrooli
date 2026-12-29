package applist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type site struct {
	landing_page_business_suite_v1connect.UnimplementedAppListServiceHandler
	answer *listv1.SignedAppList
	method string
}

func (s *site) GetAppList(_ context.Context, request *connect.Request[listv1.GetAppListRequest]) (*connect.Response[listv1.GetAppListResponse], error) {
	s.method = request.HTTPMethod()
	return connect.NewResponse(&listv1.GetAppListResponse{Signed: s.answer}), nil
}

func listOf(sequence uint64, names ...string) *listv1.AppList {
	list := &listv1.AppList{Sequence: sequence, PublishedAt: timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))}
	for _, name := range names {
		list.Apps = append(list.Apps, &listv1.ListedApp{Id: name, Name: name, Publisher: "Vrooli", Price: listv1.AppPrice_APP_PRICE_INCLUDED})
	}
	return list
}

type fixture struct {
	t      *testing.T
	site   *site
	server *httptest.Server
	key    releasetest.Key
	home   string
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, site: &site{}, key: releasetest.NewKey(t), home: t.TempDir(), now: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)}
	_, handler := landing_page_business_suite_v1connect.NewAppListServiceHandler(f.site)
	f.server = httptest.NewServer(handler)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) client() *Client {
	f.t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		f.t.Fatal(err)
	}
	client, err := Open(Options{Root: root, Home: f.home, Site: f.server.URL, Key: f.key.PublicPEM, HTTP: http.DefaultClient, Now: func() time.Time { return f.now }})
	if err != nil {
		f.t.Fatal(err)
	}
	return client
}

func (f *fixture) refresh() Status {
	f.t.Helper()
	status, err := f.client().Refresh(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return status
}

func TestAGoodListIsKeptForLater(t *testing.T) {
	f := newFixture(t)
	f.site.answer = f.key.List(t, listOf(3, "alpha", "beta"))
	if status := f.refresh(); !status.Reachable || len(status.List.GetApps()) != 2 || !status.ListedAt.Equal(f.now) {
		t.Fatalf("refresh = %+v", status)
	}
	if f.site.method != http.MethodGet {
		t.Errorf("the list was asked for with %s; only GET can be cached", f.site.method)
	}

	listedAt := f.now
	f.server.Close()
	f.now = f.now.Add(time.Hour)
	if status := f.refresh(); status.Reachable || status.RefusedReason != "" || len(status.List.GetApps()) != 2 || !status.ListedAt.Equal(listedAt) {
		t.Fatalf("without a network = %+v", status)
	}
	kept, err := f.client().Kept()
	if err != nil || kept.Reachable || len(kept.List.GetApps()) != 2 || !kept.ListedAt.Equal(listedAt) {
		t.Fatalf("kept = %+v, %v", kept, err)
	}
}

func TestABadListIsRefusedAndTheGoodOneStays(t *testing.T) {
	altered := func(f *fixture) *listv1.SignedAppList {
		signed := f.key.List(f.t, listOf(4, "alpha"))
		signed.List[len(signed.List)-1] ^= 1
		return signed
	}
	for _, test := range []struct {
		name   string
		answer func(*fixture) *listv1.SignedAppList
		reason string
	}{
		{"altered", altered, reasonAltered},
		{"unsigned", func(f *fixture) *listv1.SignedAppList {
			signed := f.key.List(f.t, listOf(4, "alpha"))
			signed.Signature = nil
			return signed
		}, reasonAltered},
		{"no answer inside the answer", func(*fixture) *listv1.SignedAppList { return nil }, reasonAltered},
		{"another key", func(f *fixture) *listv1.SignedAppList {
			return releasetest.NewKey(f.t).List(f.t, listOf(4, "alpha"))
		}, reasonAltered},
		{"replayed", func(f *fixture) *listv1.SignedAppList { return f.key.List(f.t, listOf(2, "alpha")) }, reasonOlder},
		{"same number, other content", func(f *fixture) *listv1.SignedAppList { return f.key.List(f.t, listOf(3, "gamma")) }, reasonChanged},
		{"signed but not valid", func(f *fixture) *listv1.SignedAppList { return f.key.List(f.t, listOf(4, "../escape")) }, reasonInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			f.site.answer = f.key.List(t, listOf(3, "alpha", "beta"))
			f.refresh()
			listedAt := f.now
			f.now = f.now.Add(time.Hour)
			f.site.answer = test.answer(f)
			status := f.refresh()
			if status.RefusedReason != test.reason || !status.Reachable {
				t.Errorf("reason = %q, want %q", status.RefusedReason, test.reason)
			}
			if status.List.GetSequence() != 3 || len(status.List.GetApps()) != 2 || !status.ListedAt.Equal(listedAt) {
				t.Errorf("the good list did not stay: %+v", status)
			}
			kept, err := f.client().Kept()
			if err != nil || kept.List.GetSequence() != 3 || kept.RefusedReason != test.reason {
				t.Errorf("kept = %+v, %v", kept, err)
			}
		})
	}
}

func TestTheSameListAgainOnlyMovesTheTime(t *testing.T) {
	f := newFixture(t)
	f.site.answer = f.key.List(t, listOf(3, "alpha"))
	f.refresh()
	f.now = f.now.Add(time.Hour)
	if status := f.refresh(); status.RefusedReason != "" || !status.ListedAt.Equal(f.now) {
		t.Fatalf("status = %+v", status)
	}
}

func TestAKeptFileChangedOnDiskIsNotBelieved(t *testing.T) {
	f := newFixture(t)
	f.site.answer = f.key.List(t, listOf(3, "alpha"))
	f.refresh()
	path := f.client().path
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), `"signed":"`, `"signed":"AAAA`, 1)
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if kept, err := f.client().Kept(); err != nil || kept.List != nil {
		t.Fatalf("kept = %+v, %v", kept, err)
	}
}

func TestStoredShapeIsPinned(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Schemas[store.Write]; got != keptListSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, keptListSchemaDigest)
	}
}
