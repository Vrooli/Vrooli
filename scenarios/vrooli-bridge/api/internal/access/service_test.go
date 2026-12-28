package access_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"vrooli-bridge/internal/access"
	localdb "vrooli-bridge/internal/database"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/platform-go/nodestate"
)

var (
	noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	// never is the report of a computer that Bridge has not heard yet.
	never = noon.Add(-time.Hour)
)

// street is a control plane with one computer that a person there limits.
type street struct {
	*access.Service
	nodes  registry.Service
	node   string
	clock  *scheduletest.FakeClock
	online bool
	health presence.HealthSnapshot
	sent   []access.Ask
}

func newStreet(t *testing.T) *street {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(registry.Schema), apidb.SchemaProviderFunc(access.Schema)))
	s := &street{clock: scheduletest.New(noon), online: true, health: presence.HealthSnapshot{OwnLimit: nodestate.LevelLook, ReadingsOnly: true}}
	repo := registry.NewSQLiteRepository(db, s.clock)
	s.nodes = registry.NewService(repo, registry.WithGrantValidator(func([]string) error { return nil }))
	node, err := repo.Create(t.Context(), registry.Node{Name: "office", OS: "linux", Arch: "amd64", Kind: registry.KindAgent, Scopes: []string{"*"}})
	require.NoError(t, err)
	s.node = node.ID
	s.Service = access.NewService(access.Config{
		Store: access.NewStore(db), Nodes: s.nodes, Now: s.clock.Now,
		Health: func(string) (presence.HealthSnapshot, bool) { return s.health, !s.health.ReportedAt.Equal(never) },
		Send: func(_ context.Context, ask access.Ask) (bool, error) {
			if s.online {
				s.sent = append(s.sent, ask)
			}
			return s.online, nil
		},
	})
	return s
}

func (s *street) ask(t *testing.T, level string) access.Ask {
	t.Helper()
	ask, err := s.AskForMore(t.Context(), s.node, level, "to update your apps", "Demo")
	require.NoError(t, err)
	return ask
}

func (s *street) state(t *testing.T, id string) access.Ask {
	t.Helper()
	ask, err := s.Get(t.Context(), id)
	require.NoError(t, err)
	return ask
}

func (s *street) yes(ask access.Ask) access.Answer {
	return access.Answer{AskID: ask.ID, NodeID: s.node, Allowed: true, By: "person", At: s.clock.Now()}
}

func TestAQuestionAndWhatBecameOfIt(t *testing.T) {
	s := newStreet(t)
	ask := s.ask(t, nodestate.LevelFull)
	require.Equal(t, access.Waiting, ask.State)
	require.NoError(t, s.Answered(t.Context(), s.yes(ask)))
	after := s.state(t, ask.ID)
	require.Equal(t, access.Allowed, after.State)
	require.Equal(t, "person", after.AnsweredBy)

	// The agent did not hear that it arrived, and brings it again; or it changes
	// its mind after the fact.
	require.NoError(t, s.Answered(t.Context(), s.yes(ask)))
	no := s.yes(ask)
	no.Allowed = false
	require.NoError(t, s.Answered(t.Context(), no))
	require.Equal(t, access.Allowed, s.state(t, ask.ID).State)
}

// Asking is only for the limit that a person set at that computer itself.
func TestNobodyIsAskedWithoutNeed(t *testing.T) {
	for name, c := range map[string]struct {
		health presence.HealthSnapshot
		scopes []string
		level  string
		why    string
	}{
		"no limit":           {presence.HealthSnapshot{}, []string{"*"}, nodestate.LevelFull, "allows this already"},
		"a wide enough one":  {presence.HealthSnapshot{OwnLimit: nodestate.LevelOperate}, []string{"*"}, nodestate.LevelOperate, "allows this already"},
		"limited from here":  {presence.HealthSnapshot{}, []string{"*:read"}, nodestate.LevelOperate, "it is lifted here"},
		"an old agent there": {presence.HealthSnapshot{ReadingsOnly: true}, []string{"*"}, nodestate.LevelFull, "too old"},
		"never heard of":     {presence.HealthSnapshot{ReportedAt: never}, []string{"*"}, nodestate.LevelFull, "is off"},
	} {
		s := newStreet(t)
		s.health = c.health
		_, err := s.nodes.Update(t.Context(), registry.UpdateInput{ID: s.node, Name: "office", Scopes: c.scopes})
		require.NoError(t, err)
		_, err = s.AskForMore(t.Context(), s.node, c.level, "why", "Demo")
		var refusal access.Refusal
		require.ErrorAs(t, err, &refusal, name)
		require.Contains(t, err.Error(), c.why, name)
		asks, err := s.List(t.Context(), "")
		require.NoError(t, err)
		require.Empty(t, asks, name)
	}
}

