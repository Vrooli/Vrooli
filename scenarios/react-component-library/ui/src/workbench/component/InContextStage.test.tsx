import { create } from "@bufbuild/protobuf";
import { ComponentSchema } from "@vrooli/proto-types/react-component-library/v1/components/components_pb";
import { useState } from "react";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders, staticEnvironment, WithEnvironment } from "../../test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setLocale } from "../../i18n";
import type { CatalogAsset, WorkbenchStory } from "../data";
import { DEFAULT_TEMPLATE } from "../templates/library";
import { node, slotNode, type Template } from "../templates/spec";
import { InContextStage, type InContextReport } from "./InContextStage";
import { paletteScheme } from "./previewEnvironment";

const asset: CatalogAsset = create(ComponentSchema, {
  id: "asset-metric",
  libraryId: "react-component-library:MonetizationAccount",
  displayName: "MonetizationAccount",
  slug: "MonetizationAccount",
  description: "Monthly recurring revenue metric",
  version: "1.2.0",
  latestVersion: "1.2.0",
  category: "analytics",
  catalogKind: "component",
  catalogId: "analytics.monetization",
  slot: "metric",
});

const story: WorkbenchStory = {
  key: "story-1",
  id: "default",
  name: "Default",
  role: "primary",
  args: {},
  fieldsJson: "{}",
  version: "1.2.0",
  sourcePath: "library/components/MonetizationAccount/versions/1.2.0/MonetizationAccount.tsx",
  contractId: "contract-1",
};

function renderStage(overrides: Partial<Parameters<typeof InContextStage>[0]> = {}) {
  const onReport = vi.fn<(report: InContextReport) => void>();
  const utils = renderWithProviders(
    <WithEnvironment>
      {(environment) => (
        <InContextStage
          asset={asset}
          story={story}
          version="1.2.0"
          template={DEFAULT_TEMPLATE}
          templates={[
            {
              id: DEFAULT_TEMPLATE.id,
              name: DEFAULT_TEMPLATE.name,
              summary: DEFAULT_TEMPLATE.tagline,
            },
          ]}
          onTemplateChange={vi.fn()}
          device="desktop"
          onDeviceChange={vi.fn()}
          slotChoice={null}
          onSlotChoice={vi.fn()}
          onReport={onReport}
          environment={environment}
          {...overrides}
        />
      )}
    </WithEnvironment>,
  );
  return { ...utils, onReport };
}

const lastReport = (onReport: ReturnType<typeof vi.fn<(report: InContextReport) => void>>) =>
  onReport.mock.calls.at(-1)?.[0];

/** Post a harness measurement carrying `checks` as if the fixture frame sent it. */
function reportChecks(frame: HTMLIFrameElement, checks: Array<Record<string, unknown>>) {
  act(() => {
    window.dispatchEvent(
      new MessageEvent("message", {
        data: {
          type: "rcl-story-result",
          id: asset.id,
          story: "default",
          version: "1.2.0",
          renderedX: 0,
          renderedY: 0,
          renderedWidth: 120,
          renderedHeight: 40,
          fixtureChecks: {
            schema: "rcl-fixture-checks/v2",
            reading: "natural",
            subject: { width: 120, height: 40 },
            typography: null,
            checks,
          },
        },
        source: frame.contentWindow,
      }),
    );
  });
}

/**
 * jsdom has no layout, so every probe reports a zero scroll width. Declaring
 * the probe's own width as its scroll width is the minimum that makes the
 * measurement real; a zero width stays unmeasured by design.
 */
function stubProbeLayout(extraWidth = 0): () => void {
  const spy = vi.spyOn(Element.prototype, "scrollWidth", "get").mockImplementation(function (
    this: Element,
  ) {
    const probe = this instanceof HTMLElement ? this.dataset.icProbe : undefined;
    if (!probe) return 0;
    return Number(probe) + extraWidth;
  });
  return () => spy.mockRestore();
}

let restores: Array<() => void> = [];

beforeEach(async () => {
  window.localStorage.clear();
  await setLocale("en");
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("<html></html>", { status: 200 })));
});

afterEach(() => {
  for (const restore of restores) restore();
  restores = [];
  vi.unstubAllGlobals();
});

