package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog"
	"react-component-library/internal/catalogbuild"
	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/components"
	"react-component-library/internal/componenttests"
)

type checkAssetComponentsStub struct {
	components.Service
	component components.Component
}

func (s checkAssetComponentsStub) Get(context.Context, string) (components.Component, error) {
	return s.component, nil
}

func checkAssetHandler() *handler {
	return &handler{
		checkBuild: func(string, catalogbuild.Options) (catalogbuild.Report, error) {
			return catalogbuild.Report{}, nil
		},
		checkAsset: func(context.Context, string) (components.Component, error) {
			return components.Component{ID: "component-1", LibraryID: "react-component-library:Card", LatestVersion: "2.0.0"}, nil
		},
		checkGate: func(_ context.Context, gate, assetID string) (*connect.Response[catalogv1.RunGateResponse], error) {
			return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
		},
		checkVersion: func(_ context.Context, _, version string) (components.CheckComponentVersionResult, error) {
			return components.CheckComponentVersionResult{Version: version, Passed: true, Checks: []components.ComponentVersionCheck{{Stage: "story", Verdict: "passed"}}}, nil
		},
	}
}

func TestCheckAssetReturnsStaleTestsWithoutRunningCapture(t *testing.T) {
	h := checkAssetHandler()
	var requested componenttests.Request
	h.checkTest = func(_ context.Context, got componenttests.Request) (componenttests.Report, bool, error) {
		requested = got
		return componenttests.Report{}, false, nil
	}
	var gates []string
	h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
		gates = append(gates, gate)
		return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
	}

	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: " card ", Version: "1.4.0", RunTests: true}))
	require.NoError(t, err)
	require.Equal(t, "STALE_TESTS", response.Msg.GetVerdict())
	require.Equal(t, "1.4.0", response.Msg.GetGateVersion())
	require.Equal(t, "1.4.0", response.Msg.GetResolvedVersion())
	require.Equal(t, assetCheckProfilePublish, response.Msg.GetProfile())
	require.Equal(t, componenttests.Request{ComponentID: "react-component-library:Card", Version: "1.4.0", IncludeClosure: false}, requested)
	require.Equal(t, []string{"all", "dist-resolution"}, gates)
	require.Len(t, response.Msg.Stages, 4)
	require.Equal(t, "stale", response.Msg.Stages[2].Status)
	require.Contains(t, response.Msg.Stages[2].Detail, "components test react-component-library:Card --version 1.4.0 --json")
	require.Contains(t, response.Msg.Stages[2].Detail, "BAS capture route")
	require.NotContains(t, response.Msg.Stages[2].Detail, "asset record-check")
}

func TestCheckAssetPassedReportRemovesOnlyHistoricalEvidenceFreshnessFinding(t *testing.T) {
	h := checkAssetHandler()
	h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
		findings := []*catalogv1.GateFinding{}
		if gate == "all" {
			findings = []*catalogv1.GateFinding{
				{Code: "catalog.evidence_freshness", Severity: "error", Blocking: true},
				{Code: "catalog.naming", Severity: "warning"},
			}
		}
		return connect.NewResponse(&catalogv1.RunGateResponse{Findings: findings}), nil
	}
	h.checkTest = func(ctx context.Context, request componenttests.Request) (componenttests.Report, bool, error) {
		require.Equal(t, assetCheckProfilePublish, ctx.Value(assetCheckProfileContextKey{}))
		require.Equal(t, "2.0.0", request.Version)
		return componenttests.Report{ID: "report-1", SourceRevision: "rev-1", Verdict: componenttests.VerdictPassed}, true, nil
	}

	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "PUBLISHABLE", response.Msg.GetVerdict())
	require.Empty(t, response.Msg.GetGateVersion())
	require.Equal(t, "2.0.0", response.Msg.GetResolvedVersion())
	require.Equal(t, "report-1", response.Msg.GetReusedReportId())
	require.Equal(t, "rev-1", response.Msg.GetSourceRevision())
	require.Len(t, response.Msg.GetFindings(), 1)
	require.Equal(t, "catalog.naming", response.Msg.GetFindings()[0].GetCode())
	require.Equal(t, "passed", response.Msg.GetStages()[1].GetStatus())
}

