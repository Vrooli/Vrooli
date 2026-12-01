import "../component.css";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ComponentPageHeader } from "../component/ComponentPageHeader";
import { ComponentPageInspector } from "../component/ComponentPageInspector";
import { useParams, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";

import { getWorkspace, WorkspaceProvenance } from "../../api/workspaces";
import { useTranslation } from "../../i18n";
import { appRoutes, workspacePath } from "../../routes";
import { assetVersion, useComponentBundle, type WorkbenchStory } from "../data";
import { cx } from "../cx";
import { AssetDataDrawer } from "../component/AssetDataDrawer";
import { ComponentPageLoadState } from "../component/ComponentPageLoadState";
import { FixtureBench } from "../component/FixtureBench";
import { InContextStage, type Device, type InContextReport } from "../component/InContextStage";
import { usePreviewEnvironment } from "../component/previewEnvironment";
import { RunTestsStatus } from "../component/RunTestsStatus";
import { useRunComponentTest } from "../component/useRunComponentTest";
import { readWorkbenchPreferences } from "../preferences";
import {
  curatedWorkspaceIdForTemplate,
  DEFAULT_COMPONENT_WORKSPACE_ID,
  workspaceTemplate,
} from "../workspaces/componentContext";
import { useWorkspaces } from "../workspaces/useWorkspaces";
import { useComponentDrawer } from "./useComponentDrawer";
import { useComponentPageEvidence } from "./useComponentPageEvidence";
import { useOpenComponentWorkspace } from "./useOpenComponentWorkspace";
import { Banner } from "../primitives";

type Mode = "fixtures" | "context";
type InspectorTab = "checks" | "props" | "usage";

export function ComponentPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const environment = usePreviewEnvironment();
  const [version, setVersion] = useState("");
  const [versionAssetId, setVersionAssetId] = useState(id);
  const selectVersion = useCallback(
    (next: string) => {
      setVersion(next);
      setVersionAssetId(id);
    },
    [id],
  );
  // A version belongs to the asset that published it. Until the reset effect
  // runs, a newly routed asset must not ask for the previous asset's version.
  const effectiveVersion = versionAssetId === id ? version : "";
  const bundle = useComponentBundle(id, effectiveVersion || undefined);

  const [mode, setMode] = useState<Mode>(
    searchParams.get("mode") === "context" ? "context" : "fixtures",
  );
  const [selectedStoryId, setSelectedStoryId] = useState<string | null>(searchParams.get("story"));
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>("checks");
  const [templateId, setTemplateId] = useState(() =>
    curatedWorkspaceIdForTemplate(searchParams.get("template") ?? DEFAULT_COMPONENT_WORKSPACE_ID),
  );
  const [device, setDevice] = useState<Device>(() => {
    const requested = searchParams.get("device");
    if (requested === "desktop" || requested === "tablet" || requested === "phone")
      return requested;
    // A desktop frame cannot be inspected on a phone without panning a clipped
    // surface. Default to the frame that matches the viewport; the device
    // switcher still lets a person choose a wider frame deliberately.
    if (typeof window !== "undefined" && window.matchMedia("(max-width: 640px)").matches) {
      return "phone";
    }
    return readWorkbenchPreferences().defaultDevice;
  });
  const [overrides, setOverrides] = useState<Record<string, Record<string, unknown> | null>>({});
  const [reloads, setReloads] = useState<Record<string, number>>({});
  const [savedSourceRevision, setSavedSourceRevision] = useState<{
    version: string;
    filePath: string;
    sha256: string;
  } | null>(null);
  const [statuses, setStatuses] = useState<
    Record<string, "loading" | "ready" | "error" | "applied">
  >({});
  const [contextReport, setContextReport] = useState<InContextReport | null>(null);
  const [contextSlot, setContextSlot] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const templateWorkspaces = useWorkspaces();
  const templateWorkspaceQuery = useQuery({
    queryKey: ["wb", "workspace", templateId],
    queryFn: async () => {
      const workspace = await getWorkspace(templateId);
      return workspace?.provenance === WorkspaceProvenance.CURATED ? workspace : null;
    },
    enabled: Boolean(templateId),
    staleTime: 30_000,
    retry: 0,
  });

  const asset = bundle.data?.asset;
  const stories = useMemo(() => bundle.data?.stories ?? [], [bundle.data?.stories]);
  const latestVersion = asset ? assetVersion(asset) : "";
  // No pinned version means the latest. Pinning it on arrival would re-key the
  // bundle query and remount every frame for no change.
  const activeVersion = effectiveVersion || latestVersion;
  const sourceRevision =
    savedSourceRevision?.version === activeVersion
      ? `${savedSourceRevision.filePath}:${savedSourceRevision.sha256}`
      : "";
  const selectedStory = stories.find((story) => story.id === selectedStoryId) ?? stories[0];
  const template = templateWorkspaceQuery.data
    ? workspaceTemplate(templateWorkspaceQuery.data, device)
    : null;
  const curatedTemplates = (templateWorkspaces.data ?? [])
    .filter((entry) => entry.provenance === WorkspaceProvenance.CURATED)
    .map((entry) => ({ id: entry.id, name: entry.name, summary: entry.summary }));
  // Keyed by the component's own id, as the Tests drawer's hook is, so the two
  // share one pending state even when the route names it by library name.
  const tests = useRunComponentTest(asset?.id ?? id, activeVersion, sourceRevision);
  const { clearError: clearWorkspaceError, ...workspace } = useOpenComponentWorkspace({
    asset,
    story: selectedStory,
    template,
    curatedWorkspace: templateWorkspaceQuery.data,
    device,
    preferredSlot: contextSlot,
  });

  // Remounting the page on an asset change is the first reset. This effect is
  // the second: it also protects the page when a host keeps the same instance.
  const previousAssetId = useRef(id);
  useEffect(() => {
    if (previousAssetId.current === id) return;
    previousAssetId.current = id;
    selectVersion("");
    setSelectedStoryId(null);
    setContextReport(null);
    setContextSlot(null);
    setOverrides({});
    setReloads({});
    setStatuses({});
    setSavedSourceRevision(null);
    clearWorkspaceError();
  }, [id, selectVersion, clearWorkspaceError]);

  useEffect(() => {
    if (!selectedStoryId && stories[0]) setSelectedStoryId(stories[0].id);
  }, [selectedStoryId, stories]);

  const {
    activeRows,
    contract,
    fitSummary,
    fixtureNames,
    measuredUnderNote,
    pageIssues,
    recordFixtureChecks,
    rollup,
    selectedTargets,
  } = useComponentPageEvidence({
    mode,
    assetId: id,
    version: activeVersion,
    stories,
    selectedStory,
    contextReport,
    experience: bundle.data?.experience,
    testReports: bundle.data?.testReports ?? [],
    partial: bundle.data?.partial ?? [],
    environment: environment.value,
  });

  const updateURL = (next: Record<string, string | undefined>) => {
    const params = new URLSearchParams(searchParams);
    for (const [key, value] of Object.entries(next)) {
      if (value) params.set(key, value);
      else params.delete(key);
    }
    setSearchParams(params, { replace: true });
  };

  const drawer = useComponentDrawer(searchParams, updateURL);

  const chooseMode = (next: Mode) => {
    setMode(next);
    updateURL({ mode: next === "context" ? "context" : undefined });
  };

  const chooseStory = (story: WorkbenchStory) => {
    setSelectedStoryId(story.id);
    updateURL({ story: story.id });
  };

  const runTests = async () => {
    // Opening the drawer after the run shows the new report; a run that failed
    // or was ignored (already running) leaves the page where it was.
    const result = await tests.run();
    if (result) drawer.show("tests", result.report.id);
  };

  const share = async () => {
    const url = `${window.location.origin}${appRoutes.preview.replace(":id", encodeURIComponent(id))}`;
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  };

  if (bundle.isLoading) {
    return <ComponentPageLoadState loading onRetry={() => void bundle.refetch()} />;
  }

  if (bundle.isError || !asset) {
    return (
      <ComponentPageLoadState
        loading={false}
        error={bundle.error}
        onRetry={() => void bundle.refetch()}
      />
    );
  }

  return (
    <div data-experience-surface="component-preview" data-testid="component-page">
      {workspace.error ? <Banner tone="red">{workspace.error}</Banner> : null}
      <ComponentPageHeader
        asset={asset}
        version={activeVersion}
        latestVersion={latestVersion}
        mode={mode}
        stories={stories}
        selectedStory={selectedStory}
        copied={copied}
        openingWorkspace={workspace.opening}
        canOpenWorkspace={Boolean(templateWorkspaceQuery.data)}
        runningTests={tests.isPending}
        evidenceStatus={contract.status}
        fitSummary={fitSummary}
        measuredUnderNote={measuredUnderNote}
        pageIssues={pageIssues}
        onShare={() => void share()}
        onOpenWorkspace={() => void workspace.open()}
        onRunTests={() => void runTests()}
        onOpenDrawer={drawer.show}
        onChooseMode={chooseMode}
        onChooseStory={chooseStory}
        onRerunStory={() => {
          if (selectedStory)
            setReloads((current) => ({
              ...current,
              [selectedStory.id]: (current[selectedStory.id] ?? 0) + 1,
            }));
        }}
        onToggleDrawer={drawer.toggle}
      />
      <div style={{ padding: "0 26px" }}>
        <RunTestsStatus error={tests.error} outcome={tests.outcome} queue={tests.queue} />
      </div>

      <div className={cx("wb-comp-layout", mode === "context" && "is-context")}>
        {mode === "fixtures" ? (
          <FixtureBench
            asset={asset}
            stories={stories}
            version={activeVersion}
            sourceRevision={sourceRevision}
            selectedId={selectedStory?.id ?? null}
            onSelect={chooseStory}
            overrides={overrides}
            reloads={reloads}
            statuses={statuses}
            onStatus={(storyId, status) =>
              setStatuses((current) => ({ ...current, [storyId]: status }))
            }
            onRetry={(storyId) =>
              setReloads((current) => ({
                ...current,
                [storyId]: (current[storyId] ?? 0) + 1,
              }))
            }
            onChecks={recordFixtureChecks}
            rollup={rollup}
            targets={selectedTargets}
            environment={environment}
          />
        ) : template ? (
          <InContextStage
            asset={asset}
            story={selectedStory}
            version={activeVersion}
            template={template}
            templates={curatedTemplates}
            onTemplateChange={(next) => {
              setTemplateId(next);
              setContextSlot(null);
              setContextReport(null);
              updateURL({ template: next });
            }}
            device={device}
            onDeviceChange={(next) => {
              setDevice(next);
              setContextSlot(null);
              updateURL({ device: next });
            }}
            slotChoice={contextSlot}
            onSlotChoice={setContextSlot}
            onReport={setContextReport}
            environment={environment}
          />
        ) : (
          <div className="wb-empty-inline" role="status">
            {templateWorkspaceQuery.isLoading
              ? t("workbench.component.loadingWorkspaceTemplate", {
                  defaultValue: "Loading curated workspace…",
                })
              : t("workbench.component.workspaceTemplateUnavailable", {
                  defaultValue:
                    "Curated workspace unavailable. The saved template reference is preserved in the URL.",
                })}
          </div>
        )}

        <ComponentPageInspector
          asset={asset}
          versionsCount={bundle.data?.versions.length ?? 0}
          mode={mode}
          selectedStory={selectedStory}
          rows={activeRows}
          rollup={rollup}
          fixtureNames={fixtureNames}
          contract={contract}
          runningTests={tests.isPending}
          inspectorTab={inspectorTab}
          setInspectorTab={setInspectorTab}
          overrides={overrides}
          setOverrides={setOverrides}
          statuses={statuses}
          template={template}
          openingWorkspace={workspace.opening}
          canOpenWorkspace={Boolean(templateWorkspaceQuery.data)}
          onOpenWorkspace={() => void workspace.open()}
          templateHref={
            templateWorkspaceQuery.data ? workspacePath(templateWorkspaceQuery.data.id) : undefined
          }
          templateName={template?.name}
          onRunTests={() => void runTests()}
          onOpenContext={() => chooseMode("context")}
          onViewCaptures={() => drawer.show("experience")}
          onSelectFixture={(storyId) => {
            const story = stories.find((entry) => entry.id === storyId);
            if (story) chooseStory(story);
          }}
        />
      </div>

      {drawer.open && bundle.data ? (
        <AssetDataDrawer
          bundle={bundle.data}
          tab={drawer.tab}
          onTab={drawer.show}
          version={activeVersion}
          // The latest is the unpinned request, so choosing it again keeps the
          // bundle (and every mounted frame) instead of re-keying the query.
          onVersion={(next) => selectVersion(next === latestVersion ? "" : next)}
          onSourceSaved={(savedVersion, filePath, sha256) =>
            setSavedSourceRevision((current) =>
              current?.version === savedVersion &&
              current.filePath === filePath &&
              current.sha256 === sha256
                ? current
                : { version: savedVersion, filePath, sha256 },
            )
          }
          selectedTestReportID={drawer.reportId}
          onSelectTestReport={drawer.selectReport}
        />
      ) : null}
    </div>
  );
}
