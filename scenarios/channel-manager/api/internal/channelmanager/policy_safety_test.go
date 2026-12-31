package channelmanager

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// [REQ:CHANMGR-P0-003] [REQ:CHANMGR-P0-004] Unusable platform or program
// policies must fail startup before an account can be scheduled under them.
func TestRejectUnimplementablePolicyAtStartup(t *testing.T) {
	cases := map[string]func(*Platform, *Program){
		"no ceiling":                func(p *Platform, _ *Program) { p.DailyCeiling = 0 },
		"negative delay":            func(p *Platform, _ *Program) { p.Retry.BackoffMinutes = -1 },
		"unbounded retry":           func(p *Platform, _ *Program) { p.Retry.RetryableCodes = []string{"busy"} },
		"no media limits":           func(p *Platform, _ *Program) { p.Formats = []Format{{Kind: "video", MIMETypes: []string{"video/mp4"}}} },
		"unsupported post format":   func(p *Platform, _ *Program) { p.PostTypes = []PostType{{ID: "movie", FormatKind: "unsupported"}} },
		"unknown account platform":  func(_ *Platform, p *Program) { p.PlatformID = "missing" },
		"missing provenance":        func(_ *Platform, p *Program) { p.Provenance.Sources = nil },
		"impossible phase":          func(_ *Platform, p *Program) { p.Phases[0].CountMin = 3 },
		"unknown prohibited action": func(_ *Platform, p *Program) { p.Phases[0].Forbidden = []string{"unsupported"} },
		"unbounded gate":            func(_ *Platform, p *Program) { p.Gates = []Gate{{ID: "reach", Metric: "reach", MaxRepeats: 0}} },
		"missing graduation gate":   func(_ *Platform, p *Program) { p.GraduationCriteria = []string{"gate:reach"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			valid := fixture(t)
			platform, program := valid.Platforms["x"], valid.Programs["x-warm"]
			mutate(&platform, &program)
			s, err := New([]Platform{platform}, []Program{program})
			require.Error(t, err)
			require.Nil(t, s)
		})
	}
}

func TestPolicyDirectoryMustLoadAsAUnit(t *testing.T) {
	root := t.TempDir()
	// Both directories are required, even on an installation with no programs.
	_, _, err := LoadDescriptors(root)
	require.ErrorIs(t, err, os.ErrNotExist)
	platforms := filepath.Join(root, "platforms")
	require.NoError(t, os.Mkdir(platforms, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(platforms, "x.json"), []byte(`{"id":"x"}`), 0600))
	_, _, err = LoadDescriptors(root)
	require.ErrorIs(t, err, os.ErrNotExist)
	programs := filepath.Join(root, "warming-programs")
	require.NoError(t, os.Mkdir(programs, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(programs, "bad.json"), []byte("{"), 0600))
	p, w, err := LoadDescriptors(root)
	require.ErrorContains(t, err, "bad.json")
	require.Nil(t, p)
	require.Nil(t, w)
}

func TestInvalidSpacingCannotReplaceActivePolicy(t *testing.T) {
	s := publishingAccount(t)
	valid := PortfolioPolicy{WindowMinutes: 60, MaxPostsPerWindow: 1}
	require.NoError(t, s.ConfigurePortfolioPolicy(valid))
	for _, bad := range []PortfolioPolicy{{MinimumPostGapMinutes: -1}, {WindowMinutes: 1 << 30}, {MaxPostsPerWindow: 2}} {
		require.Error(t, s.ConfigurePortfolioPolicy(bad))
		require.Equal(t, valid, s.Portfolio)
	}
}