func TestCheckAssetSurfacesComponentTestFailureAndPackageGateFailure(t *testing.T) {
	t.Run("component test failure blocks", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
			return componenttests.Report{ID: "failed", Verdict: componenttests.VerdictFailed}, true, nil
		}
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
		require.NoError(t, err)
		require.Equal(t, "BLOCKED", response.Msg.GetVerdict())
		require.Equal(t, "blocked", response.Msg.GetStages()[2].GetStatus())
	})

	t.Run("package gate failure is a fault response", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
			return componenttests.Report{ID: "passed", Verdict: componenttests.VerdictPassed}, true, nil
		}
		h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
			if gate == "dist-resolution" {
				return nil, errors.New("package metadata unavailable")
			}
			return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
		}
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
		// Gate execution failures are represented as FAULT verdicts so callers
		// receive stage diagnostics along with the successful RPC response.
		require.NoError(t, err)
		require.Equal(t, "FAULT", response.Msg.GetVerdict())
		require.Equal(t, "fault", response.Msg.GetStages()[3].GetStatus())
	})
}

func TestCheckAssetRejectsMissingIdentityAndUnknownProfile(t *testing.T) {
	h := checkAssetHandler()
	_, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Profile: "preview"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// Another asset's stale projection (for example a sibling published since the
// last full build left the package export map behind) is that asset's finding.
// The generator stage must judge only the asset being checked.
func TestCheckAssetGeneratorStageIsScopedToTheAssetItChecks(t *testing.T) {
	h := checkAssetHandler()
	h.checkAsset = func(context.Context, string) (components.Component, error) {
		return components.Component{ID: "component-1", LibraryID: "react-component-library:Card", Slug: "Card", LatestVersion: "2.0.0"}, nil
	}
	var got catalogbuild.Options
	h.checkBuild = func(_ string, options catalogbuild.Options) (catalogbuild.Report, error) {
		got = options
		return catalogbuild.Report{}, nil
	}
	_, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, catalogbuild.Options{Check: true, Assets: []string{"Card"}}, got)
}

func TestCheckAssetReportsCatalogBuildFailureWithoutRunningGates(t *testing.T) {
	h := checkAssetHandler()
	h.checkBuild = func(string, catalogbuild.Options) (catalogbuild.Report, error) {
		return catalogbuild.Report{}, errors.New("generated catalog is stale")
	}
	gateCalls := 0
	h.checkGate = func(context.Context, string, string) (*connect.Response[catalogv1.RunGateResponse], error) {
		gateCalls++
		return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
	}

	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "STALE_CATALOG", response.Msg.GetVerdict())
	require.Equal(t, "stale", response.Msg.GetStages()[0].GetStatus())
	require.Zero(t, gateCalls, "catalog gates must not run against stale generated output")
}

func TestCheckAssetMissingComponentFaultsUnlessGateFindingsAlreadyBlock(t *testing.T) {
	t.Run("unblocked asset lookup failure faults", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkAsset = func(context.Context, string) (components.Component, error) {
			return components.Component{}, errors.New("asset is not indexed")
		}
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "missing"}))
		require.NoError(t, err)
		require.Equal(t, "FAULT", response.Msg.GetVerdict())
		require.Equal(t, "fault", response.Msg.GetStages()[2].GetStatus())
	})

	t.Run("blocking gate finding skips unnecessary component lookup", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkAsset = func(context.Context, string) (components.Component, error) {
			return components.Component{}, errors.New("asset is not indexed")
		}
		h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
			return componenttests.Report{}, false, nil
		}
		var gates []string
		h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
			gates = append(gates, gate)
			findings := []*catalogv1.GateFinding(nil)
			if gate == "all" {
				findings = append(findings, &catalogv1.GateFinding{Code: "catalog.invalid_asset", Severity: "error", Blocking: true})
			}
			return connect.NewResponse(&catalogv1.RunGateResponse{Findings: findings}), nil
		}
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "missing"}))
		require.NoError(t, err)
		require.Equal(t, "BLOCKED", response.Msg.GetVerdict())
		require.Equal(t, "skipped", response.Msg.GetStages()[2].GetStatus())
		require.Equal(t, []string{"all", "dist-resolution"}, gates)
	})
}

