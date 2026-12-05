package workspace

import "testing"

func TestWorkspaceDomainErrorsIncludeIdentityAndValidationDetails(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{ErrNotFound{ID: "home"}, `workspace "home" not found`},
		{ErrForbidden{ID: "home"}, `workspace "home" is not owned by actor`},
		{ErrInvalid{Field: "name", Reason: "must not be empty"}, "name: must not be empty"},
		{ErrIdempotencyConflict{Key: "setup-1"}, `idempotency key "setup-1" was used with a different payload`},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("workspace error=%q, want %q", got, tc.want)
		}
	}
	if err := ValidateName("  "); err == nil {
		t.Fatal("blank workspace name was accepted")
	}
	if err := ValidateName("Personal"); err != nil {
		t.Fatalf("valid workspace name rejected: %v", err)
	}
}