// [REQ:CHANMGR-P0-011] A later observation cannot rewrite the threshold
// decision recorded when the gate opened.
func TestGateDecisionUsesOnlyTheDeclaredMetricAndIsStable(t *testing.T) {
	s := publishingAccount(t)
	p := s.Programs["x-warm"]
	p.Gates = []Gate{{ID: "distribution", Metric: "reach", Minimum: 50, MaxRepeats: 3}}
	s.Programs[p.ID] = p
	now := time.Now().UTC()
	for _, id := range []string{"missing", "brand"} {
		_, err := s.EvaluateGate(id, "distribution", now)
		require.Error(t, err)
	}
	require.Error(t, s.StartProgram("brand", "missing"))
	require.NoError(t, s.StartProgram("brand", p.ID))
	now = s.ProgramStartedAt["brand"].Add(time.Hour)
	_, err := s.EvaluateGate("brand", "unknown", now)
	require.Error(t, err)
	_, err = s.RecordObservation("brand", "reach", 50, now, 1, 0)
	require.NoError(t, err)
	_, err = s.RecordObservation("brand", "likes", 0, now, 1, 0)
	require.NoError(t, err)
	original, err := s.EvaluateGate("brand", "distribution", now)
	require.NoError(t, err)
	require.Equal(t, "pass", original.Outcome)
	_, err = s.RecordObservation("brand", "reach", 0, now.Add(time.Minute), 1, 0)
	require.NoError(t, err)
	replay, err := s.EvaluateGate("brand", "distribution", now.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, original, replay)
}

// [REQ:CHANMGR-P1-009] Whitespace can push the original text over the
// platform limit while the actual caption still fits.
func TestPreviewWhitespaceAndUnicodeLimits(t *testing.T) {
	s := fixture(t)
	p := s.Platforms["x"]
	p.CaptionLimit, p.TitleLimit = 3, 2
	s.Platforms["x"] = p
	input := PreviewInput{PlatformID: "x", FormatKind: "test", Caption: "    花  ", Title: "猫と犬", MediaWidth: 1, MediaHeight: 1}
	preview, err := s.PreviewRelease(input)
	require.NoError(t, err)
	require.True(t, preview.ReleaseAllowed)
	require.Equal(t, "花", preview.Caption)
	require.False(t, preview.CaptionTruncated)
	require.Equal(t, "猫と", preview.Title)
	require.True(t, preview.TitleTruncated)
	input.PostType = "unsupported"
	input.FormatKind = ""
	input.FirstComment = "pinned"
	preview, err = s.PreviewRelease(input)
	require.NoError(t, err)
	require.False(t, preview.ReleaseAllowed)
	require.Contains(t, preview.BlockingErrors, "first comments are not supported by this platform descriptor")
	input.PlatformID = "missing"
	_, err = s.PreviewRelease(input)
	require.Error(t, err)
}

func TestDispatchRequiresDueApprovedWorkAndReusesExecution(t *testing.T) {
	s := publishingAccount(t)
	ctx := t.Context()
	browser := &fakeBrowser{id: "first"}
	require.NoError(t, s.UpdateIdentity("brand", Identity{AutomationMode: "operator-gated", D009AcceptanceRef: "synthetic"}))
	require.Error(t, s.AssignAutomation("brand", "profile-a", "session", "workflow", []string{"unsupported"}, ""))
	require.NoError(t, s.AssignAutomation("brand", "profile-a", "session", "workflow", []string{"engage"}, ""))
	future, err := s.Enqueue("brand", "engage", time.Now().Add(time.Hour), 1, "")
	require.NoError(t, err)
	_, err = s.DispatchBrowser(ctx, future.ID, browser)
	require.Error(t, err)
	require.Empty(t, browser.action)
	action, err := s.Enqueue("brand", "engage", time.Now().Add(-time.Hour), 2, "")
	require.NoError(t, err)
	_, err = s.DispatchBrowser(ctx, action.ID, nil)
	require.Error(t, err)
	id, err := s.DispatchBrowser(ctx, action.ID, browser)
	require.NoError(t, err)
	require.Equal(t, "first", id)
	retry := &fakeBrowser{id: "duplicate"}
	again, err := s.DispatchBrowser(ctx, action.ID, retry)
	require.NoError(t, err)
	require.Equal(t, id, again)
	require.Empty(t, retry.action)
	require.NoError(t, s.Complete(action.ID, "verified on original post", time.Now()))
	_, err = s.DispatchBrowser(ctx, action.ID, retry)
	require.Error(t, err)
	require.Empty(t, retry.action)
}