func TestCheckAssetHandlesHookPackageVerdictWithoutBrowserReport(t *testing.T) {
	for _, tc := range []struct {
		name            string
		allFindings     []*catalogv1.GateFinding
		packageFindings []*catalogv1.GateFinding
		packageErr      error
		wantVerdict     string
		wantPackage     string
	}{
		{name: "warning findings remain publishable", allFindings: []*catalogv1.GateFinding{{Code: "catalog.naming", Severity: "warning"}}, packageFindings: []*catalogv1.GateFinding{{Code: "catalog.package_notice", Severity: "warning"}}, wantVerdict: "PUBLISHABLE", wantPackage: "passed"},
		{name: "package runner failure is explicit", packageErr: errors.New("package gate unavailable"), wantVerdict: "FAULT", wantPackage: "fault"},
		{name: "package error keeps hook blocked", allFindings: []*catalogv1.GateFinding{{Code: "catalog.hook_invalid", Severity: "error"}}, packageFindings: []*catalogv1.GateFinding{{Code: "catalog.package_invalid", Severity: "error"}}, wantVerdict: "BLOCKED", wantPackage: "blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := checkAssetHandler()
			h.checkAsset = func(context.Context, string) (components.Component, error) {
				return components.Component{ID: "hook-1", LibraryID: "react-component-library:useOverlaySurface", LatestVersion: "1.0.0", AssetKind: components.AssetKindHook}, nil
			}
			h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
				t.Fatal("hook checks must not request a browser report")
				return componenttests.Report{}, false, nil
			}
			var gateCalls []string
			h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
				gateCalls = append(gateCalls, gate)
				if gate == "dist-resolution" {
					if tc.packageErr != nil {
						return nil, tc.packageErr
					}
					return connect.NewResponse(&catalogv1.RunGateResponse{Findings: tc.packageFindings}), nil
				}
				return connect.NewResponse(&catalogv1.RunGateResponse{Findings: tc.allFindings}), nil
			}

			response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "useOverlaySurface"}))
			require.NoError(t, err)
			require.Equal(t, tc.wantVerdict, response.Msg.GetVerdict())
			require.Equal(t, "n/a", response.Msg.GetStages()[2].GetStatus())
			require.Equal(t, tc.wantPackage, response.Msg.GetStages()[3].GetStatus())
			require.Equal(t, []string{"all", "dist-resolution"}, gateCalls)
		})
	}
}

func TestCheckAssetTestServiceFailureReturnsFaultStage(t *testing.T) {
	h := checkAssetHandler()
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{}, false, errors.New("report store unavailable")
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "FAULT", response.Msg.GetVerdict())
	require.Equal(t, "fault", response.Msg.GetStages()[2].GetStatus())
	require.Contains(t, response.Msg.GetStages()[2].GetDetail(), "report store unavailable")
}

func TestCheckAssetGateRunnerFailureReturnsGateFaultStage(t *testing.T) {
	h := checkAssetHandler()
	h.checkGate = func(context.Context, string, string) (*connect.Response[catalogv1.RunGateResponse], error) {
		return nil, errors.New("catalog gate runner unavailable")
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "FAULT", response.Msg.GetVerdict())
	require.Equal(t, "fault", response.Msg.GetStages()[1].GetStatus())
	require.Contains(t, response.Msg.GetStages()[1].GetDetail(), "catalog gate runner unavailable")
}

