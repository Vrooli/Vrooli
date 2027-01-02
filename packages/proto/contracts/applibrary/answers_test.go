package applibrary

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	library "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestComputerIdentity(t *testing.T) {
	for _, c := range []struct {
		target, returned, id string
		valid                bool
	}{
		{"", "local", "", true}, {"local", "local", "joined", true},
		{"local", "", "", false}, {"local", "other", "other", false},
		{"other", "other", "", false}, {"other", "other", "joined", false}, {"other", "other", "other", true},
	} {
		if err := CheckComputer(c.target, &library.Computer{Target: c.returned, Id: c.id}); (err == nil) != c.valid {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestCollectRequiresOneCompleteRevision(t *testing.T) {
	for _, fault := range []string{"", "empty-page", "repeat-token", "missing-id", "repeat-id", "foreign", "swapped-id", "total", "no-end", "short", "revision", "no-revision", "sequence", "permission", "oversize"} {
		t.Run(fault, func(t *testing.T) {
			calls := 0
			want := &library.ListAppsRequest{Query: "notes", Refresh: true}
			list, err := Collect(want, func(request *library.ListAppsRequest) (*library.ListAppsResponse, error) {
				calls++
				if calls > 2 || request.Refresh != (calls == 1) || request.Target != Local || request.PageSize != 500 || request.Query != "notes" {
					t.Fatalf("unexpected request %d: %s", calls, request)
				}
				answer := &library.ListAppsResponse{Revision: "r", Computer: &library.Computer{Target: Local, Id: "a", CanChange: true}, Site: &library.SiteStatus{Sequence: 2}, Total: 2, Apps: []*library.App{{Id: fmt.Sprintf("app-%d", calls)}}}
				if calls == 1 {
					answer.NextPageToken = "cursor"
					return answer, nil
				}
				if request.PageToken != "cursor" {
					t.Fatalf("missing cursor")
				}
				switch fault {
				case "empty-page":
					answer.Apps = nil
					answer.NextPageToken = "another"
				case "repeat-token":
					answer.NextPageToken = "cursor"
				case "missing-id":
					answer.Apps[0].Id = ""
				case "repeat-id":
					answer.Apps[0].Id = "app-1"
				case "foreign":
					answer.Computer.Target = "another"
				case "swapped-id":
					answer.Computer.Id = "b"
				case "permission":
					answer.Computer.CanChange = false
				case "total":
					answer.Total++
				case "no-end":
					answer.NextPageToken = "another"
				case "short":
					answer.Apps = nil
				case "revision":
					answer.Revision = "different"
				case "no-revision":
					answer.Revision = ""
				case "sequence":
					answer.Site.Sequence++
				case "oversize":
					answer.Apps = make([]*library.App, 501)
				}
				return answer, nil
			})
			if calls != 2 || want.Target != "" || want.PageToken != "" || !want.Refresh {
				t.Fatal("filter changed")
			}
			if fault == "" {
				if err != nil || len(list.Apps) != 2 || list.NextPageToken != "" {
					t.Fatalf("combined list %v %v", list, err)
				}
			} else if list != nil || (!errors.Is(err, ErrList) && !errors.Is(err, ErrComputer)) {
				t.Fatalf("returned a partial list %v %v", list, err)
			}
		})
	}
}

func TestReviewPageCarriesOnlyTheWishes(t *testing.T) {
	wish := &library.Wish{Wish: &library.Wish_AddApp{AddApp: &library.AddApp{AppId: "notes"}}}
	page, ok := ReviewPage([]*library.Wish{wish})
	if !ok || !strings.HasPrefix(page, "/plan?wishes=") {
		t.Fatal(page)
	}
	body, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(page, "/plan?wishes="))
	var rows []json.RawMessage
	got := &library.Wish{}
	if err != nil || json.Unmarshal(body, &rows) != nil || len(rows) != 1 || protojson.Unmarshal(rows[0], got) != nil || !proto.Equal(wish, got) {
		t.Fatalf("invalid review %q", page)
	}
	if _, ok := ReviewPage([]*library.Wish{{}}); ok {
		t.Error("accepted empty wish")
	}
}
