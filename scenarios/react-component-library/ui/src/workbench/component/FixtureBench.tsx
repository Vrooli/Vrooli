import { useEffect, useMemo, useState } from "react";

import { useTranslation } from "../../i18n";
import type { CatalogAsset, WorkbenchStory } from "../data";
import { Empty } from "../primitives";
import type { FixtureStatus } from "./FixtureFrame";
import { buildFixtureBench, initialPaint, type FixturePaint } from "./fixtureBench";
import { FixtureTile } from "./FixtureTile";
import { PreviewEnvironmentControls } from "./PreviewEnvironmentControls";
import {
  fixtureSurfaceFor,
  simulationFilter,
  type PreviewEnvironmentState,
} from "./previewEnvironment";
import type { FixtureChecks, SubjectBox } from "./fixtureChecks";
import {
  failingWidths,
  flagLabel,
  widthFailureText,
  type FixtureFlag,
  type FixtureRollup,
} from "./fixtureEvidence";
import { useTranslate } from "../translate";

export interface FixtureBenchProps {
  asset: CatalogAsset;
  stories: WorkbenchStory[];
  version: string;
  sourceRevision?: string;
  selectedId: string | null;
  onSelect: (story: WorkbenchStory) => void;
  overrides: Record<string, Record<string, unknown> | null>;
  reloads: Record<string, number>;
  statuses: Record<string, FixtureStatus>;
  onStatus: (storyId: string, status: FixtureStatus, message?: string) => void;
  onRetry: (storyId: string) => void;
  onMeasure?: (storyId: string, paint: FixturePaint) => void;
  onChecks?: (storyId: string, checks: FixtureChecks | null) => void;
  /** The component test rollup; fixtures it did not clear carry a quiet marker. */
  rollup?: FixtureRollup;
  /** The selected fixture's undersized touch targets, as the harness reported them. */
  targets?: readonly SubjectBox[];
  /** The environment shared with the In Context tab. */
  environment: PreviewEnvironmentState;
}

/** Only a fixture the test did not clear is marked; a passing one stays quiet. */
function flagFor(rollup: FixtureRollup | undefined, storyId: string): FixtureFlag | undefined {
  const verdict = rollup?.stories[storyId];
  return verdict === "warn" || verdict === "fail" || verdict === "unmeasured" ? verdict : undefined;
}

