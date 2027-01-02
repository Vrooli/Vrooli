import { create } from "@bufbuild/protobuf";
import { render, renderHook, within } from "@testing-library/react";
import { AppState, Availability, EligibilitySchema, Mode, PlanChangeResponseSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useReading } from "../hooks/useReading";
import { PackageCosts } from "../components/change/PackageCosts";
import { button, cleanup, FakeLibrary, link, renderAt, screen } from "../test-utils";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function browse(apps: number, close: () => Promise<void>) {
  const library = new FakeLibrary({ apps });
  const offer = library.apps.get("chimesail");
  if (!offer) throw new Error("missing test offer");
  offer.eligibility = create(EligibilitySchema, { state: Availability.UNVERIFIED, reason: "No verified build.", requiresDesktopWindow: true });
  vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true, viewOnly: true });
  vi.stubGlobal("desktop", { close });
  return renderAt("/app/chimesail", library);
}

it("explains the whole list on Look around without presenting any single task's prerequisite", async () => {
  const library = new FakeLibrary({ apps: 0 });
  library.apps.clear();
  vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true, viewOnly: true });
  const close = vi.fn(async () => {});
  vi.stubGlobal("desktop", { close });
  const { user } = renderAt("/welcome/look", library);
  await screen.findByRole("heading", { name: "This list is for viewing only." });
  expect(screen.getByText(/this installation cannot add or download these apps/)).toBeVisible();
  expect(screen.queryByText(/The app for this is not on this computer|protected workspace|coding agent/i)).toBeNull();
  expect(await link("See all apps")).toHaveAttribute("href", "/apps/more");
  await user.click(await button("Close this window"));
  expect(close).toHaveBeenCalledOnce();
  expect(library.granted).toEqual([]);
});

it("gives an empty desktop an exit with no app action", async () => {
  const close = vi.fn(async () => {});
  const { user, library } = browse(0, close);
  const leave = await button("Close this window");
  expect(screen.queryByRole("link", { name: "View my apps" })).toBeNull();
  expect(close).not.toHaveBeenCalled();
  leave.focus();
  await user.keyboard("{Enter}");
  expect(close).toHaveBeenCalledOnce();
  expect(library.granted).toEqual([]);
});

it("keeps a route back to installed apps", async () => {
  const { library } = browse(1, vi.fn(async () => {}));
  expect(await link("View my apps")).toHaveAttribute("href", "/apps");
  expect(screen.queryByRole("button", { name: "Close this window" })).toBeNull();
  expect(library.granted).toEqual([]);
});

it.each([true, false])("only promises a local launch when the installed app is verified (%s)", async (verified) => {
  const library = new FakeLibrary({ apps: 1 });
  const app = library.apps.get("aquila");
  if (!app) throw new Error("missing installed app");
  app.mode = Mode.WHEN_NEEDED;
  app.state = AppState.ASLEEP;
  app.eligibility = create(EligibilitySchema, {
    state: verified ? Availability.READY : Availability.UNVERIFIED,
    reason: verified ? "" : "The installed files could not be verified.",
    requiresDesktopWindow: true,
  });
  vi.stubGlobal("desktop", { openInstalledApp: vi.fn() });
  renderAt("/", library);
  await screen.findByRole("heading", { name: "Aquila, on its own." });
  expect(Boolean(screen.queryByText(/Open it here whenever/))).toBe(verified);
  expect(Boolean(screen.queryByRole("button", { name: "Open Aquila" }))).toBe(verified);
  expect(Boolean(screen.queryByText(/installed files could not be verified/))).toBe(!verified);
});

it("explains a declined window close without showing private details", async () => {
  const { user } = browse(0, async () => { throw new Error("/private/folder"); });
  await user.click(await button("Close this window"));
  expect(await screen.findByText("Use the close button on the window to leave Vrooli.")).toBeInTheDocument();
  expect(screen.queryByText(/private/)).toBeNull();
});

it("distinguishes a measured recovery from unrelated changes and still waits for review", () => {
  const costs = { id: "one", freeBytes: 30n, peakBytes: 25n, reserveBytes: 10n };
  const blocked = create(PlanChangeResponseSchema, { desktop: true, blockedSpace: [costs], blockers: ["Too little space."] });
  const fits = create(PlanChangeResponseSchema, { desktop: true, changes: [{ space: [{ ...costs, freeBytes: 40n }] }] });
  const other = create(PlanChangeResponseSchema, { desktop: true, warnings: ["A second change."] });
  const { result, rerender } = renderHook(useReading, { initialProps: blocked });
  rerender(fits);
  expect(result.current).toMatchObject({ changed: true, roomNow: true, settled: false });
  rerender(other);
  expect(result.current).toMatchObject({ changed: true, roomNow: false, settled: false });
});

it("shows the starting threshold beside the peak and explains the free reserve once per drive", () => {
  const mib = 1024n * 1024n;
  const cost = { id: "one", peakBytes: 40n * mib - 1n, reserveBytes: 1024n * mib };
  const plan = create(PlanChangeResponseSchema, { desktop: true, changes: [{ space: [cost] }, { space: [cost] }] });
  const { rerender } = render(<PackageCosts plan={plan} />);
  const summary = () => {
    const facts = screen.getByText("Added app files").closest("ul");
    if (!facts) throw new Error("Missing storage summary");
    return within(facts);
  };
  expect(summary().getByText("80 MiB")).toBeVisible();
  expect(summary().getByText("Minimum free space")).toBeVisible();
  expect(summary().getByText(`${(1104).toLocaleString()} MiB`)).toBeVisible();
  expect(screen.getByText(/1 GiB stays free as a safety margin/)).toBeVisible();
  rerender(<PackageCosts plan={create(PlanChangeResponseSchema, { desktop: true,
    changes: [{ space: [cost, { ...cost, id: "two" }] }] })} />);
  expect(summary().queryByText("Minimum free space")).toBeNull();
  expect(screen.getByText(/space needed on each drive/)).toBeVisible();
  rerender(<PackageCosts plan={create(PlanChangeResponseSchema, { desktop: true,
    changes: [{ space: [{ ...cost, retainedBytes: 7n * mib, recoveryBytes: 2n * mib }] }] })} />);
  expect(screen.getByText("Files and recovery copy").parentElement).toHaveTextContent("9 MiB");
});
