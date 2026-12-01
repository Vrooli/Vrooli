import { useCallback, useMemo, useRef, useState } from "react";

import type { ComponentExperience } from "../../api/components";
import type { ComponentTestReport } from "../../api/componentTests";
import type { WorkbenchStory } from "../data";
import { summarizeExperience } from "../experienceSummary";
import { issueCount, summarizeCheckRows, type ContextCheckRow } from "../component/contextChecks";
import { rollupFixtureEvidence, UNAVAILABLE_ROLLUP } from "../component/fixtureEvidence";
import { aliasRows, responsiveRows, squeezeRows, stressRows } from "../component/responsiveRows";
import {
  buildFitRows,
  smallTargetsOf,
  type FixtureChecks,
  type FixtureReading,
} from "../component/fixtureChecks";
import type { InContextReport } from "../component/InContextStage";
import type { PreviewEnvironment } from "../component/previewEnvironment";
import { useTranslate } from "../translate";

type Mode = "fixtures" | "context";

const NO_ROWS: ContextCheckRow[] = [];

/**
 * One projection from the three evidence scopes to what the header and the
 * inspector show:
 *
 *  - this fixture: the harness's live verdicts for the selected story (Fixtures)
 *    or for the story in its slot (In context), through the same row builder;
 *  - all fixtures: the rollup of the latest component test for this version;
 *  - the Experience Manager contract, as one secondary line.
 *
 * Keeping it here stops ComponentPage from owning parallel derived values.
 */
export function useComponentPageEvidence({
  mode,
  assetId,
  version,
  stories,
  selectedStory,
  contextReport,
  experience,
  testReports,
  partial,
  environment,
}: {
  mode: Mode;
  assetId: string;
  version: string;
  stories: WorkbenchStory[];
  selectedStory?: WorkbenchStory;
  contextReport: InContextReport | null;
  experience?: ComponentExperience;
  testReports: ComponentTestReport[];
  /** What the bundle failed to load; a failed read is not the same as nothing there. */
  partial: readonly string[];
  /** What the toolbar asks for; a reading measured under another environment says so. */
  environment: PreviewEnvironment;
}) {
  const translate = useTranslate();
  // Readings belong to one asset, version and story: a reading from another
  // version's frame must never describe this one.
  const [readings, setReadings] = useState<Record<string, FixtureChecks | null>>({});
  const stored = useRef(readings);
  const readingKey = useCallback(
    (storyId: string) => `${assetId}@${version}:${storyId}`,
    [assetId, version],
  );

  const experienceFailed = partial.includes("experience");
  const testsFailed = partial.includes("tests");
  const contract = useMemo(
    () => summarizeExperience(experience, { fetchFailed: experienceFailed }),
    [experience, experienceFailed],
  );
  const rollup = useMemo(
    () =>
      testsFailed
        ? UNAVAILABLE_ROLLUP
        : rollupFixtureEvidence(
            testReports,
            version,
            stories.map((story) => story.id),
          ),
    [stories, testReports, testsFailed, version],
  );
  const fixtureNames = useMemo(
    () => Object.fromEntries(stories.map((story) => [story.id, story.name || story.id])),
    [stories],
  );

  const activeKey = selectedStory ? readingKey(selectedStory.id) : "";
  const reading: FixtureReading = activeKey in readings ? readings[activeKey] : undefined;
  const selectedTargets = useMemo(() => smallTargetsOf(reading), [reading]);
  const fixtureRows = useMemo(
    () => buildFitRows(reading, translate, environment),
    [reading, translate, environment],
  );
  const contextRows = contextReport?.rows ?? NO_ROWS;
  // What the last test read at narrower widths, with long unbroken text and in a half-width row, for
  // the fixture on screen. These are persisted rows in their own groups: they
  // never join the live fit summary.
  const widthRows = useMemo(
    () =>
      selectedStory
        ? [
            ...responsiveRows(rollup, selectedStory.id, translate),
            ...stressRows(rollup, selectedStory.id, translate),
            ...squeezeRows(rollup, selectedStory.id, translate),
            ...aliasRows(rollup, selectedStory.id, translate),
          ]
        : NO_ROWS,
    [rollup, selectedStory, translate],
  );
  const baseRows = mode === "fixtures" ? fixtureRows : contextRows;
  const activeRows = useMemo(
    () => (widthRows.length > 0 ? [...baseRows, ...widthRows] : baseRows),
    [baseRows, widthRows],
  );
  const fitSummary = useMemo(() => summarizeCheckRows(activeRows, "fit"), [activeRows]);
  const pageIssues = useMemo(() => issueCount(activeRows, "page"), [activeRows]);
  const measuredUnderNote = activeRows.find((row) => row.id === "environment")?.summary;

  const recordFixtureChecks = useCallback(
    (storyId: string, checks: FixtureChecks | null) => {
      const key = readingKey(storyId);
      const current = stored.current;
      // Every frame reports on every remeasure; an unchanged reading must not
      // re-render the page, so it is compared here rather than inside setState.
      if (key in current && JSON.stringify(current[key]) === JSON.stringify(checks)) return;
      stored.current = { ...current, [key]: checks };
      setReadings(stored.current);
    },
    [readingKey],
  );

  return {
    activeRows,
    contract,
    fitSummary,
    fixtureNames,
    measuredUnderNote,
    pageIssues,
    recordFixtureChecks,
    rollup,
    selectedTargets,
  };
}
