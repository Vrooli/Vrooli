package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

type reviewFixture struct {
	posts int
	list  string
}

const reviewID = "031c491a-1111-4567-a000-123412341234"

func (f *reviewFixture) Request(method, path string, q url.Values, _ interface{}) ([]byte, error) {
	if method == "GET" && q.Get("pid") == "42" {
		return []byte(f.list), nil
	}
	if method == "POST" && path == "/api/v1/authorizations/"+reviewID+"/approve" {
		f.posts++
		return []byte(`{"id":"` + reviewID + `","run_id":"run","state":"approved"}`), nil
	}
	return nil, fmt.Errorf("unexpected request")
}
func TestReviewAccess(t *testing.T) {
	row := `{"id":"` + reviewID + `","run_id":"run","state":"pending","duration_seconds":1800,"binding":{"pid":42},"harness_session":"test","rules":[{"policy":"treasury-spending","targets":["intent\u001b"]}]}`
	list := "[" + row + "]"
	g, err := pendingAccess([]byte(list), "run")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data, line string
		want       int
	}{
		{list, "approve 12341234\n", 1}, {list, "yes\n", 0}, {list, "", 0}, {"[" + row + "," + row + "]", "approve 12341234\n", 0}, {strings.ReplaceAll(list, "12341234", "11111111"), "approve 12341234\n", 0},
	} {
		f := &reviewFixture{list: tc.data}
		var out strings.Builder
		err := reviewAccess(f, strings.NewReader(tc.line), &out, g)
		if (err == nil) != (tc.want == 1) || f.posts != tc.want || strings.Contains(out.String(), "\x1b") || tc.want == 1 && !strings.Contains(out.String(), "treasury-spending") {
			t.Fatalf("%v %v %q", err, f.posts, out.String())
		}
	}
}