describe("InContextStage measurements", () => {
  it("mounts BottomNav at the phone viewport edge and forwards the device inset", async () => {
    renderStage({
      asset: { ...asset, libraryId: "react-component-library:BottomNav", displayName: "BottomNav" },
      device: "phone",
    });

    const dock = screen.getByTestId("in-context-device-dock");
    const frame = await within(dock).findByTestId("fixture-iframe");
    const url = new URL(frame.getAttribute("src")!);
    expect(url.searchParams.get("deviceDock")).toBe("bottom");
    expect(url.searchParams.get("safeBottom")).toBe("22");
    expect(screen.getByTestId("in-context-page")).not.toContainElement(frame);
  });

  it("announces the placement and reports measured rows", async () => {
    restores.push(stubProbeLayout());
    const { onReport } = renderStage();

    expect(screen.getByTestId("in-context-announce").textContent).toContain("Placed in");

    await act(async () => {
      await Promise.resolve();
    });

    const report = lastReport(onReport);
    expect(report).toBeDefined();
    const overflow = report?.rows.find((row) => row.id === "overflow");
    expect(overflow?.verdict).toBe("pass");
    expect(overflow?.detail).toContain("✓");
  });

  it("marks overflow unmeasured when the probe has no layout", async () => {
    const { onReport } = renderStage();
    await act(async () => {
      await Promise.resolve();
    });
    const overflow = lastReport(onReport)?.rows.find((row) => row.id === "overflow");
    expect(overflow?.verdict).toBe("unmeasured");
    expect(overflow?.detail).toContain("Measuring");
  });

  it("fails overflow when a reference width is wider than its page", async () => {
    restores.push(stubProbeLayout(12));
    const { onReport } = renderStage();
    await act(async () => {
      await Promise.resolve();
    });
    expect(lastReport(onReport)?.rows.find((row) => row.id === "overflow")?.verdict).toBe("fail");
  });

  it("renders a clear state with a next action when there is no story", () => {
    const { container } = renderStage({ story: undefined });
    expect(screen.getByText(/No story selected/i)).toBeInTheDocument();
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("applies the selected consumer token context to the component harness", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("<html></html>", { status: 200 })));
    const user = userEvent.setup();
    renderStage();

    await user.type(screen.getByRole("textbox", { name: "Consumer scenario ID" }), "personal-planner");
    await user.keyboard("{Enter}");

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    await waitFor(() => {
      const params = new URL(frame.src).searchParams;
      expect(params.get("consumer")).toBe("personal-planner");
      expect(params.get("kit")).toBe("none");
    });
  });

  it("applies page typography to the empty story slot after measurement", async () => {
    const { container } = renderStage({ story: undefined });

    await waitFor(() => {
      const emptySlot = container.querySelector<HTMLElement>(".ic-empty-slot");
      expect(emptySlot?.getAttribute("style")).toBeTruthy();
      expect(emptySlot?.style.color).toBeTruthy();
    });
  });

  it("renders a clear state when the page declares no slot", () => {
    const slotless: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-slotless",
      name: "Slotless",
      spec: node("slotless.page", "page", { pad: 28 }, [
        node("slotless.title", "text", { text: "No slot here", variant: "display" }),
      ]),
    };
    renderStage({ template: slotless });

    expect(screen.getByText(/No slot on this page/i)).toBeInTheDocument();
    expect(screen.getByTestId("in-context-announce").textContent).toContain("No slot");
  });

  it("cancels measurement work when it unmounts mid-measurement", async () => {
    restores.push(stubProbeLayout());
    const cancel = vi.spyOn(window, "cancelAnimationFrame");
    const clear = vi.spyOn(window, "clearTimeout");
    restores.push(
      () => cancel.mockRestore(),
      () => clear.mockRestore(),
    );
    const { unmount } = renderStage();

    unmount();
    await act(async () => {
      await Promise.resolve();
    });

    expect(cancel).toHaveBeenCalled();
    expect(clear).toHaveBeenCalled();
  });

  it("keeps the squint check unmeasured when Blur is on", async () => {
    restores.push(stubProbeLayout());
    const { onReport } = renderStage();
    await act(async () => {
      await Promise.resolve();
    });

    act(() => {
      screen.getByRole("button", { name: "Environment" }).click();
    });
    fireEvent.change(screen.getByRole("slider", { name: /Blur/ }), { target: { value: "4" } });
    expect(screen.getByTestId("in-context-page")).toHaveStyle({ filter: "blur(4px)" });

    const squint = lastReport(onReport)?.rows.find((row) => row.id === "squint");
    expect(squint?.verdict).toBe("unmeasured");
    expect(squint?.scored).toBe(false);
  });

  it("mirrors the page template and its overflow probes when Direction is RTL, and says text size stays on the component", async () => {
    restores.push(stubProbeLayout());
    renderStage();
    await act(async () => {
      await Promise.resolve();
    });
    const page = screen.getByTestId("in-context-page");
    expect(page).toHaveAttribute("dir", "ltr");

    act(() => {
      screen.getByRole("button", { name: "Environment" }).click();
    });
    expect(screen.getByText(/Scales the component only/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "RTL" }));

    expect(page).toHaveAttribute("dir", "rtl");
    const probes = document.querySelectorAll("[data-ic-probe]");
    expect(probes.length).toBeGreaterThan(0);
    for (const probe of probes) expect(probe).toHaveAttribute("dir", "rtl");
  });
});

