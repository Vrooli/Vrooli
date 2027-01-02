package readings

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newClock() *clock { return &clock{t: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)} }

func reading(at time.Time, percent float64) *sharedv1.BasicReading {
	return &sharedv1.BasicReading{TakenAt: timestamppb.New(at), CpuPercent: &percent}
}

func TestKeepsOnePointForEachMinuteOfTheLastHour(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	for range 90 * 6 {
		s.Record("a", reading(c.t, 1), c.t)
		c.advance(10 * time.Second)
	}
	got := s.Read("a", false)
	require.InDelta(t, 61, len(got.Readings), 1)
	require.Equal(t, got.LastSeenAt, got.Readings[len(got.Readings)-1].GetTakenAt().AsTime())
	for i := 1; i < len(got.Readings); i++ {
		require.True(t, got.Readings[i].GetTakenAt().AsTime().After(got.Readings[i-1].GetTakenAt().AsTime()))
	}
	require.Len(t, s.Read("a", true).Readings, 1)
}

func TestCurrentEndsAfterThreeIntervals(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	s.Record("a", reading(c.t, 1), c.t)
	c.advance(3 * time.Minute)
	require.True(t, s.Read("a", true).Current)
	c.advance(time.Second)
	require.False(t, s.Read("a", true).Current)
}

func TestLookingQuickensThePaceWithoutMakingAnIdleReadingOld(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	require.Equal(t, IdlePace, s.NextPace("a"))
	s.Record("a", reading(c.t, 1), c.t)
	c.advance(50 * time.Second)
	s.Look(nil)
	require.Equal(t, LookingPace, s.NextPace("a"))
	require.True(t, s.Read("a", true).Current, "it was taken at the idle pace")

	s.Record("a", reading(c.t, 2), c.t)
	c.advance(31 * time.Second)
	require.False(t, s.Read("a", true).Current, "ten-second readings stopped")

	c.advance(lookingFor)
	require.Equal(t, IdlePace, s.NextPace("a"))
}

func TestLookingCanNameMachines(t *testing.T) {
	s := NewStore(newClock().now)
	s.Look([]string{"a"})
	require.Equal(t, LookingPace, s.NextPace("a"))
	require.Equal(t, IdlePace, s.NextPace("b"))
}

func TestAMachinesClockDoesNotDecideTheAge(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	skewed := c.t.Add(-48 * time.Hour)
	s.Record("a", reading(skewed, 1), skewed.Add(5*time.Second))
	got := s.Read("a", true)
	require.True(t, got.Current)
	require.Equal(t, c.t.Add(-5*time.Second), got.LastSeenAt)
}

func TestARepeatedReadingIsNotNewEvidence(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	first := reading(c.t, 1)
	s.Record("a", first, c.t)
	c.advance(time.Minute)
	s.Record("a", first, c.t)
	require.Equal(t, c.t.Add(-time.Minute), s.Read("a", true).LastSeenAt)
}

func TestAnUnknownMachineHasNoReadings(t *testing.T) {
	got := NewStore(nil).Read("nobody", false)
	require.False(t, got.Current)
	require.Empty(t, got.Readings)
	require.True(t, got.LastSeenAt.IsZero())
}

type fixedSampler struct{ latest *sharedv1.BasicReading }

func (*fixedSampler) Run(context.Context)              {}
func (f *fixedSampler) Latest() *sharedv1.BasicReading { return f.latest }
func (*fixedSampler) SetPace(time.Duration)            {}

func TestTheHostIsCoveredOnlyWhileNoAgentReportsIt(t *testing.T) {
	c := newClock()
	s := NewStore(c.now)
	local := &fixedSampler{latest: reading(c.t, 7)}
	s.coverOnce("host", local)
	require.InDelta(t, 7, s.Read("host", true).Readings[0].GetCpuPercent(), 0.001)

	c.advance(time.Second)
	s.Record("host", reading(c.t, 50), c.t)
	local.latest = reading(c.t.Add(time.Millisecond), 7)
	s.coverOnce("host", local)
	require.InDelta(t, 50, s.Read("host", true).Readings[0].GetCpuPercent(), 0.001)
}