export function FixtureBench({
  asset,
  stories,
  version,
  sourceRevision = "",
  selectedId,
  onSelect,
  overrides,
  reloads,
  statuses,
  onStatus,
  onRetry,
  onMeasure,
  onChecks,
  rollup,
  targets,
  environment,
}: FixtureBenchProps) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const widthFlagText = (current: FixtureRollup, storyId: string): string | undefined => {
    const widths = failingWidths(current, storyId);
    return widths.length > 0 ? widthFailureText(widths, tr) : undefined;
  };
  const surface = fixtureSurfaceFor(environment.value.theme);
  const filter = simulationFilter(environment.value);
  const [showHidden, setShowHidden] = useState(false);
  const [measurements, setMeasurements] = useState<Record<string, FixturePaint>>({});
  const [messages, setMessages] = useState<Record<string, string>>({});
  const model = useMemo(() => buildFixtureBench(stories), [stories]);
  const selectedIsHidden = Boolean(
    selectedId && model.hidden.some((story) => story.id === selectedId),
  );

  useEffect(() => {
    if (selectedIsHidden) setShowHidden(true);
  }, [selectedIsHidden]);

  if (stories.length === 0) {
    return (
      <div className="wb-bench-wrap" data-testid="bench-empty">
        <Empty title={t("workbench.component.noStories", { defaultValue: "No declared stories" })}>
          {t("workbench.component.noStoriesBody", {
            defaultValue:
              "This asset has no story contract yet. Add a story before claiming it renders in isolation.",
          })}
        </Empty>
      </div>
    );
  }

  const paintFor = (story: WorkbenchStory) => measurements[story.id] ?? initialPaint(story, asset);

  const recordMeasure = (storyId: string, next: FixturePaint) => {
    setMeasurements((current) => {
      const previous = current[storyId];
      if (
        previous &&
        previous.x === next.x &&
        previous.y === next.y &&
        previous.width === next.width &&
        previous.height === next.height
      ) {
        return current;
      }
      return { ...current, [storyId]: next };
    });
    onMeasure?.(storyId, next);
  };

  const renderTile = (story: WorkbenchStory, stage = false) => (
    <FixtureTile
      key={story.id}
      asset={asset}
      story={story}
      version={version}
      sourceRevision={sourceRevision}
      selected={selectedId === story.id}
      stage={stage}
      override={overrides[story.id] ?? null}
      reloadKey={reloads[story.id] ?? 0}
      status={statuses[story.id] ?? "loading"}
      paint={paintFor(story)}
      surface={surface}
      environment={environment.value}
      filter={filter}
      measured={Boolean(measurements[story.id])}
      message={messages[story.id]}
      flag={flagFor(rollup, story.id)}
      flagText={rollup ? flagLabel(rollup, story.id, tr) : undefined}
      widthFlag={rollup ? widthFlagText(rollup, story.id) : undefined}
      targets={selectedId === story.id && environment.value.targets ? targets : undefined}
      onSelect={onSelect}
      onStatus={(storyId, status, message) => {
        setMessages((current) =>
          message ? { ...current, [storyId]: message } : { ...current, [storyId]: "" },
        );
        onStatus(storyId, status, message);
      }}
      onMeasure={recordMeasure}
      onChecks={(storyId, checks) => onChecks?.(storyId, checks)}
      onRetry={onRetry}
    />
  );

  const visibleStories = [
    ...(model.anatomy ? [model.anatomy] : []),
    ...model.groups.flatMap((group) => group.stories),
    ...(showHidden ? model.hidden : []),
  ];
  const allReady = visibleStories.every((story) => {
    const status = statuses[story.id];
    return status === "ready" || status === "applied";
  });

  return (
    <div className="wb-bench-wrap">
      <div
        className="wb-bench"
        data-fixtures-ready={allReady ? "true" : undefined}
        data-fixture-surface={surface}
      >
        <div className="wb-bench-intro">
          <p>
            {t("workbench.component.benchSummary", {
              defaultValue:
                "{{visible}} frames grouped by the question they answer. {{hidden}} redundant frames are hidden.",
              visible: model.visibleCount,
              hidden: model.hidden.length,
            })}
          </p>
          <PreviewEnvironmentControls
            environment={environment}
            autoTheme={t("workbench.environment.autoFixtures", {
              defaultValue: "Auto is the workbench's own dark surface.",
            })}
          />
        </div>

        {model.anatomy ? (
          <section className="wb-bench-section" aria-labelledby="wb-bench-anatomy">
            <div className="wb-bench-section-head">
              <h2 id="wb-bench-anatomy">
                {t("workbench.component.anatomyFrames", { defaultValue: "Anatomy" })}
              </h2>
              <p>{t("workbench.component.anatomyHint", { defaultValue: "one stable subject" })}</p>
            </div>
            <div className="wb-bench-stage">{renderTile(model.anatomy, true)}</div>
          </section>
        ) : (
          <p className="wb-bench-note" role="status">
            {t("workbench.component.noAnatomy", {
              defaultValue:
                "This contract has no anatomy frame. The axes and boundaries are below.",
            })}
          </p>
        )}

        {model.groups.map((group) => (
          <section
            key={group.id}
            className="wb-bench-section"
            aria-labelledby={`wb-bench-${group.id}`}
          >
            <div className="wb-bench-section-head">
              <h2 id={`wb-bench-${group.id}`}>{group.label}</h2>
              <p>
                {group.role === "axis"
                  ? t("workbench.component.axisHint", {
                      defaultValue: "axis · {{count}} frames · {{values}}",
                      count: group.stories.length,
                      values: group.values?.join(" / ") ?? "",
                    })
                  : t("workbench.component.boundaryHint", {
                      defaultValue: "{{count}} boundary frames",
                      count: group.stories.length,
                    })}
              </p>
            </div>
            <div className="wb-bench-grid">{group.stories.map((story) => renderTile(story))}</div>
          </section>
        ))}

        {model.hidden.length > 0 ? (
          <section className="wb-bench-hidden">
            <button
              type="button"
              className="wb-bench-toggle"
              aria-expanded={showHidden}
              onClick={() => setShowHidden((current) => !current)}
            >
              {showHidden
                ? t("workbench.component.hideRedundant", {
                    defaultValue: "Hide {{count}} redundant frames",
                    count: model.hidden.length,
                  })
                : t("workbench.component.showRedundant", {
                    defaultValue: "Show {{count}} redundant frames",
                    count: model.hidden.length,
                  })}
            </button>
            <p>
              {t("workbench.component.redundantHint", {
                defaultValue:
                  "These frames mount the same specimen and args as a frame above. They stay available so no state evidence is lost.",
              })}
            </p>
            {showHidden ? (
              <div className="wb-bench-grid is-redundant">
                {model.hidden.map((story) => renderTile(story))}
              </div>
            ) : null}
          </section>
        ) : null}
      </div>
    </div>
  );
}
