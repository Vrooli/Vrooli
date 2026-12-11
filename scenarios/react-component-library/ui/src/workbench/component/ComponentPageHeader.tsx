import { Link } from "react-router-dom";
import { Layers, Play, RefreshCw, Share2, Sparkles } from "lucide-react";
import { useTranslation } from "../../i18n";
import { useTranslate } from "../translate";
import { assetAdoptions, type WorkbenchStory } from "../data";
import type { CatalogAsset } from "../../api/components";
import { appRoutes } from "../../routes";
import { evidenceStatusCopy, evidenceStatusTone, type EvidenceStatus } from "../experienceSummary";
import { verdictCount } from "../verdicts";
import { Chip, Dot, Select, Segmented, WbButton } from "../primitives";
import type { DrawerTab } from "./AssetDataDrawer";
import type { CheckSummary } from "./contextChecks";
type Mode = "fixtures" | "context";
interface Props {
  asset: CatalogAsset;
  /** The version every line on the page describes. */
  version: string;
  latestVersion: string;
  mode: Mode;
  stories: WorkbenchStory[];
  selectedStory?: WorkbenchStory;
  copied: boolean;
  openingWorkspace: boolean;
  canOpenWorkspace: boolean;
  runningTests: boolean;
  evidenceStatus: EvidenceStatus;
  fitSummary: CheckSummary;
  /** Set when the fit verdicts were measured under something other than ordinary conditions. */
  measuredUnderNote?: string;
  pageIssues: number;
  onShare: () => void;
  onOpenWorkspace: () => void;
  onRunTests: () => void;
  onOpenDrawer: (tab: DrawerTab) => void;
  onChooseMode: (mode: Mode) => void;
  onChooseStory: (story: WorkbenchStory) => void;
  onRerunStory: () => void;
  onToggleDrawer: () => void;
}
/**
 * One fit line for the selected fixture. Not-applicable checks are not
 * results, so they never appear in it; page health has its own count.
 */
function FitSummary({ summary }: { summary: CheckSummary }) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const parts: string[] = [];
  for (const verdict of ["fail", "warn", "unmeasured"] as const) {
    if (summary[verdict] > 0) parts.push(verdictCount(verdict, summary[verdict], tr));
  }
  if (summary.fail === 0 && summary.warn === 0 && summary.pass > 0) {
    parts.unshift(verdictCount("pass", summary.pass, tr));
  }
  if (parts.length === 0) {
    parts.push(t("workbench.component.noChecks", { defaultValue: "No checks" }));
  }
  // "No checks" is the absence of a result, so it gets the neutral dot, not the pass one.
  const tone =
    summary.fail > 0
      ? "fail"
      : summary.warn > 0
        ? "warn"
        : summary.pass > 0 && summary.unmeasured === 0
          ? "pass"
          : "nm";
  return (
    <span
      className="wb-fitline"
      data-testid="fit-summary"
      title={t("workbench.component.fitHint", {
        defaultValue: "This fixture, measured live by the preview harness.",
      })}
    >
      <i className={`wb-summary-dot is-${tone}`} aria-hidden />
      <b>{t("workbench.component.fit", { defaultValue: "Fit" })}</b>
      <span>{parts.join(" · ")}</span>
    </span>
  );
}

