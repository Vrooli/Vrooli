package compute_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	computev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute"

	domain "treasury/internal/compute"
	"treasury/internal/identity"
)

// computeManager stands for what Compute Manager answers.
type computeManager struct {
	says  map[string]domain.Cost
	down  bool
	asked []string
	// then is said after says, a second answer about the same review.
	then []domain.Cost
	// meanwhile happens while an answer is being made.
	meanwhile func()
}

func (c *computeManager) Costs(_ context.Context, currency string, digests []string) (out []domain.Cost, err error) {
	if c.down {
		return nil, errors.New("no answer")
	}
	c.asked = append(c.asked, digests...)
	for _, digest := range digests {
		if cost, ok := c.says[digest]; ok {
			cost.ReviewDigest = digest
			out = append(out, cost)
		}
	}
	out = append(out, c.then...)
	if then := c.meanwhile; then != nil {
		c.meanwhile = nil
		then()
	}
	return out, nil
}

func costTown(t *testing.T) (*town, *computeManager) {
	w := newTown(t)
	manager := &computeManager{says: map[string]domain.Cost{}}
	w.service.WithCosts(manager)
	w.allow("test-fixer", 1000, 1000)
	return w, manager
}

func (w *town) used(token string) int64 {
	w.t.Helper()
	res, err := w.spends().GetOwnAllowance(context.Background(), request(&computev1.GetOwnAllowanceRequest{}, identity.HeaderAgentIdentityToken, token))
	require.NoError(w.t, err)
	return res.Msg.GetAllowance().GetUsedMinor()
}

func (w *town) press(token, id, digest string, cents int64) (*computev1.Spend, error) {
	res, err := w.spends().ProposeSpend(context.Background(), request(&computev1.ProposeSpendRequest{Id: id, AmountMinor: cents, Currency: "USD", Provider: "hetzner", ReviewDigest: digest, Summary: "a small box"}, identity.HeaderAgentIdentityToken, token))
	if err != nil {
		return nil, err
	}
	return res.Msg.GetSpend(), nil
}

func TestWhatItReallyCostOnlyEverLowersTheCount(t *testing.T) {
	w, manager := costTown(t)
	w.propose("fixer-1", "a", 300)
	assert.EqualValues(t, 300, w.used("fixer-1"), "no answer")

	for name, says := range map[string]domain.Cost{
		"open":                    {State: "open", Minor: 1},
		"a state from the future": {State: "disputed", Minor: 1},
		"less than nothing":       {State: domain.Final, Minor: -5},
	} {
		manager.says["digest-a"] = says
		assert.EqualValues(t, 300, w.used("fixer-1"), name)
	}
	manager.down = true
	assert.EqualValues(t, 300, w.used("fixer-1"), "Compute Manager is away")
	manager.down = false

	manager.says["digest-a"] = domain.Cost{State: domain.Final, Minor: 40}
	assert.EqualValues(t, 40, w.used("fixer-1"))

	w.propose("fixer-1", "b", 100)
	manager.says["digest-b"] = domain.Cost{State: domain.Final, Minor: 900}
	assert.EqualValues(t, 140, w.used("fixer-1"), "never more than was approved")

	// A final answer is kept: it is not asked for again, and a new one is not
	// listened to.
	manager.asked = nil
	manager.says["digest-a"] = domain.Cost{State: domain.Final, Minor: 0}
	assert.EqualValues(t, 140, w.used("fixer-1"))
	assert.Empty(t, manager.asked)
}

func TestASecondAnswerAboutOneReviewChangesNothing(t *testing.T) {
	w, manager := costTown(t)
	w.propose("fixer-1", "a", 300)
	manager.says["digest-a"] = domain.Cost{State: domain.Final, Minor: 200}
	manager.then = []domain.Cost{{ReviewDigest: "digest-a", State: domain.Final, Minor: 1}}
	assert.EqualValues(t, 200, w.used("fixer-1"))
}

func TestNeverUsedIsBelievedAfterAnHour(t *testing.T) {
	w, manager := costTown(t)
	w.propose("fixer-1", "a", 300)
	manager.says["digest-a"] = domain.Cost{State: domain.Unused, Minor: 7}
	w.clock.Advance(59 * time.Minute)
	assert.EqualValues(t, 300, w.used("fixer-1"))
	w.clock.Advance(2 * time.Minute)
	assert.EqualValues(t, 0, w.used("fixer-1"))

	// What was reviewed buys nothing again, under its own spend or another.
	for _, id := range []string{"a", "another"} {
		spend, err := w.press("fixer-1", id, "digest-a", 300)
		require.NoError(t, err)
		assert.Equal(t, refused, spend.GetStatus(), id)
	}
}

func TestAnAskForASettledReviewCannotBeApproved(t *testing.T) {
	w, manager := costTown(t)
	w.allow("test-fixer", 1000, 100)
	first, err := w.press("fixer-1", "small", "digest-x", 50)
	require.NoError(t, err)
	require.Equal(t, approved, first.GetStatus())
	waiting, err := w.press("fixer-1", "large", "digest-x", 500)
	require.NoError(t, err)
	require.Equal(t, pending, waiting.GetStatus())
	manager.says["digest-x"] = domain.Cost{State: domain.Final, Minor: 10}
	_, err = w.resolve("large", true, "Authorization", "Bearer owner")
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.EqualValues(t, 10, w.used("fixer-1"))
}

func TestAPressThatArrivesWhileItIsBeingSettledStillCounts(t *testing.T) {
	w, manager := costTown(t)
	w.propose("fixer-1", "a", 300)
	w.clock.Advance(2 * time.Hour)
	manager.says["digest-a"] = domain.Cost{State: domain.Unused}
	manager.meanwhile = func() {
		// While a press is under way Compute Manager says the review is open.
		manager.says["digest-a"] = domain.Cost{State: "open"}
		again, err := w.press("fixer-1", "a", "digest-a", 300)
		require.NoError(t, err)
		require.Equal(t, approved, again.GetStatus())
	}
	assert.EqualValues(t, 300, w.used("fixer-1"))
	assert.EqualValues(t, 300, w.used("fixer-1"))
}
