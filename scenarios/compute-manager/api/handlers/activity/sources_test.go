package activity

import (
	"context"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type copying map[string]*computersv1.FilesPlan

func (c copying) Rentals(context.Context, rental.Actor, bool) ([]*rental.Rental, error) {
	return []*rental.Rental{{ID: "slow", Name: "Harbor"}, {ID: "fine"}}, nil
}
func (c copying) FilesPlan(r *rental.Rental) *computersv1.FilesPlan { return c[r.ID] }

func TestFilesThatMayBeLostNeedAPerson(t *testing.T) {
	enough := time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC)
	got, _, err := FilesAtRisk(copying{
		"slow": {What: "copy", Risk: "too_late", RiskDetail: "It is slow.", EnoughUntil: timestamppb.New(enough)},
		"fine": {What: "copy"},
	}).Open(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if e := got[0]; e.Kind != "files_at_risk" || e.SubjectName != "Harbor" || e.Detail != "It is slow." || !e.At.Equal(enough) {
		t.Fatalf("%+v", e)
	}
}

type month struct{ check limit.Check }

func (m month) Due(context.Context) (limit.Check, error) { return m.check, nil }

type on []*rental.Rental

func (o on) Rentals(context.Context, rental.Actor, bool) ([]*rental.Rental, error) { return o, nil }

func TestOverTheLimitSaysWhatGoesOnAndTheWaysOut(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.Local)
	check := limit.Check{Limit: limit.Money("EUR", 50_000_000), Due: limit.Money("EUR", 61_200_000), Month: limit.Month{Start: start}}
	rentals := on{
		{ID: "a", Name: "Shop", Kept: true},
		{ID: "b", Name: "Voice model", EndsAt: time.Date(2030, 1, 28, 14, 0, 0, 0, time.Local)},
		{ID: "c", Name: "Attic copy", Kept: true, State: rental.Parked},
	}
	if got, _, err := Limit(month{check}, rentals).Open(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("within the limit: %+v %v", got, err)
	}
	check.OverBy = limit.Money("EUR", 11_200_000)
	got, _, err := Limit(month{check}, rentals).Open(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	want := "The limit for January is 50.00 EUR, and the month comes to 61.20 EUR. " +
		"Still there: Shop, until you end it; Voice model, until 28 January at 14:00; Attic copy, parked until you end it. " +
		"Nothing is ended because of the limit, and nothing new can be rented. End or park one, or raise the limit."
	if e := got[0]; e.Kind != "over_limit" || e.Detail != want || e.Due.GetMicros() != 61_200_000 || e.Limit.GetMicros() != 50_000_000 || !e.At.Equal(start) {
		t.Fatalf("%+v", e)
	}
}
