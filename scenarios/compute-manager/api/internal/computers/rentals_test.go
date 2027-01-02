package computers

import (
	"context"
	"testing"

	"compute-manager/internal/rental"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A rental the provider refused, and one a person has taken back, are not
// computers and must not be shown as something to decide. Until it is taken
// back, a refused rental stays listed so a person can try the next best.
func TestARefusedRentalIsShownAndADismissedOneIsNot(t *testing.T) {
	refused := &rental.Rental{ID: "refused", State: rental.NeverStarted}
	refused.Failure = "The provider refuses the key."
	dismissed := &rental.Rental{ID: "dismissed", State: rental.NeverStarted}
	dismissed.Failure = "The provider refuses the key."
	dismissed.Dismissed = true
	takenBack := &rental.Rental{ID: "taken-back", State: rental.NeverStarted}
	on := &rental.Rental{ID: "on", State: rental.On}

	all, err := Rented{From: rentalsFor{refused, dismissed, takenBack, on}}.Rentals(context.Background())
	require.NoError(t, err)
	ids := make([]string, 0, len(all))
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	assert.ElementsMatch(t, []string{"refused", "on"}, ids)
}
