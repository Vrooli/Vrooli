// Package applibrary checks the library's wire contract for callers that
// display a complete list or send a person to review a change.
package applibrary

import (
	"encoding/base64"
	"encoding/json"
	"errors"

	library "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const Local = "local"

var (
	ErrComputer = errors.New("the answer is missing its computer or belongs to another computer")
	ErrList     = errors.New("the app list was incomplete or changed while it was being read. Ask for it again")
)

// CheckComputer follows the Bridge contract. A forwarded answer is retargeted
// to the selected computer and still has to carry its own matching identity.
func CheckComputer(target string, computer *library.Computer) error {
	if target == "" {
		target = Local
	}
	if computer.GetTarget() != target || (target != Local && computer.GetId() != target) {
		return ErrComputer
	}
	return nil
}

// Collect reads a whole filter. One revision on one computer must account for
// every app exactly once. The caller supplies the RPC and owns its timeout.
// A manual refresh only belongs to the first request.
func Collect(filter *library.ListAppsRequest, ask func(*library.ListAppsRequest) (*library.ListAppsResponse, error)) (*library.ListAppsResponse, error) {
	request := proto.CloneOf(filter)
	if request == nil || request.PageToken != "" {
		return nil, ErrList
	}
	if request.Target == "" {
		request.Target = Local
	}
	request.PageSize = 500
	var all *library.ListAppsResponse
	ids := make(map[string]bool)
	tokens := make(map[string]bool)
	// A full site list fits in ten pages. Keep bounded space for installed
	// apps as well, even with an untrusted total and unbounded new cursors.
	for len(tokens) < 64 {
		page, err := ask(request)
		if err != nil {
			return nil, err
		}
		if err := CheckComputer(request.Target, page.GetComputer()); err != nil {
			return nil, err
		}
		if page.Revision == "" || len(page.Apps) > int(request.PageSize) {
			return nil, ErrList
		}
		if all == nil {
			all = page
		} else {
			if !proto.Equal(page.Computer, all.Computer) {
				return nil, ErrComputer
			}
			if page.Revision != all.Revision || page.Total != all.Total || page.Site.GetSequence() != all.Site.GetSequence() {
				return nil, ErrList
			}
			all.Apps = append(all.Apps, page.Apps...)
		}
		for _, app := range page.Apps {
			if app.GetId() == "" || ids[app.Id] {
				return nil, ErrList
			}
			ids[app.Id] = true
		}
		cursor := page.NextPageToken
		if cursor == "" {
			if len(ids) != int(all.Total) {
				return nil, ErrList
			}
			all.NextPageToken = ""
			return all, nil
		}
		if tokens[cursor] || len(page.Apps) == 0 || len(ids) >= int(all.Total) {
			return nil, ErrList
		}
		tokens[cursor] = true
		request.PageToken, request.Refresh = cursor, false
	}
	return nil, ErrList
}

// ReviewPage is the local page that plans exactly these wishes. It carries
// no approval. The page gets a fresh plan before a person may say yes.
func ReviewPage(wishes []*library.Wish) (string, bool) {
	packed := make([]json.RawMessage, 0, len(wishes))
	for _, wish := range wishes {
		data, err := protojson.Marshal(wish)
		if err != nil || wish.GetWish() == nil {
			return "", false
		}
		packed = append(packed, data)
	}
	data, err := json.Marshal(packed)
	if err != nil || len(packed) == 0 {
		return "", false
	}
	return "/plan?wishes=" + base64.RawURLEncoding.EncodeToString(data), true
}
