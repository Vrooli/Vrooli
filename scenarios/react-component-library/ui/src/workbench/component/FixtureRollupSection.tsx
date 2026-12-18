import { useTranslation } from "../../i18n";
import { useTranslate } from "../translate";
import {
  aliasContradictions,
  aliasLine,
  failingStories,
  flagLabel,
  responsiveFailures,
  responsiveLine,
  rollupLine,
  squeezeFailures,
  squeezeLine,
  stressFailures,
  stressLine,
  widthFailureText,
  type FixtureRollup,
} from "./fixtureEvidence";
import "./incontext.css";

/** Fixtures that did not pass are named so the line points at work, not just a count. */
const LISTED_FIXTURES = 4;

/**
 * The component scope of the checks: what the latest component test says about
 * every fixture of this version. It is one line, a name list only when
 * something did not pass, and one action when the test has not run or its
 * report is out of date.
 */
export function FixtureRollupSection({
  rollup,
  fixtureNames,
  running,
  onRunTests,
  onSelectFixture,
}: {
  rollup: FixtureRollup;
  fixtureNames: Record<string, string>;
  running: boolean;
  onRunTests?: () => void;
  onSelectFixture?: (storyId: string) => void;
}) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const flagged = failingStories(rollup, ["fail", "warn", "unmeasured"]);
  const shown = flagged.slice(0, LISTED_FIXTURES);
  const widthLine = responsiveLine(rollup, tr);
  const widthFailures = responsiveFailures(rollup).slice(0, LISTED_FIXTURES);
  const stressSummary = stressLine(rollup, tr);
  const stressFailing = stressFailures(rollup).slice(0, LISTED_FIXTURES);
  const squeezeSummary = squeezeLine(rollup, tr);
  const squeezeFailing = squeezeFailures(rollup).slice(0, LISTED_FIXTURES);
  const aliasSummary = aliasLine(rollup, tr);
  const aliasFailing = aliasContradictions(rollup).slice(0, LISTED_FIXTURES);

  return (
    <section
      className="ic-check-group"
      aria-label={t("workbench.component.ctxGroupAllFixtures", { defaultValue: "All fixtures" })}
    >
      <h3>{t("workbench.component.ctxGroupAllFixtures", { defaultValue: "All fixtures" })}</h3>
      <p className="ic-rollup" data-testid="fixture-rollup">
        {rollupLine(rollup, tr)}{" "}
        {(!rollup.checked || rollup.currency !== "current") && !rollup.unavailable && onRunTests ? (
          <button
            type="button"
            className="ic-inline-action"
            onClick={onRunTests}
            disabled={running}
          >
            {running
              ? t("workbench.component.running", { defaultValue: "Running…" })
              : t("workbench.component.rollupRunTests", { defaultValue: "Run tests →" })}
          </button>
        ) : null}
      </p>
      <FixtureList
        testId="fixture-rollup-list"
        total={flagged.length}
        items={shown.map((storyId) => ({
          storyId,
          tone: rollup.stories[storyId] ?? "fail",
          note: flagLabel(rollup, storyId, tr),
        }))}
        names={fixtureNames}
        onSelect={onSelectFixture}
        showMore
      />
      {widthLine ? (
        <p className="ic-rollup" data-testid="fixture-responsive">
          {widthLine}
        </p>
      ) : null}
      <FixtureList
        testId="fixture-responsive-list"
        total={widthFailures.length}
        items={widthFailures.map(({ storyId, widths }) => ({
          storyId,
          tone: "fail",
          note: widthFailureText(widths, tr),
        }))}
        names={fixtureNames}
        onSelect={onSelectFixture}
      />
      {stressSummary ? (
        <p className="ic-rollup" data-testid="fixture-stress">
          {stressSummary}
        </p>
      ) : null}
      <FixtureList
        testId="fixture-stress-list"
        total={stressFailing.length}
        items={stressFailing.map((storyId) => ({
          storyId,
          tone: "fail",
          note: t("workbench.component.stressFail", {
            defaultValue: "breaks on long unbroken text",
          }),
        }))}
        names={fixtureNames}
        onSelect={onSelectFixture}
      />
      {squeezeSummary ? (
        <p className="ic-rollup" data-testid="fixture-squeeze">
          {squeezeSummary}
        </p>
      ) : null}
      <FixtureList
        testId="fixture-squeeze-list"
        total={squeezeFailing.length}
        items={squeezeFailing.map((storyId) => ({
          storyId,
          tone: "fail",
          note: t("workbench.component.squeezeFail", {
            defaultValue: "splits words in a half-width row",
          }),
        }))}
        names={fixtureNames}
        onSelect={onSelectFixture}
      />
      {aliasSummary ? (
        <p className="ic-rollup" data-testid="fixture-alias">
          {aliasSummary}
        </p>
      ) : null}
      <FixtureList
        testId="fixture-alias-list"
        total={aliasFailing.length}
        items={aliasFailing.map((storyId) => ({
          storyId,
          tone: "fail",
          note: t("workbench.component.aliasFail", {
            defaultValue: "claims an option is the same that draws differently",
          }),
        }))}
        names={fixtureNames}
        onSelect={onSelectFixture}
      />
    </section>
  );
}

interface FixtureListItem {
  storyId: string;
  tone: string;
  note: string;
}

/** A short list of fixtures that need attention, each a button to open it, with what is wrong beside its name. */
function FixtureList({
  testId,
  items,
  total,
  names,
  onSelect,
  showMore = false,
}: {
  testId: string;
  items: FixtureListItem[];
  /** How many fixtures the list stands for, so a cut-off list can say how many it left out. */
  total: number;
  names: Record<string, string>;
  onSelect?: (storyId: string) => void;
  showMore?: boolean;
}) {
  const { t } = useTranslation();
  if (items.length === 0) return null;
  return (
    <ul className="ic-rollup-list" data-testid={testId}>
      {items.map(({ storyId, tone, note }) => (
        <li key={storyId} className={`is-${tone}`}>
          <button type="button" className="ic-inline-action" onClick={() => onSelect?.(storyId)}>
            {names[storyId] ?? storyId} <span className="ic-rollup-verdict">{note}</span>
          </button>
        </li>
      ))}
      {showMore && total > items.length ? (
        <li className="ic-rollup-more">
          {t("workbench.component.rollupMore", {
            defaultValue: "+{{count}} more",
            count: total - items.length,
          })}
        </li>
      ) : null}
    </ul>
  );
}
