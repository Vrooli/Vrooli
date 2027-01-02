import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setLocale } from "../../i18n";

import { renderWithProviders, staticEnvironment, WithEnvironment } from "../../test-utils";
import type { CatalogAsset, WorkbenchStory } from "../data";
import { FixtureBench } from "./FixtureBench";

vi.mock("./FixtureFrame", () => ({
  FixtureFrame: ({
    storyId,
    theme,
    environment,
    onMeasure,
  }: {
    storyId: string;
    theme?: { id: string };
    environment?: { direction: string; reduceMotion: boolean };
    onMeasure?: (paint: { x: number; y: number; width: number; height: number }) => void;
  }) => (
    <div
      data-testid={`fixture-${storyId}`}
      data-theme={theme?.id}
      data-direction={environment?.direction}
      data-reduce-motion={String(environment?.reduceMotion)}
    >
      <button type="button" onClick={() => onMeasure?.({ x: 2, y: 3, width: 80, height: 24 })}>
        Measure {storyId}
      </button>
    </div>
  ),
}));

const asset = {
  id: "asset-1",
  displayName: "IconButton",
  catalogId: "controls.icon-button",
  slot: "ui-primitive",
  assetKind: "ASSET_KIND_COMPONENT",
} as unknown as CatalogAsset;

function story(
  id: string,
  name: string,
  role: string,
  extra: Partial<WorkbenchStory> = {},
): WorkbenchStory {
  return {
    key: `1.0.0:${id}`,
    id,
    name,
    role,
    args: {},
    fieldsJson: "{}",
    version: "1.0.0",
    sourcePath: "IconButton.tsx",
    contractId: "asset@1",
    specimen: { module: "./story.tsx", export: id },
    ...extra,
  };
}

const stories: WorkbenchStory[] = [
  story("default", "Ghost, circular", "anatomy"),
  story("surface-soft", "Soft", "axis", { axis: "surface" }),
  story("danger", "Danger", "boundary"),
  story("empty", "Empty label", "boundary", {
    specimen: { module: "./story.tsx", export: "default" },
    duplicateOf: "default",
  }),
];

function renderBench(overrides: Partial<Parameters<typeof FixtureBench>[0]> = {}) {
  const onSelect = vi.fn();
  renderWithProviders(
    <FixtureBench
      asset={asset}
      stories={stories}
      version="1.0.0"
      sourceRevision="rev-a"
      selectedId="default"
      onSelect={onSelect}
      overrides={{}}
      reloads={{}}
      statuses={{}}
      onStatus={vi.fn()}
      onRetry={vi.fn()}
      environment={staticEnvironment()}
      {...overrides}
    />,
  );
  return { onSelect };
}

beforeEach(async () => {
  await setLocale("en");
});

afterEach(() => {
  cleanup();
});