func TestCheckAssetFaultsWhenCleanAssetHasNoComponentTestReader(t *testing.T) {
	h := checkAssetHandler()
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "FAULT", response.Msg.GetVerdict())
	require.Equal(t, "fault", response.Msg.GetStages()[2].GetStatus())
	require.Contains(t, response.Msg.GetStages()[2].GetDetail(), "component-test service is not configured")
}

func TestCheckAssetTreatsErrorSeverityAsBlockingRegardlessOfCase(t *testing.T) {
	h := checkAssetHandler()
	h.checkGate = func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
		if gate == "all" {
			return connect.NewResponse(&catalogv1.RunGateResponse{Findings: []*catalogv1.GateFinding{{Code: "catalog.policy", Severity: "ERROR"}, {Code: "catalog.unclassified"}}}), nil
		}
		return connect.NewResponse(&catalogv1.RunGateResponse{Findings: []*catalogv1.GateFinding{{Code: "catalog.package", Severity: "Error"}, {Code: "catalog.package_unclassified"}}}), nil
	}
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{ID: "passed", Verdict: componenttests.VerdictPassed}, true, nil
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "BLOCKED", response.Msg.GetVerdict())
	require.Equal(t, "blocked", response.Msg.GetStages()[1].GetStatus())
	require.Equal(t, "blocked", response.Msg.GetStages()[3].GetStatus())
}

func TestCheckAssetEditProfilePinsRequestedVersion(t *testing.T) {
	h := checkAssetHandler()
	h.checkAsset = func(ctx context.Context, _ string) (components.Component, error) {
		require.Equal(t, assetCheckProfileEdit, ctx.Value(assetCheckProfileContextKey{}))
		return components.Component{ID: "component-1", LibraryID: "react-component-library:Card", LatestVersion: "2.0.0"}, nil
	}
	h.checkTest = func(ctx context.Context, request componenttests.Request) (componenttests.Report, bool, error) {
		require.Equal(t, assetCheckProfileEdit, ctx.Value(assetCheckProfileContextKey{}))
		require.Equal(t, "1.3.0", ctx.Value(assetCheckVersionContextKey{}))
		require.Equal(t, "1.3.0", request.Version)
		return componenttests.Report{ID: "edit-report", SourceRevision: "rev-edit", Verdict: componenttests.VerdictPassed}, true, nil
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Profile: assetCheckProfileEdit, Version: "1.3.0"}))
	require.NoError(t, err)
	require.Equal(t, "PUBLISHABLE", response.Msg.GetVerdict())
	require.Equal(t, "edit-report", response.Msg.GetReusedReportId())
}

func TestCheckAssetBlockingGateFindingSurfacesPackageGateFaultWhenTestServiceIsAbsent(t *testing.T) {
	h := &handler{
		repoRoot:   t.TempDir(),
		checkBuild: func(string, catalogbuild.Options) (catalogbuild.Report, error) { return catalogbuild.Report{}, nil },
		checkGate: func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
			if gate == "all" {
				return connect.NewResponse(&catalogv1.RunGateResponse{Findings: []*catalogv1.GateFinding{{Code: "catalog.invalid", Severity: "error", Blocking: true}}}), nil
			}
			t.Fatalf("unexpected injected gate %q", gate)
			return nil, nil
		},
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card"}))
	require.NoError(t, err)
	require.Equal(t, "FAULT", response.Msg.GetVerdict())
	require.Equal(t, "skipped", response.Msg.GetStages()[2].GetStatus())
	require.Equal(t, "fault", response.Msg.GetStages()[3].GetStatus())
	require.Contains(t, response.Msg.GetStages()[3].GetDetail(), "load catalog gate definitions")
}