describe("InContextStage slot typing", () => {
  it("warns instead of passing a slot that declares no accepted kinds", async () => {
    const open: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-open-slot",
      name: "Open slot",
      spec: node("open.page", "page", { pad: 28 }, [
        node("open.title", "text", { text: "Open", variant: "display" }),
        node("open.slot", "slot", { hint: "Anything fits", minH: 48 }),
      ]),
    };
    const { onReport } = renderStage({ template: open });
    await act(async () => {
      await Promise.resolve();
    });
    expect(lastReport(onReport)?.rows.find((row) => row.id === "slot")?.verdict).toBe("warn");
  });

  it("reports an undeclared slot as an unproven placement, in the check row rather than the panel", async () => {
    const unsupported: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-unsupported-slot",
      name: "Action only",
      spec: node("unsupported.page", "page", { pad: 28 }, [
        node("unsupported.title", "text", { text: "Action only", variant: "display" }),
        slotNode("unsupported.slot", {
          hint: "Header action",
          minH: 48,
          role: "action",
          accepts: ["button"],
        }),
      ]),
    };
    const { onReport } = renderStage({ template: unsupported });
    await act(async () => {
      await Promise.resolve();
    });

    const slot = lastReport(onReport)?.rows.find((row) => row.id === "slot");
    expect(slot).toMatchObject({ verdict: "warn", group: "placement" });
    expect(slot?.detail).toContain("metric");
    expect(screen.queryByText(/No slot on this page declares metric/i)).not.toBeInTheDocument();
  });

  it("passes a typed slot that accepts the component's kind", async () => {
    const typed: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-typed-slot",
      name: "Typed slot",
      spec: node("typed.page", "page", { pad: 28 }, [
        node("typed.title", "text", { text: "Typed", variant: "display" }),
        slotNode("typed.slot", { hint: "KPI card", minH: 48, role: "metric", accepts: ["metric"] }),
      ]),
    };
    const { onReport } = renderStage({ template: typed });
    await act(async () => {
      await Promise.resolve();
    });
    expect(lastReport(onReport)?.rows.find((row) => row.id === "slot")?.verdict).toBe("pass");
  });
});

