package computers

import (
	"context"
	"testing"
	"time"

	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestAnHourIsIdleOnlyWhenItWasWatchedThrough(t *testing.T) {
	cpu, memory := 2.0, int64(3<<30)
	w := &world{
		nodes:    []Node{{ID: "n1", Name: "box", Online: true}},
		readings: map[string]NodeReadings{},
	}
	s := newService(t, w)
	start := at.Truncate(time.Hour)
	now := start
	s.Now = func() time.Time { return now }
	minutes := func(count int, load float64) {
		for range count {
			cpu = load
			w.readings["n1"] = NodeReadings{Current: true, History: []Reading{{Moment: &computersv1.Reading{At: timestamppb.New(now), CpuPercent: &cpu, MemoryUsedBytes: &memory}, Cores: 8}}}
			require.NoError(t, s.Tick(context.Background()))
			now = now.Add(time.Minute)
		}
	}
	minutes(60, 2) // a quiet hour, watched through
	minutes(10, 2) // ten quiet minutes, then nobody watched
	now = start.Add(2 * time.Hour)
	minutes(1, 50) // one busy minute is enough to call an hour used

	id := list(t, s).Computers[0].Id
	hours, err := s.Hours(context.Background(), id, start, start.Add(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, map[time.Time]bool{start: false, start.Add(2 * time.Hour): true}, hours)

	habit, err := s.Habit(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, 1, habit.Days)
	assert.InDelta(t, 4, habit.Cores, 0.01)
	assert.EqualValues(t, memory, habit.MemoryBytes)
	require.NotNil(t, habit.IdleDays)
	assert.Zero(t, *habit.IdleDays)

	unknown, err := s.Habit(context.Background(), "node:other")
	require.NoError(t, err)
	assert.Zero(t, unknown.Days)
	assert.Nil(t, unknown.IdleDays)
}

type rentalsFor []*rental.Rental

func (r rentalsFor) Rentals(context.Context, rental.Actor, bool) ([]*rental.Rental, error) {
	return r, nil
}
func (r rentalsFor) SoFar(context.Context, *rental.Rental) (*sharedv1.Money, *sharedv1.Money, error) {
	return &sharedv1.Money{Currency: "USD", Micros: 10}, nil, nil
}

func (r rentalsFor) FilesPlan(one *rental.Rental) *computersv1.FilesPlan {
	return &computersv1.FilesPlan{What: "copy", Place: one.ID}
}

func (r rentalsFor) ServerPage(_, serverID string) string {
	if serverID == "" {
		return ""
	}
	return "https://pages.example/servers/" + serverID
}

func TestOnlyARentalThatWaitsForTasksEndsWithThem(t *testing.T) {
	end := at.Add(time.Hour)
	// The engine records an expected end for every rental that has an end.
	plain := &rental.Rental{ID: "plain", State: rental.On, EndsAt: end}
	plain.ServerID = "17"
	withTasks := &rental.Rental{ID: "tasks", State: rental.On, EndsAt: end.Add(time.Hour)}
	withTasks.TaskIDs = []string{"render"}
	leaving := &rental.Rental{ID: "leaving", State: rental.Leaving, EndsAt: end.Add(time.Hour)}
	for _, r := range []*rental.Rental{plain, withTasks, leaving} {
		r.AboutEndAt = end
	}

	all, err := Rented{From: rentalsFor{plain, withTasks, leaving}}.Rentals(context.Background())
	require.NoError(t, err)
	require.Len(t, all, 3)
	for _, r := range all {
		assert.Equal(t, end, r.EndsAt, r.ID)
		assert.Equal(t, r.ID, r.Files.GetPlace(), "the plan of another computer")
		assert.Equal(t, r.ID != "plain", r.EndsWhenTasksFinish, r.ID)
		if r.ID == "plain" {
			assert.Equal(t, "https://pages.example/servers/17", r.ProviderURL, "the server's own page")
		}
	}
}