func TestCheckAssetBlockingGateStillRunsPackageGateWithoutTestService(t *testing.T) {
	h := &handler{
		repoRoot:   catalogTestRepoRoot(t),
		checkBuild: func(string, catalogbuild.Options) (catalogbuild.Report, error) { return catalogbuild.Report{}, nil },
		checkGate: func(_ context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
			require.Equal(t, "all", gate)
			return connect.NewResponse(&catalogv1.RunGateResponse{Findings: []*catalogv1.GateFinding{{Code: "catalog.invalid", Severity: "error", Blocking: true}}}), nil
		},
	}
	response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "react-component-library:NotificationBadge"}))
	require.NoError(t, err)
	require.Equal(t, "BLOCKED", response.Msg.GetVerdict())
	require.Equal(t, "skipped", response.Msg.GetStages()[2].GetStatus())
	require.Equal(t, "passed", response.Msg.GetStages()[3].GetStatus())
	require.Contains(t, response.Msg.GetStages()[3].GetDetail(), "package finding(s)")
}

func TestCheckAssetReusesClonedCacheForCurrentPublishedRevision(t *testing.T) {
	assets := checkAssetComponentsStub{component: components.Component{
		ID: "notification-badge", CatalogID: "components.notification-badge", LibraryID: "react-component-library:NotificationBadge", LatestVersion: "1.0.5",
	}}
	buildCalls, gateCalls, testCalls, preflightCalls := 0, 0, 0, 0
	h := &handler{
		repoRoot: catalogTestRepoRoot(t), assets: assets, checkCache: map[string]*catalogv1.CheckAssetResponse{},
		checkVersion: func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
			preflightCalls++
			return components.CheckComponentVersionResult{Passed: true}, nil
		},
		checkBuild: func(string, catalogbuild.Options) (catalogbuild.Report, error) {
			buildCalls++
			return catalogbuild.Report{}, nil
		},
		checkGate: func(context.Context, string, string) (*connect.Response[catalogv1.RunGateResponse], error) {
			gateCalls++
			return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
		},
		checkTest: func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
			testCalls++
			return componenttests.Report{ID: "report-1", SourceRevision: "revision-1", Verdict: componenttests.VerdictPassed}, true, nil
		},
	}
	revision, err := catalogcoverage.CurrentRevisionForVersion(h.repoRoot, assets.component.LibraryID, assets.component.LatestVersion)
	require.NoError(t, err)
	staleKey := assets.component.LibraryID + "@" + assets.component.LatestVersion + "#" + revision + "#profile=" + assetCheckProfilePublish
	h.checkCache[staleKey] = &catalogv1.CheckAssetResponse{AssetId: "components.notification-badge", Verdict: "STALE_TESTS"}
	request := connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "components.notification-badge", Version: assets.component.LatestVersion})
	first, err := h.CheckAsset(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "PUBLISHABLE", first.Msg.GetVerdict())
	first.Msg.Verdict = "mutated-by-caller"
	second, err := h.CheckAsset(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "PUBLISHABLE", second.Msg.GetVerdict(), "cache responses must not alias a caller-mutated response")
	require.Equal(t, 1, buildCalls)
	require.Equal(t, 2, gateCalls)
	require.Equal(t, 1, testCalls)
	require.Zero(t, preflightCalls, "a released version has no publish preflight, so serving its cache asks nothing")

	h.checkGate = func(ctx context.Context, name, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
		require.Nil(t, ctx.Value(assetCheckVersionContextKey{}))
		result := &catalogv1.RunGateResponse{}
		if name == "all" {
			result.Findings = []*catalogv1.GateFinding{{Code: "catalog.sibling_issue", Severity: "error", Blocking: true}}
		}
		return connect.NewResponse(result), nil
	}
	unpinned := connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "components.notification-badge"})
	third, err := h.CheckAsset(context.Background(), unpinned)
	require.NoError(t, err)
	require.Equal(t, "BLOCKED", third.Msg.GetVerdict())
	require.Equal(t, 2, buildCalls, "the unpinned check must bypass the pinned verdict")
	fourth, err := h.CheckAsset(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "PUBLISHABLE", fourth.Msg.GetVerdict(), "an unpinned result must not replace the pinned verdict")
}

