package validation

import (
	"context"
	"testing"

	"structure-health/internal/profile"
)

type countingDescriber struct{ calls int }

func (c *countingDescriber) Describe(context.Context, string, string) (profile.Facts, error) {
	c.calls++
	return profile.Facts{}, nil
}

// Project validation reads declarations and filesystem layout. It must not ask
// Code Facts to describe the whole repository: that adds tens of seconds and a
// large response for evidence the project pack never reads.
func TestProjectValidationDoesNotDescribeCodeFacts(t *testing.T) {
	describer := &countingDescriber{}
	service := Service{Facts: describer}
	if _, err := service.Validate(context.Background(), Request{
		TargetKind: "project",
		TargetID:   "repo",
		TargetRoot: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	if describer.calls != 0 {
		t.Fatalf("project validation called Code Facts %d times", describer.calls)
	}
}
