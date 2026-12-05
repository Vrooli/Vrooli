import { create } from "@bufbuild/protobuf";
import { ForecastSchema, InitiativeOutlookSchema } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";
import { screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { AffectedInitiatives, InitiativeOutlook } from "./InitiativeOutlook";

const copy = strings.forecastInitiatives;
const t = i18n.getFixedT("en");
const formatValue = (value: bigint) => value.toString();
const formatMinutes = (value: bigint) => `${formatValue(value)} min`;
const older = create(InitiativeOutlookSchema, { id: "older", title: "Older project", throughDate: "2026-12-09", knownMinutes: 240n, coveredMinutes: 240n });
const newer = create(InitiativeOutlookSchema, { id: "newer", title: "Newer project", throughDate: "2026-12-07", knownMinutes: 240n, shortfallMinutes: 240n, unknownWorkCount: 1n });

describe("InitiativeOutlook", () => {
  beforeEach(async () => { await setLocale("en"); });

  it("uses each initiative's own date and the workspace total supplied by the forecast", () => {
    renderWithProviders(<InitiativeOutlook forecast={create(ForecastSchema, {
      horizonEnd: "2026-12-29", unplacedWorkMinutes: 120n, initiativeOutlooks: [older, newer],
    })} />);
    const outlook = within(screen.getByRole("region", { name: t(copy.title) }));
    expect(outlook.getByText(t(copy.priority))).toBeVisible();
    expect(outlook.getByText(t(copy.workspaceShortfall, { date: "Dec 29, 2026", minutes: "120 min" }))).toBeVisible();
    const [first, second] = outlook.getAllByRole("listitem");
    if (!first || !second) throw new Error("Expected two initiative outlooks");
    expect(within(first).getByText(t(copy.through, { date: "Dec 9, 2026" }))).toBeVisible();
    expect(within(first).getByText(t(copy.covered)).nextElementSibling).toHaveTextContent("240 min");
    expect(within(second).getByText(t(copy.through, { date: "Dec 7, 2026" }))).toBeVisible();
    expect(within(second).getByText(t(copy.shortfall)).nextElementSibling).toHaveTextContent("240 min");
    expect(within(second).getByText(t(strings.forecastWhatIf.unknownWork)).nextElementSibling).toHaveTextContent("1");
  });

  it("distinguishes changed scope and unknown demand from unchanged initiatives", () => {
    renderWithProviders(<AffectedInitiatives
      baseline={[older, newer]}
      scenario={[older, create(InitiativeOutlookSchema, { ...newer, throughDate: "2026-12-09", knownMinutes: 160n, shortfallMinutes: 160n, unknownWorkCount: 0n })]}
      day={(date) => date} minutes={formatMinutes} number={formatValue}
    />);
    expect(screen.queryByText(older.title)).not.toBeInTheDocument();
    expect(screen.getByText(t(copy.throughChange, { before: "2026-12-07", after: "2026-12-09" }))).toBeVisible();
    expect(screen.getByText(t(copy.knownChange, { before: "240 min", after: "160 min" }))).toBeVisible();
    expect(screen.getByText(t(copy.unknownChange, { before: "1", after: "0" }))).toBeVisible();
  });

  it("shows that the comparison preserved coverage when every initiative stayed the same", () => {
    renderWithProviders(<AffectedInitiatives baseline={[older]} scenario={[older]}
      day={(date) => date} minutes={formatMinutes} number={formatValue} />);
    expect(screen.getByText(t(copy.unchanged))).toBeVisible();
    expect(screen.queryByRole("listitem")).not.toBeInTheDocument();
  });

  it("labels coverage unknown on the side without an initiative outlook", () => {
    const unknown = t(strings.forecastWhatIf.unknown);
    renderWithProviders(<AffectedInitiatives baseline={[older]} scenario={[newer]}
      day={(date) => date || unknown} minutes={formatMinutes} number={formatValue} />);
    const [original, draft] = screen.getAllByRole("listitem");
    if (!original || !draft) throw new Error("Expected both sides of initiative changes");
    expect(within(original).getByText(older.title)).toBeVisible();
    expect(within(original).getByText(t(copy.coveredChange, { before: "240 min", after: unknown }))).toBeVisible();
    expect(within(draft).getByText(t(copy.shortfallChange, { before: unknown, after: "240 min" }))).toBeVisible();
  });
});