// The experience contract and the dependency closure sit outside a version's
// revision, so the publish preflight can start refusing a draft whose cached
// verdict is still PUBLISHABLE: the cache must not keep saying so. A released
// version has no preflight to ask.
func TestCachedPublishableHoldsOnlyWhileThePreflightStillAccepts(t *testing.T) {
	draft := components.Component{ID: "card", LibraryID: "react-component-library:Card", LatestVersion: "2.0.0", DraftVersion: "2.0.1-draft.1"}
	publishable := &catalogv1.CheckAssetResponse{Verdict: "PUBLISHABLE"}
	calls := 0
	h := &handler{checkVersion: func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
		calls++
		return components.CheckComponentVersionResult{Passed: true}, nil
	}}
	require.True(t, h.cachedCheckStillHolds(context.Background(), publishable, draft, "2.0.1-draft.1"))
	require.Equal(t, 1, calls)

	h.checkVersion = func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
		return components.CheckComponentVersionResult{Passed: false}, nil
	}
	require.False(t, h.cachedCheckStillHolds(context.Background(), publishable, draft, "2.0.1-draft.1"), "a draft the preflight now refuses is not PUBLISHABLE whatever was cached")
	h.checkVersion = func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
		return components.CheckComponentVersionResult{}, errors.New("source store unavailable")
	}
	require.False(t, h.cachedCheckStillHolds(context.Background(), publishable, draft, "2.0.1-draft.1"), "a preflight that cannot run is a refusal")

	require.True(t, h.cachedCheckStillHolds(context.Background(), publishable, draft, "2.0.0"), "a released version has no preflight")
	require.True(t, h.cachedCheckStillHolds(context.Background(), &catalogv1.CheckAssetResponse{Verdict: "BLOCKED"}, draft, "2.0.1-draft.1"), "only PUBLISHABLE needs the preflight's agreement")
}

