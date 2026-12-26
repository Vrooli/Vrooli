package shopper

import (
	"context"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/testutil"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestReadOnly(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(shopper.Schema()); err != nil {
		t.Fatal(err)
	}
	s := shopper.New(db, nil)
	r := mux.NewRouter()
	pictures := new(brokenPictures)
	New(s, pictures).RegisterRoutes(r)
	digest := strings.Repeat("a", 64)
	url := "/api/v1/shopper/walk?app=hidden&shop=website&platform=linux&version=1&digest=" + digest
	for _, tc := range []struct {
		method, path string
		code         int
		text         string
	}{
		{"GET", "/api/v1/shopper/walk", 400, "Specify"},
		{"POST", url, 405, ""},
		{"GET", url, 200, "separate test checkout"},
		{"GET", url, 200, "Device Control"},
	} {
		if tc.text == "Device Control" {
			if _, err := s.Run(t.Context(), shopper.Candidate{App: "hidden", Shop: "website", Platform: "linux", Version: "1", Digest: digest}); err != nil {
				t.Fatal(err)
			}
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.text) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if pictures.called {
		t.Fatal("loaded pictures without request")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", url+"&include=pictures", nil))
	if !pictures.called || rec.Code != 200 || !strings.Contains(rec.Body.String(), "Device Control") || !strings.Contains(rec.Body.String(), `"picture_error":true`) {
		t.Fatal(rec.Body.String())
	}
}

type brokenPictures struct{ called bool }

func (p *brokenPictures) WalkPictures(context.Context, *ramp.JourneyResult) ([]ramp.WalkPicture, error) {
	p.called = true
	return nil, context.DeadlineExceeded
}
