package nutrition

import (
	"testing"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
)

func TestEatenMinuteStatedLoggedOrUnknown(t *testing.T) {
	minute := func(value int32) *int32 { return &value }
	cases := []struct {
		name    string
		request *v1.SetMealIntakeRequest
		want    int
		known   bool
		invalid bool
	}{
		{"stated time wins", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner", EatenMinute: minute(19 * 60), LoggedAt: "2026-12-18T21:00:00-05:00"}, 19 * 60, true, false},
		{"logged during dinner", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner", LoggedAt: "2026-12-18T18:42:10-05:00"}, 18*60 + 42, true, false},
		{"logged the next day stays unknown", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner", LoggedAt: "2026-12-19T08:00:00-05:00"}, 0, false, false},
		{"no capture time stays unknown", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner"}, 0, false, false},
		{"stated minute out of range", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner", EatenMinute: minute(24 * 60)}, 0, false, true},
		{"malformed capture time", &v1.SetMealIntakeRequest{Date: "2026-12-18", SlotName: "dinner", LoggedAt: "6pm"}, 0, false, true},
	}
	for _, tc := range cases {
		got, err := eatenMinute(tc.request)
		if (err != nil) != tc.invalid {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if (got != nil) != tc.known || got != nil && *got != tc.want {
			t.Errorf("%s: got %v, want %d known=%v", tc.name, got, tc.want, tc.known)
		}
	}
}