export function ComponentPageHeader({
  asset,
  version,
  latestVersion,
  mode,
  stories,
  selectedStory,
  copied,
  openingWorkspace,
  canOpenWorkspace,
  runningTests,
  evidenceStatus,
  fitSummary,
  measuredUnderNote,
  pageIssues,
  onShare,
  onOpenWorkspace,
  onRunTests,
  onOpenDrawer,
  onChooseMode,
  onChooseStory,
  onRerunStory,
  onToggleDrawer,
}: Props) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const breadcrumb = (asset.catalogId || asset.libraryId).split(".").filter(Boolean);
  const statusTone = evidenceStatusTone(evidenceStatus);
  return (
    <>
      <header className="wb-comp-head">
        <div className="wb-row" style={{ flexWrap: "wrap", gap: 6 }}>
          <Link to={appRoutes.components} className="wb-muted wb-small">
            {t("workbench.component.breadcrumbComponents", { defaultValue: "Components" })}
          </Link>
          {breadcrumb.map((part) => (
            <span key={part} className="wb-row" style={{ gap: 6 }}>
              <span className="wb-muted-2">/</span>
              <span className="wb-muted wb-small">{part}</span>
            </span>
          ))}
        </div>

        <div className="wb-comp-title-row">
          <div style={{ minWidth: 0 }}>
            <h1 className="wb-comp-title">{asset.displayName}</h1>
            <p className="wb-comp-desc">{asset.description}</p>
          </div>
          <div className="wb-actions">
            <WbButton variant="ghost" size="md" onClick={onShare}>
              <Share2 aria-hidden size={14} />
              {copied
                ? t("workbench.component.copied", { defaultValue: "Copied" })
                : t("workbench.component.share", { defaultValue: "Share" })}
            </WbButton>
            <WbButton
              variant="ghost"
              size="md"
              onClick={onOpenWorkspace}
              disabled={openingWorkspace || !canOpenWorkspace}
            >
              <Sparkles aria-hidden size={14} />
              {t("workbench.component.useInDesign", { defaultValue: "Use in design" })}
            </WbButton>
            <WbButton variant="primary" size="md" onClick={onRunTests} disabled={runningTests}>
              <Play aria-hidden size={14} />
              {runningTests
                ? t("workbench.component.running", { defaultValue: "Running…" })
                : t("workbench.component.runTests", { defaultValue: "Run tests" })}
            </WbButton>
          </div>
        </div>

        <div className="wb-comp-meta">
          <Chip tone="ice">{`v${version}`}</Chip>
          {version !== latestVersion ? (
            <Chip tone="amber">
              {t("workbench.component.notLatest", {
                defaultValue: "Latest is v{{latest}}",
                latest: latestVersion,
              })}
            </Chip>
          ) : null}
          <Chip>{asset.slot || t("workbench.component.noSlot", { defaultValue: "no slot" })}</Chip>
          <Chip>
            {t("workbench.component.direct", {
              defaultValue: "{{count}} direct",
              count: assetAdoptions(asset),
            })}
          </Chip>
          <Chip>
            {t("workbench.component.effective", {
              defaultValue: "{{count}} transitive",
              count: asset.metrics?.effectiveAdoptionCount ?? 0,
            })}
          </Chip>
          <Chip tone={statusTone}>
            <Dot tone={statusTone} />
            {evidenceStatusCopy(evidenceStatus, tr)}
          </Chip>
          <span className="wb-muted-2">·</span>
          <button type="button" className="wb-link" onClick={() => onOpenDrawer("source")}>
            {t("workbench.component.source", { defaultValue: "Source" })}
          </button>
          <button type="button" className="wb-link" onClick={() => onOpenDrawer("versions")}>
            {t("workbench.component.versions", { defaultValue: "Versions" })}
          </button>
          <button type="button" className="wb-link" onClick={() => onOpenDrawer("experience")}>
            {t("workbench.component.experience", { defaultValue: "Experience" })}
          </button>
          <button type="button" className="wb-link" onClick={() => onOpenDrawer("tests")}>
            {t("workbench.component.tests", { defaultValue: "Tests" })}
          </button>
          <button type="button" className="wb-link" onClick={() => onOpenDrawer("relationships")}>
            {t("workbench.component.relationships", { defaultValue: "Relationships" })}
          </button>
        </div>
      </header>

      <div className="wb-modebar">
        <div className="wb-row" style={{ flexWrap: "wrap" }}>
          <Segmented
            label={t("workbench.component.mode", { defaultValue: "Component mode" })}
            value={mode}
            onChange={onChooseMode}
            items={[
              {
                id: "fixtures",
                label: t("workbench.component.fixtures", { defaultValue: "Fixtures" }),
              },
              {
                id: "context",
                label: t("workbench.component.inContext", { defaultValue: "In context" }),
              },
            ]}
          />
          <Select
            aria-label={t("workbench.component.story", { defaultValue: "Story" })}
            value={selectedStory?.id ?? ""}
            onChange={(event) => {
              const story = stories.find((entry) => entry.id === event.target.value);
              if (story) onChooseStory(story);
            }}
            style={{ width: "auto", minWidth: 170 }}
          >
            {stories.length === 0 ? (
              <option value="">
                {t("workbench.component.noStory", { defaultValue: "No stories" })}
              </option>
            ) : null}
            {stories.map((story) => (
              <option key={story.id} value={story.id}>
                {story.name || story.id}
              </option>
            ))}
          </Select>
          <button type="button" className="wb-btn ghost sm" onClick={onRerunStory}>
            <RefreshCw aria-hidden size={13} />
            {t("workbench.component.reloadPreview", { defaultValue: "Reload preview" })}
          </button>
        </div>
        <div className="wb-row" style={{ flexWrap: "wrap" }}>
          <FitSummary summary={fitSummary} />
          {measuredUnderNote ? (
            <span className="wb-measured-under" data-testid="fit-measured-under">
              {measuredUnderNote}
            </span>
          ) : null}
          {pageIssues > 0 ? (
            <span
              className="wb-page-issue"
              title={t("workbench.component.pageIssueHint", {
                defaultValue: "Page health, not this component.",
              })}
            >
              <i className="wb-summary-dot is-fail" aria-hidden />
              {t("workbench.component.pageIssueCount", {
                defaultValue: "{{count}} page issues",
                count: pageIssues,
              })}
            </span>
          ) : null}
          <button type="button" className="wb-btn ghost sm" onClick={onToggleDrawer}>
            <Layers aria-hidden size={13} />
            {t("workbench.component.assetData", { defaultValue: "Asset data" })}
          </button>
        </div>
      </div>
    </>
  );
}
