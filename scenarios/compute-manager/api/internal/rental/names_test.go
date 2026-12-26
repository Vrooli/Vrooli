package rental

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestASecondComputerOfASizeIsNumbered(t *testing.T) {
	w := newWorld(t)
	called := func(name string) string {
		t.Helper()
		change := rentFor("fake/eu/small", time.Hour)
		change.GetRent().Name = name
		op, _, err := w.try(person, change)
		require.NoError(t, err)
		r, err := w.load(t.Context(), w.DB, op.RentalID)
		require.NoError(t, err)
		return r.Name
	}
	assert.Equal(t, "2 cores, 4 GB", called("2 cores, 4 GB"))
	assert.Equal(t, "2 cores, 4 GB 2", called("2 cores, 4 GB"))
	assert.Equal(t, "2 cores, 4 GB 3", called("2 cores, 4 GB"))
	assert.Equal(t, "Tests", called("Tests"))
	assert.Equal(t, "Tests", called("Tests"), "a name someone chose stays")
}