describe("FixtureBench", () => {
  it("groups the anatomy, axis and boundary questions", () => {
    renderBench();
    expect(screen.getByRole("heading", { name: "Anatomy" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Surface" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Boundaries" })).toBeInTheDocument();
    expect(screen.getAllByTestId("fixture-default")).toHaveLength(1);
  });

  it("selects a frame from its header", () => {
    const { onSelect } = renderBench();
    fireEvent.click(screen.getByRole("button", { name: "Select Danger" }));
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: "danger" }));
  });

  it("reports duplicate frames without mounting them until asked", () => {
    renderBench();
    const toggle = screen.getByRole("button", { name: /Show 1 redundant frame/ });
    expect(screen.queryByTestId("fixture-empty")).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.getByTestId("fixture-empty")).toBeInTheDocument();
  });

  it("reports measured size", () => {
    renderBench();
    fireEvent.click(screen.getAllByRole("button", { name: "Measure default" })[0]!);
    expect(screen.getAllByTestId("bench-size")[0]).toHaveTextContent("80 × 24px");
  });

  it("paints every tile on the surface the shared theme chooses", () => {
    window.localStorage.clear();
    renderWithProviders(
      <WithEnvironment>
        {(environment) => (
          <FixtureBench
            asset={asset}
            stories={stories}
            version="1.0.0"
            selectedId="default"
            onSelect={vi.fn()}
            overrides={{}}
            reloads={{}}
            statuses={{}}
            onStatus={vi.fn()}
            onRetry={vi.fn()}
            environment={environment}
          />
        )}
      </WithEnvironment>,
    );
    const theme = () => screen.getAllByTestId("fixture-default")[0];
    expect(theme()).toHaveAttribute("data-theme", "workbench-dark");

    fireEvent.click(
      within(screen.getByRole("group", { name: "Theme" })).getByRole("button", { name: "Light" }),
    );
    expect(theme()).toHaveAttribute("data-theme", "workbench-light");

    fireEvent.click(
      within(screen.getByRole("group", { name: "Theme" })).getByRole("button", { name: "Auto" }),
    );
    expect(theme()).toHaveAttribute("data-theme", "workbench-dark");
    window.localStorage.clear();
  });

  it("hands the harness axes to every frame and keeps the simulation outside it", () => {
    renderBench({
      environment: staticEnvironment({
        direction: "rtl",
        reduceMotion: true,
        vision: "grayscale",
        blurPx: 4,
      }),
    });
    const frame = screen.getAllByTestId("fixture-default")[0];
    expect(frame).toHaveAttribute("data-direction", "rtl");
    expect(frame).toHaveAttribute("data-reduce-motion", "true");
    expect(frame?.parentElement).toHaveStyle({ filter: "url(#rcl-vision-grayscale) blur(4px)" });
  });

  it("offers a retry on a failed frame without waiting for the harness", () => {
    const onRetry = vi.fn();
    renderBench({ statuses: { default: "error" }, onRetry });
    expect(screen.getByRole("alert")).toHaveTextContent("did not render");
    fireEvent.click(screen.getByTestId("bench-retry"));
    expect(onRetry).toHaveBeenCalledWith("default");
  });

  it("marks only the fixtures the latest component test did not clear", () => {
    renderBench({
      rollup: {
        checked: true,
        currency: "current",
        stories: { default: "pass", "surface-soft": "warn", danger: "fail" },
        counts: { pass: 1, warn: 1, fail: 1, na: 0, unmeasured: 0 },
        total: 3,
        notInRun: [],
        responsive: {},
        stress: {},
        squeeze: {},
        alias: {},
      },
    });
    const flagOf = (id: string) =>
      document.querySelector(`[data-story-id="${id}"]`)?.querySelector(".wb-bench-flags")
        ?.textContent ?? "";
    expect(flagOf("default")).not.toMatch(/Pass|Warn|Fail/);
    expect(flagOf("surface-soft")).toMatch(/Warn/);
    expect(flagOf("danger")).toMatch(/Fail/);
  });

  it("outlines the selected fixture's undersized targets from the harness, and no other tile's", () => {
    renderBench({ targets: [{ x: 2, y: 3, width: 30, height: 30 }] });
    const outlined = (id: string) =>
      document.querySelector(`[data-story-id="${id}"] [data-testid="target-outlines"]`);
    expect(outlined("default")).not.toBeNull();
    expect(outlined("danger")).toBeNull();
  });

  it("draws no outline while the Targets instrument is off", () => {
    renderBench({
      targets: [{ x: 2, y: 3, width: 30, height: 30 }],
      environment: staticEnvironment({ targets: false }),
    });
    expect(document.querySelector('[data-testid="target-outlines"]')).toBeNull();
  });

  it("draws no outline when the harness reported no undersized target", () => {
    renderBench({ targets: [] });
    expect(document.querySelector('[data-testid="target-outlines"]')).toBeNull();
  });

  it("marks a fixture the test could not run", () => {
    renderBench({
      rollup: {
        checked: true,
        currency: "current",
        stories: { default: "pass", danger: "unmeasured" },
        counts: { pass: 1, warn: 0, fail: 0, na: 0, unmeasured: 1 },
        total: 2,
        notInRun: [],
        responsive: {},
        stress: {},
        squeeze: {},
        alias: {},
      },
    });
    const flags = document.querySelector('[data-story-id="danger"] .wb-bench-flags');
    expect(flags?.textContent).toMatch(/N\/M/);
  });

  it("marks a fixture that fails at a narrower width apart from its natural verdict", () => {
    renderBench({
      rollup: {
        checked: true,
        currency: "current",
        stories: { default: "pass", danger: "pass" },
        counts: { pass: 2, warn: 0, fail: 0, na: 0, unmeasured: 0 },
        total: 2,
        notInRun: [],
        stress: {},
        squeeze: {},
        alias: {},
        responsive: {
          danger: {
            320: { verdict: "fail", checks: [] },
            390: { verdict: "fail", checks: [] },
          },
          default: { 320: { verdict: "pass", checks: [] } },
        },
      },
    });
    const flagsOf = (id: string) =>
      document.querySelector(`[data-story-id="${id}"] .wb-bench-flags`)?.textContent ?? "";
    // Said in words, not colour; the natural verdict (pass, so unmarked) is unchanged.
    expect(flagsOf("danger")).toContain("Fails at 320, 390 px");
    expect(flagsOf("danger")).not.toMatch(/Pass|Warn/);
    expect(flagsOf("default")).not.toContain("Fails at");
  });

  it("shows no marker before any test has checked the fixtures", () => {
    renderBench();
    expect(screen.queryByTitle(/did not clear this fixture/)).not.toBeInTheDocument();
  });

  it("explains the empty state when there is no story contract", () => {
    renderBench({ stories: [] });
    expect(screen.getByTestId("bench-empty")).toHaveTextContent("No declared stories");
  });
});