// PUBLISHABLE means draft-publish will accept the version: the publish preflight
// (`components check`) runs inside asset check as itself, and each check it
// refuses is a blocking finding under the same verdict.
func TestCheckAssetPublishableMeansThePublishPreflightAccepts(t *testing.T) {
	draftCardComponent := func(context.Context, string) (components.Component, error) {
		return components.Component{ID: "component-1", LibraryID: "react-component-library:Card", LatestVersion: "2.0.0", DraftVersion: "2.1.0-draft.1"}, nil
	}
	passingTest := func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{ID: "report-1", Verdict: componenttests.VerdictPassed}, true, nil
	}
	refusing := func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
		return components.CheckComponentVersionResult{Passed: false, Checks: []components.ComponentVersionCheck{
			{Stage: "source", Verdict: "passed"},
			{Stage: "story", Verdict: "failed", Message: `story coverage missing enum value "danger" for prop "tone"`, Remediation: "add a story"},
			{Stage: "story-retirement", Verdict: "failed", Message: "stories 1.0.0 carried are gone", Remediation: "retire them"},
			{Stage: "experience-contract", Verdict: "failed", Message: "state id loading is not in story.json", Remediation: "align the states"},
		}}, nil
	}
	for name, test := range map[string]struct {
		preflight func(context.Context, string, string) (components.CheckComponentVersionResult, error)
		verdict   string
		refused   []string
	}{
		"accepting preflight": {checkAssetHandler().checkVersion, "PUBLISHABLE", nil},
		"refusing preflight":  {refusing, "BLOCKED", []string{"catalog.preflight.story", "catalog.preflight.story-retirement", "catalog.preflight.experience-contract"}},
		"preflight fails to run": {func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
			return components.CheckComponentVersionResult{}, errors.New("source store unavailable")
		}, "FAULT", nil},
	} {
		h := checkAssetHandler()
		h.checkAsset = draftCardComponent
		h.checkTest = passingTest
		h.checkVersion = test.preflight
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Version: "2.1.0-draft.1"}))
		require.NoError(t, err, name)
		require.Equal(t, test.verdict, response.Msg.GetVerdict(), name)
		var codes []string
		for _, finding := range response.Msg.GetFindings() {
			if strings.HasPrefix(finding.GetCode(), "catalog.preflight.") {
				require.True(t, finding.GetBlocking(), name)
				require.Contains(t, finding.GetMessage(), "react-component-library:Card@2.1.0-draft.1", name)
				codes = append(codes, finding.GetCode())
			}
		}
		require.Equal(t, test.refused, codes, name)
		last := response.Msg.GetStages()[len(response.Msg.GetStages())-1]
		require.Equal(t, "preflight", last.GetName(), name)
	}

	t.Run("a handler with no authoring service cannot call a draft publishable", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkAsset = draftCardComponent
		h.checkVersion = nil
		h.checkTest = passingTest
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Version: "2.1.0-draft.1"}))
		require.NoError(t, err)
		require.Equal(t, "FAULT", response.Msg.GetVerdict())
	})

	t.Run("a hook is held to the same preflight", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkAsset = func(context.Context, string) (components.Component, error) {
			return components.Component{ID: "hook-1", LibraryID: "react-component-library:useThing", AssetKind: components.AssetKindHook, LatestVersion: "1.0.0", DraftVersion: "1.0.1-draft.1"}, nil
		}
		h.checkTest = passingTest
		h.checkVersion = refusing
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "use-thing", Version: "1.0.1-draft.1"}))
		require.NoError(t, err)
		require.Equal(t, "BLOCKED", response.Msg.GetVerdict())
	})

	t.Run("a released version has no preflight and keeps the verdict its gates and tests give it", func(t *testing.T) {
		h := checkAssetHandler()
		h.checkAsset = draftCardComponent
		h.checkTest = passingTest
		h.checkVersion = func(context.Context, string, string) (components.CheckComponentVersionResult, error) {
			t.Fatal("draft-publish is never asked about a released version")
			return components.CheckComponentVersionResult{}, nil
		}
		response, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Version: "2.0.0"}))
		require.NoError(t, err)
		require.Equal(t, "PUBLISHABLE", response.Msg.GetVerdict())
		last := response.Msg.GetStages()[len(response.Msg.GetStages())-1]
		require.Equal(t, "preflight", last.GetName())
		require.Equal(t, "n/a", last.GetStatus())
	})
}

// The version the gates are scoped to is the version the caller asked about, in
// either profile; only the edit profile also pins an unspecified version.
func TestCheckAssetPinsGatesToTheVersionItWasAskedAbout(t *testing.T) {
	cases := []struct {
		name, profile, version, want string
	}{
		{"publish with a version pins that version", assetCheckProfilePublish, "2.1.0-draft.1", "2.1.0-draft.1"},
		{"edit with a version pins that version", assetCheckProfileEdit, "2.1.0-draft.1", "2.1.0-draft.1"},
		{"edit without a version pins the latest release", assetCheckProfileEdit, "", "2.0.0"},
		{"publish without a version stays unpinned", assetCheckProfilePublish, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := checkAssetHandler()
			pinned := "unset"
			h.checkGate = func(ctx context.Context, gate, _ string) (*connect.Response[catalogv1.RunGateResponse], error) {
				if gate == "all" {
					pinned, _ = ctx.Value(assetCheckVersionContextKey{}).(string)
				}
				return connect.NewResponse(&catalogv1.RunGateResponse{}), nil
			}
			h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
				return componenttests.Report{ID: "r", Verdict: componenttests.VerdictPassed}, true, nil
			}
			_, err := h.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: "card", Profile: tc.profile, Version: tc.version}))
			require.NoError(t, err)
			require.Equal(t, tc.want, pinned)
		})
	}
}
