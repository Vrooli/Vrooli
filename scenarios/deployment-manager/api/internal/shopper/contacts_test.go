package shopper

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type loggingGuest struct{ *fixture }

func (g loggingGuest) Acquire(ctx context.Context) (Session, Isolation, error) {
	return g, g.isolation, nil
}
func (g loggingGuest) Destroy(context.Context) ([]string, error) {
	return []string{"https://user:private@Sync.Example.org:443/note?key=private", "sync.example.org.", "checkout.example.org:443", "[2001:db8::1]:443", "invalid value"}, nil
}

func TestContactReviewSeparatesAppFromGuestAndSupersedesOldWalk(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	guest := loggingGuest{fresh()}
	guest.observe = func(step string, o *Observation) error {
		if step == "opens" {
			o.AppHosts = []string{"SYNC.example.org", "unconfirmed.invalid"}
		}
		if step == "pays" {
			o.AppHosts = []string{"checkout.example.org"}
		}
		return nil
	}
	s := New(db, guest)
	r, err := s.Run(ctx, target)
	require.NoError(t, err)
	require.Equal(t, []string{"sync.example.org"}, r.Walk.AppHosts)
	check(t, s, target, false)
	var saved string
	require.NoError(t, db.QueryRow("SELECT result FROM shopper_walks").Scan(&saved))
	for _, bad := range []string{"private", "unconfirmed.invalid", "invalid value"} {
		require.NotContains(t, saved, bad)
	}
	rows, err := s.LatestContacts(ctx, target.App)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].DestinationsIncomplete)
	require.Equal(t, []string{"sync.example.org"}, rows[0].AppHosts)
	require.Equal(t, []string{"2001:db8::1", "checkout.example.org"}, rows[0].OtherHosts)
	rows, err = s.LatestContacts(ctx, "other")
	require.NoError(t, err)
	require.Empty(t, rows)
	retry := target
	retry.Digest = strings.Repeat("b", 64)
	_, err = New(db, nil).Run(ctx, retry)
	require.NoError(t, err)
	rows, err = s.LatestContacts(ctx, target.App)
	require.NoError(t, err)
	require.Empty(t, rows)
}
