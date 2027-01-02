package releasetest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Site is a website that offers packages signed with a throwaway key.
type Site struct {
	landing_page_business_suite_v1connect.UnimplementedAppListServiceHandler
	*httptest.Server
	Key Key

	t        testing.TB
	mu       sync.Mutex
	list     *listv1.AppList
	entries  map[string]component.SignedEntry
	archives map[string]string
}

// NewSite starts a site with an empty list.
func NewSite(t testing.TB, key Key) *Site {
	t.Helper()
	s := &Site{Key: key, t: t, list: &listv1.AppList{}, entries: map[string]component.SignedEntry{}, archives: map[string]string{}}
	mux := http.NewServeMux()
	mux.Handle(landing_page_business_suite_v1connect.NewAppListServiceHandler(s))
	mux.HandleFunc("GET /entry/{sha}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(s.entries[r.PathValue("sha")])
	})
	mux.HandleFunc("GET /package/{sha}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		archive := s.archives[r.PathValue("sha")]
		s.mu.Unlock()
		http.ServeFile(w, r, archive)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// GetAppList serves the list, signed as it is now.
func (s *Site) GetAppList(context.Context, *connect.Request[listv1.GetAppListRequest]) (*connect.Response[listv1.GetAppListResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return connect.NewResponse(&listv1.GetAppListResponse{Signed: s.Key.List(s.t, s.list)}), nil
}

// Offer packs tree, signs it and puts it on the list. See component.PackApp for
// the facts it needs; the license is filled in.
func (s *Site) Offer(tree string, facts component.Entry) component.SignedEntry {
	s.t.Helper()
	facts.License = "MIT"
	archive := filepath.Join(s.t.TempDir(), "package.tar.gz")
	entry, err := component.PackApp(tree, archive, facts)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.OfferPacked(archive, entry)
}

// OfferPacked signs and lists a package that exists already.
func (s *Site) OfferPacked(archive string, entry component.Entry) component.SignedEntry {
	s.t.Helper()
	entry.ArtifactURL = s.URL + "/package/" + entry.SHA256
	signed := s.Key.Entry(s.t, entry)
	released, err := entry.Released()
	if err != nil {
		s.t.Fatal(err)
	}
	s.Change(func(list *listv1.AppList) {
		s.entries[entry.SHA256] = signed
		s.archives[entry.SHA256] = archive
		list.Apps = slices.DeleteFunc(list.Apps, func(app *listv1.ListedApp) bool { return app.GetId() == entry.ID })
		list.Apps = append(list.Apps, &listv1.ListedApp{Id: entry.ID, Name: "The " + entry.ID, Tagline: "For tests.", Publisher: entry.Publisher,
			Price: listv1.AppPrice_APP_PRICE_INCLUDED, Packages: []*listv1.AppPackage{{Os: entry.OS, Arch: entry.Arch, Version: entry.Version,
				ReleasedAt: timestamppb.New(released), DownloadBytes: uint64(entry.Size), Sha256: entry.SHA256, EntryUrl: s.URL + "/entry/" + entry.SHA256}}})
		slices.SortFunc(list.Apps, func(a, b *listv1.ListedApp) int { return strings.Compare(a.GetId(), b.GetId()) })
	})
	return signed
}

// ReplaceArchive serves other bytes at an address that was signed already.
func (s *Site) ReplaceArchive(entry component.Entry, content []byte) {
	s.t.Helper()
	path := filepath.Join(s.t.TempDir(), "other.tar.gz")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.archives[entry.SHA256] = path
}

// Change edits the list and publishes it under the next number.
func (s *Site) Change(edit func(*listv1.AppList)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(s.list)
	s.list.Sequence++
	s.list.PublishedAt = timestamppb.New(time.Date(2026, 12, 1, 0, 0, int(s.list.GetSequence()), 0, time.UTC))
}

// ReplaceEntry serves another description for a package that is listed already.
func (s *Site) ReplaceEntry(signed component.SignedEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[signed.Entry.SHA256] = signed
}
