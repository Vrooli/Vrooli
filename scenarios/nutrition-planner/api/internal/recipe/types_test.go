package recipe

import "testing"

func TestRecipeDomainErrorsKeepActionableIdentityAndConflictDetails(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"missing", ErrNotFound{ID: "soup"}, `recipe "soup" not found`},
		{"foreign", ErrForbidden{ID: "soup"}, `recipe "soup" is outside the workspace`},
		{"revision conflict", ErrConflict{ID: "soup", Expected: 2, Actual: 3}, `recipe "soup" revision conflict: expected 2, actual 3`},
		{"draft conflict", ErrDraftConflict{}, "This draft has changed. Reopen it before saving again."},
		{"invalid", ErrInvalid{Field: "name", Reason: "must not be empty"}, "name: must not be empty"},
		{"idempotency conflict", ErrIdempotencyConflict{Key: "create-1"}, `idempotency key "create-1" was used with a different payload`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.err.Error(); got != tc.want {
				t.Fatalf("error=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateNameRejectsBlankAndAcceptsMeaningfulInput(t *testing.T) {
	for _, name := range []string{"", "   ", "\t\n"} {
		if err := validateName(name); err == nil {
			t.Errorf("blank recipe name %q was accepted", name)
		}
	}
	if err := validateName("  Tomato soup  "); err != nil {
		t.Fatalf("nonblank name was rejected: %v", err)
	}
}
