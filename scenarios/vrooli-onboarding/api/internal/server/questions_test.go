package server

import (
	"net/http"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"google.golang.org/protobuf/encoding/protojson"
)

// What vrooli setup left for a person stands on Home until it is answered or declined.
func TestAQuestionOfSetupStandsOnHomeUntilItIsAnswered(t *testing.T) {
	libraryFixture(t)
	question := operatorcapability.Request{ID: "keys:open", Kind: operatorcapability.KindSecret, Title: "Open the saved keys", Declinable: true}
	asks := func(step string, want bool, left ...operatorcapability.Request) {
		t.Helper()
		if err := operatorcapability.Replace(left); err != nil {
			t.Fatal(err)
		}
		home := &libraryv1.GetOverviewResponse{}
		w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, libraryconnect.LibraryServiceGetOverviewProcedure, `{}`)
		if err := protojson.Unmarshal(w.Body.Bytes(), home); err != nil {
			t.Fatal(err, w.Body.String())
		}
		there := false
		for _, item := range home.GetAttention() {
			there = there || item.GetId() == "questions" && item.GetDetail() == "Open the saved keys." && item.GetActions()[0].GetHref() == "/computer"
		}
		if there != want {
			t.Errorf("%s: attention = %v", step, home.GetAttention())
		}
	}
	asks("open", true, question)
	question.Decision = operatorcapability.DecisionDeclined
	asks("declined", false, question)
	asks("answered", false)
}