func TestNobodyIsFlooded(t *testing.T) {
	s := newStreet(t)
	first := s.ask(t, nodestate.LevelFull)
	require.Equal(t, first.ID, s.ask(t, nodestate.LevelFull).ID, "one open question for a computer and level")
	require.NotEqual(t, first.ID, s.ask(t, nodestate.LevelOperate).ID)

	no := s.yes(first)
	no.Allowed = false
	require.NoError(t, s.Answered(t.Context(), no))
	_, err := s.AskForMore(t.Context(), s.node, nodestate.LevelFull, "please", "Demo")
	var refusal access.Refusal
	require.ErrorAs(t, err, &refusal, "a no stands for a day")
	s.clock.Advance(24 * time.Hour)
	require.NotEqual(t, first.ID, s.ask(t, nodestate.LevelFull).ID)

	asks, err := s.List(t.Context(), s.node)
	require.NoError(t, err)
	require.Len(t, asks, 3)
	require.Equal(t, access.Waiting, asks[0].State, "the newest first")
}

func TestOnlyTheAskedComputerAnswers(t *testing.T) {
	s := newStreet(t)
	ask := s.ask(t, nodestate.LevelFull)
	other := s.yes(ask)
	other.NodeID = "somebody"
	require.ErrorIs(t, s.Answered(t.Context(), other), access.ErrNotFound)
	require.Equal(t, access.Waiting, s.state(t, ask.ID).State)
	require.ErrorIs(t, s.Answered(t.Context(), access.Answer{AskID: "none", NodeID: s.node, Allowed: true, At: noon}), access.ErrNotFound)
}

func TestAQuestionGoesOutUntilItArrivedAndEnds(t *testing.T) {
	s := newStreet(t)
	s.online = false
	ask := s.ask(t, nodestate.LevelFull)
	require.NoError(t, s.Look(t.Context()))
	require.Empty(t, s.sent)
	s.online = true
	for range 3 {
		require.NoError(t, s.Look(t.Context()))
	}
	require.Len(t, s.sent, 1, "it goes out as soon as somebody listens, and not again at once")
	s.clock.Advance(time.Minute)
	require.NoError(t, s.Look(t.Context()))
	require.Len(t, s.sent, 2)
	require.NoError(t, s.Answered(t.Context(), access.Answer{AskID: ask.ID, NodeID: s.node}))
	require.True(t, s.state(t, ask.ID).Delivered)
	s.clock.Advance(time.Hour)
	require.NoError(t, s.Look(t.Context()))
	require.Len(t, s.sent, 2, "it arrived")

	s.clock.Advance(7 * 24 * time.Hour)
	require.NoError(t, s.Look(t.Context()))
	require.Equal(t, access.Expired, s.state(t, ask.ID).State)
	require.NoError(t, s.Answered(t.Context(), s.yes(ask)), "too late")
	require.Equal(t, access.Expired, s.state(t, ask.ID).State)
	// This one was given in time, and only its way took long.
	late := s.yes(ask)
	late.At = ask.AskedAt.Add(time.Hour)
	require.NoError(t, s.Answered(t.Context(), late))
	require.Equal(t, access.Allowed, s.state(t, ask.ID).State)
}

func TestAQuestionIsPlainAndHasAComputer(t *testing.T) {
	s := newStreet(t)
	for name, c := range map[string][4]string{
		"no reason": {s.node, nodestate.LevelFull, " \n ", "Demo"},
		"nobody":    {s.node, nodestate.LevelFull, "why", ""},
		"odd level": {s.node, "read-only", "why", "Demo"},
	} {
		_, err := s.AskForMore(t.Context(), c[0], c[1], c[2], c[3])
		var invalid access.ErrInvalid
		require.True(t, errors.As(err, &invalid), "%s: %v", name, err)
	}
	_, err := s.AskForMore(t.Context(), "none", nodestate.LevelFull, "why", "Demo")
	var gone registry.ErrNodeNotFound
	require.ErrorAs(t, err, &gone)
	ask, err := s.AskForMore(t.Context(), s.node, nodestate.LevelFull, "one\n\u202etwo "+strings.Repeat("x", 500), "Demo")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(ask.Reason, "one two xxx"))
	require.Len(t, []rune(ask.Reason), 280)

	_, err = s.nodes.Revoke(t.Context(), s.node)
	require.NoError(t, err)
	_, err = s.AskForMore(t.Context(), s.node, nodestate.LevelOperate, "why", "Demo")
	var refusal access.Refusal
	require.ErrorAs(t, err, &refusal)
}