describe("InContextStage interactions", () => {
  it("supports keyboard toggling instruments and reports their enabled state", async () => {
    const user = userEvent.setup();
    const { onReport } = renderStage();
    const guides = screen.getByRole("button", { name: "Guides" });

    await user.click(guides);
    expect(guides).toHaveAttribute("aria-pressed", "false");
    await user.keyboard(" ");
    expect(guides).toHaveAttribute("aria-pressed", "true");

    // Targets draws an overlay on the page; it is not a verdict source, so
    // switching it never changes a component-fit row.
    await user.click(screen.getByRole("button", { name: "Targets" }));
    expect(screen.getByRole("button", { name: "Targets" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
    expect(screen.queryByRole("button", { name: "Contrast" })).not.toBeInTheDocument();
    expect(lastReport(onReport)?.rows.some((row) => row.group === "fit")).toBe(false);
  });

  it("repaints the page template when the theme is chosen", async () => {
    const user = userEvent.setup();
    renderStage();
    const page = screen.getByTestId("in-context-page");
    const before = page.style.background;

    const opposite = paletteScheme(DEFAULT_TEMPLATE.palette) === "light" ? "Dark" : "Light";
    await user.click(
      within(screen.getByRole("group", { name: "Theme" })).getByRole("button", { name: opposite }),
    );

    expect(page.style.background).not.toBe(before);
    expect(screen.getByRole("button", { name: opposite }).getAttribute("aria-pressed")).toBe(
      "true",
    );
  });

  it("outlines the component's undersized targets from the harness, not from the page", async () => {
    const user = userEvent.setup();
    const { container } = renderStage();
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const outlines = () =>
      container.querySelectorAll(".ic-slot-body [data-testid='target-outlines'] .ic-mark");

    reportChecks(frame, [{ id: "touch", verdict: "warn", value: { small: 1, total: 1, min: 40 } }]);
    expect(outlines()).toHaveLength(0);

    reportChecks(frame, [
      {
        id: "touch",
        verdict: "warn",
        value: { small: 1, total: 1, min: 30, targets: [{ x: 5, y: 6, width: 30, height: 30 }] },
      },
    ]);
    await waitFor(() => expect(outlines()).toHaveLength(1));
    expect(outlines()[0]).toHaveStyle({ left: "5px", top: "6px", width: "30px", height: "30px" });

    // The toolbar toggle hides the outline; it never changes a verdict.
    await user.click(screen.getByRole("button", { name: "Targets" }));
    expect(outlines()).toHaveLength(0);
  });

  it("builds component fit from the harness verdicts, the same rows Fixtures shows", async () => {
    const { onReport } = renderStage();
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    expect(lastReport(onReport)?.rows.some((row) => row.group === "fit")).toBe(false);

    reportChecks(frame, [
      { id: "size", verdict: "pass", value: { width: 120, height: 40 } },
      { id: "touch", verdict: "warn", value: { small: 1, total: 1, min: 40 } },
      { id: "contrast", verdict: "na", reason: "no-text" },
      { id: "clip", verdict: "na", reason: "no-text" },
      { id: "contain", verdict: "pass", value: { overflowX: 0 } },
    ]);

    await waitFor(() => {
      const fit = lastReport(onReport)?.rows.filter((row) => row.group === "fit") ?? [];
      expect(fit.map((row) => `${row.id}:${row.verdict}`)).toEqual([
        "size:pass",
        "touch:warn",
        "contrast:na",
        "clip:na",
        "contain:pass",
      ]);
    });
    const rows = lastReport(onReport)?.rows ?? [];
    expect(rows.find((row) => row.id === "slot")?.group).toBe("placement");
    expect(rows.some((row) => row.id === "type")).toBe(false);
  });

  it("drops the previous version's fit rows when the version changes, until the new frame measures", async () => {
    const onReport = vi.fn<(report: InContextReport) => void>();
    function Harness() {
      const [version, setVersion] = useState("1.2.0");
      return (
        <WithEnvironment>
          {(environment) => (
            <>
              <button type="button" onClick={() => setVersion("1.3.0")}>
                next version
              </button>
              <InContextStage
                asset={asset}
                story={story}
                version={version}
                template={DEFAULT_TEMPLATE}
                templates={[]}
                onTemplateChange={vi.fn()}
                device="desktop"
                onDeviceChange={vi.fn()}
                slotChoice={null}
                onSlotChoice={vi.fn()}
                onReport={onReport}
                environment={environment}
              />
            </>
          )}
        </WithEnvironment>
      );
    }
    renderWithProviders(<Harness />);
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    reportChecks(frame, [{ id: "size", verdict: "pass", value: { width: 120, height: 40 } }]);
    await waitFor(() =>
      expect(lastReport(onReport)?.rows.some((row) => row.group === "fit")).toBe(true),
    );

    fireEvent.click(screen.getByRole("button", { name: "next version" }));

    await waitFor(() =>
      expect(lastReport(onReport)?.rows.some((row) => row.group === "fit")).toBe(false),
    );
  });

  it("lets a manually pinned slot be changed and reset to automatic placement", async () => {
    const multiSlot: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-multiple-slots",
      name: "Multiple slots",
      spec: node("multi.page", "page", { pad: 28 }, [
        node("multi.title", "text", { text: "Choose a slot", variant: "display" }),
        slotNode("multi.first", { hint: "First metric", role: "metric", accepts: ["metric"] }),
        slotNode("multi.second", { hint: "Second metric", role: "metric", accepts: ["metric"] }),
      ]),
    };
    const onSlotChoice = vi.fn();
    renderStage({ template: multiSlot, slotChoice: "multi.second", onSlotChoice });

    const choices = screen.getAllByRole("button", { name: /metric/i });
    expect(choices).toHaveLength(2);
    expect(choices[1]).toHaveAttribute("aria-pressed", "true");
    const firstChoice = choices[0];
    if (!firstChoice) throw new Error("Expected the first metric slot choice");
    await userEvent.setup().click(firstChoice);
    expect(onSlotChoice).toHaveBeenCalledWith("multi.first");

    await userEvent.setup().click(screen.getByRole("button", { name: "Reset to authored slot" }));
    expect(onSlotChoice).toHaveBeenLastCalledWith(null);
  });

  it("explains when a manually pinned slot differs from the best scoring slot", async () => {
    const multiSlot: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-manual-placement-explanation",
      name: "Multiple slots",
      spec: node("multi.page", "page", { pad: 28 }, [
        node("multi.title", "text", { text: "Choose a slot", variant: "display" }),
        slotNode("multi.first", { hint: "First metric", role: "metric", accepts: ["metric"] }),
        slotNode("multi.second", { hint: "Second metric", role: "metric", accepts: ["metric"] }),
      ]),
    };
    renderStage({ template: multiSlot, slotChoice: "multi.second" });
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByText(/Second metric was chosen by hand/i)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Second metric/i })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
  });

  it("explains when the manually pinned slot is already the best scoring slot", async () => {
    const multiSlot: Template = {
      ...DEFAULT_TEMPLATE,
      id: "test-pinned-best-placement",
      name: "Multiple slots",
      spec: node("multi.page", "page", { pad: 28 }, [
        node("multi.title", "text", { text: "Choose a slot", variant: "display" }),
        slotNode("multi.first", { hint: "First metric", role: "metric", accepts: ["metric"] }),
        slotNode("multi.second", { hint: "Second metric", role: "metric", accepts: ["metric"] }),
      ]),
    };
    renderStage({ template: multiSlot, slotChoice: "multi.first" });
    await act(async () => {
      await Promise.resolve();
    });

    expect(
      screen.getByText(/First metric is pinned by hand; it is also the best score/i),
    ).toBeInTheDocument();
  });

  it("updates the tested viewport when a width preset is selected", async () => {
    const user = userEvent.setup();
    const { onReport } = renderStage();
    const viewport = screen.getByRole("combobox", { name: "Viewport width" });

    await user.selectOptions(viewport, "320");

    expect(viewport).toHaveValue("320");
    await waitFor(() => expect(lastReport(onReport)?.viewport).toBe(320));
    expect(screen.getByText(/320 × 640/)).toBeInTheDocument();
  });

  it("follows the selected device's natural viewport after a custom width", async () => {
    const user = userEvent.setup();
    const onDeviceChange = vi.fn();
    const view = renderStage({ onDeviceChange });

    await user.selectOptions(screen.getByRole("combobox", { name: "Viewport width" }), "320");
    await user.click(screen.getByRole("button", { name: "Phone" }));
    expect(onDeviceChange).toHaveBeenCalledWith("phone");

    view.rerender(
      <InContextStage
        asset={asset}
        story={story}
        version="1.2.0"
        template={DEFAULT_TEMPLATE}
        templates={[
          {
            id: DEFAULT_TEMPLATE.id,
            name: DEFAULT_TEMPLATE.name,
            summary: DEFAULT_TEMPLATE.tagline,
          },
        ]}
        onTemplateChange={vi.fn()}
        device="phone"
        onDeviceChange={onDeviceChange}
        slotChoice={null}
        onSlotChoice={vi.fn()}
        onReport={view.onReport}
        environment={staticEnvironment()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByRole("combobox", { name: "Viewport width" })).toHaveValue("390");
    });
    expect(lastReport(view.onReport)?.device).toBe("phone");
    expect(lastReport(view.onReport)?.viewport).toBe(390);
  });

  it("shows a recoverable error when the harness request fails and retries on reload", async () => {
    const fetchMock = vi.fn().mockRejectedValue(new Error("network unavailable"));
    vi.stubGlobal("fetch", fetchMock);
    renderStage();

    expect(await screen.findByText(/The specimen could not load/i)).toBeInTheDocument();

    await userEvent.setup().click(await screen.findByRole("button", { name: "Try again" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(await screen.findByText(/The specimen could not load/i)).toBeInTheDocument();

    const reloadButtons = screen.getAllByRole("button", { name: "Reload specimen" });
    await userEvent.setup().click(reloadButtons.at(-1)!);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    expect(await screen.findByText(/The specimen could not load/i)).toBeInTheDocument();
  });

  it("explains an unavailable harness response and offers a retry", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("unavailable", { status: 503 })));
    renderStage();

    expect(await screen.findByText(/preview harness returned HTTP 503/i)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("renders an empty story slot without mounting a specimen frame", () => {
    const { container } = renderStage({ story: undefined });

    expect(container.querySelector("iframe")).toBeNull();
    expect(screen.getByText(/No story selected/i)).toBeInTheDocument();
  });
});
