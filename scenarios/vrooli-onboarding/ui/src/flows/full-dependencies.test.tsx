import { render } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { type FullSetupDependency, FullSetupDependencySchema } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { dependencyRequiredVersion, dependencyVersionNotice } from "../components/rules/fullSetupCopy";
import { DependenciesSummary, DependencyList } from "../components/rules/fullSetupParts";
import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, renderAt, screen, title, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const setupNotice = "These are the versions this release needs. Setup checks the tools on this computer against them.";
const filesNotice = "These are the versions this release needs. Setup will not check them.";
const pins = { go: "1.26.0", node: "22.11.0", pnpm: "10.19.0" };

type DependencyFields = { requiredBy?: string; present?: boolean; detail?: string; requiredVersion?: string };

const dependency = (name: string, fields: DependencyFields = {}): FullSetupDependency =>
  create(FullSetupDependencySchema, {
    name,
    requiredBy: fields.requiredBy ?? "profile production bootstrap tools",
    present: fields.present ?? true,
    detail: fields.detail ?? `${name} at /usr/bin/${name}`,
    requiredVersion: fields.requiredVersion ?? "",
  });

describe("exact dependency versions", () => {
  it("uses only requiredVersion and ignores prose and unpinned dependencies", () => {
    const pinned = dependency("go", { requiredVersion: "1.26.0", detail: "go version 1.26.12 at /usr/bin/go" });
    const proseOnly = dependency("node", { detail: "node 22.11.0 at /usr/bin/node" });
    const unpinned = dependency("pnpm", { detail: "pnpm 10.19.0 at /usr/bin/pnpm" });
    expect(dependencyRequiredVersion(pinned)).toBe("1.26.0");
    expect(dependencyRequiredVersion(proseOnly)).toBe("");
    expect(dependencyRequiredVersion(unpinned)).toBe("");
    expect(dependencyVersionNotice([pinned, pinned], true)).toBe(setupNotice);
    expect(dependencyVersionNotice([pinned], false)).toBe(filesNotice);
    expect(dependencyVersionNotice([proseOnly, unpinned], true)).toBe("");
  });

  it("shows version inline per row and one shared sentence when setup runs", async () => {
    const dependencies = [
      dependency("go", { requiredVersion: "1.26.0" }),
      dependency("git", { requiredVersion: "2.40.0" }),
      dependency("node", { requiredVersion: "" }),
      dependency("pnpm"),
    ];
    const { container } = render(<DependenciesSummary dependencies={dependencies} runSetup />);
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText("Needed for the everyday setup. Requires 1.26.0.")).toBeInTheDocument();
    expect(within(needs).getByText("Needed for the everyday setup. Requires 2.40.0.")).toBeInTheDocument();
    expect(within(needs).getAllByText("Found by name")).toHaveLength(2);
    expect(within(needs).getAllByText("Found")).toHaveLength(2);
    expect(within(needs).getAllByText(setupNotice)).toHaveLength(1);
    expect(within(needs).queryByText(/Checked .* by name/)).toBeNull();
    expect(within(needs).queryByText(/must download/i)).toBeNull();
    await expectNoA11yViolations(container);
  });

  it("has no download prompt when setup will not run", async () => {
    const dependencies = [dependency("go", { requiredVersion: "1.26.0" })];
    const { container } = render(<DependenciesSummary dependencies={dependencies} runSetup={false} />);
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText(filesNotice)).toBeInTheDocument();
    expect(within(needs).queryByText(/download/i)).toBeNull();
    await expectNoA11yViolations(container);
  });

  it("never claims a missing tool was found by name", async () => {
    const dependencies = [dependency("go", { requiredVersion: "1.26.0", present: false, detail: "not found on PATH" })];
    const { container } = render(<DependenciesSummary dependencies={dependencies} runSetup />);
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText("Needed for the everyday setup. Requires 1.26.0. Not found on this computer.")).toBeInTheDocument();
    expect(within(needs).getByText("Missing")).toBeInTheDocument();
    expect(within(needs).queryByText("Found by name")).toBeNull();
    expect(within(needs).queryByText(/Checked/i)).toBeNull();
    expect(within(needs).getAllByText(setupNotice)).toHaveLength(1);
    await expectNoA11yViolations(container);
  });

  it("keeps unpinned lists unchanged and leaves readiness without a repeated sentence", () => {
    const first = render(<DependenciesSummary dependencies={[dependency("go")]} runSetup />);
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText("Needed for the everyday setup.")).toBeInTheDocument();
    expect(within(needs).getByText("Found")).toBeInTheDocument();
    expect(within(needs).queryByText(/Requires|Setup checks|Found by name/)).toBeNull();
    first.unmount();

    render(<DependencyList dependencies={[dependency("go", { requiredVersion: "1.26.0" })]} showVersionNote={false} />);
    expect(screen.getAllByText("Found by name")).toHaveLength(1);
    expect(screen.queryByText(setupNotice)).toBeNull();
  });

  it("opens a collapsed transition needs list when pinned versions need attention", async () => {
    const dependencies = [dependency("go", { requiredVersion: "1.26.0" })];
    const { container } = render(<DependenciesSummary dependencies={dependencies} open={false} runSetup />);
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(needs).toHaveAttribute("open");
    expect(within(needs).getByText(setupNotice)).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });
});

describe("pinned dependency flow", () => {
  it("shows three pinned tools once on install review and no download prompt when Run Setup is off", async () => {
    const { user, library, container } = renderAt("/rules/full", {
      fullSetupSuggestedVersion: "v1.2.3",
      fullSetupDependencyVersions: pins,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText("Needed for the everyday setup. Requires 1.26.0.")).toBeInTheDocument();
    expect(within(needs).getByText("Needed for the everyday setup. Requires 22.11.0.")).toBeInTheDocument();
    expect(within(needs).getByText("Needed for the everyday setup. Requires 10.19.0.")).toBeInTheDocument();
    expect(within(needs).getAllByText("Found by name")).toHaveLength(3);
    expect(within(needs).getAllByText("Found")).toHaveLength(1);
    expect(within(needs).getAllByText(setupNotice)).toHaveLength(1);
    expect(within(needs).queryByText(/Checked .* by name/)).toBeNull();
    await expectNoA11yViolations(container);

    await user.click(screen.getByText("More choices"));
    await user.click(screen.getByLabelText("Check Vrooli after install"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    const filesNeeds = screen.getByText("What it needs").closest("details");
    if (!filesNeeds) throw new Error("Missing the files-only needs list");
    expect(within(filesNeeds).getByText(filesNotice)).toBeInTheDocument();
    expect(within(filesNeeds).queryByText(setupNotice)).toBeNull();
    expect(within(filesNeeds).queryByText(/download/i)).toBeNull();
    expect(library.fullSetup.reviews.at(-1)).toMatchObject({ runSetup: false });
    await expectNoA11yViolations(container);
  });

  it("shows the shared pinned sentence once on upgrade review without repeating it in current state", async () => {
    const { user, container } = renderAt("/rules/full", {
      fullSetup: "ready",
      fullSetupSuggestedVersion: "v1.2.3",
      fullSetupDependencyVersions: pins,
    });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.queryByText(setupNotice)).toBeNull();
    await user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    await user.click(await button("Review upgrade"));
    const heading = await screen.findByRole("heading", { name: "What will happen" });
    const plan = heading.closest("section");
    if (!plan) throw new Error("Missing the plan section");
    const needs = within(plan).getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(needs).toHaveAttribute("open");
    expect(within(needs).getByText("Needed for the developer setup. Requires 1.26.0.")).toBeInTheDocument();
    expect(within(needs).getByText("Needed for the developer setup. Requires 22.11.0.")).toBeInTheDocument();
    expect(within(needs).getByText("Needed for the developer setup. Requires 10.19.0.")).toBeInTheDocument();
    expect(within(needs).getAllByText("Found by name")).toHaveLength(3);
    expect(within(needs).getAllByText(setupNotice)).toHaveLength(1);
    expect(screen.getAllByText(setupNotice)).toHaveLength(1);
    await expectNoA11yViolations(container);
  });

  it("blocks unguided confirmation when Go is too old and clears the blocker when Run Setup is off", async () => {
    const { user, library, container } = renderAt("/rules/full", {
      fullSetupSuggestedVersion: "v1.2.3",
      fullSetupDependencyVersions: pins,
      fullSetupToolchainTooOld: true,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(await screen.findByText("Update Go separately, then check again.")).toBeInTheDocument();
    expect(screen.getByText("This release needs Go 1.26.0 or later. The selected version is Go 1.21.13.")).toBeInTheDocument();
    expect(await button("Yes, install this copy")).toBeDisabled();
    expect(library.fullSetup.confirms).toEqual([]);
    await expectNoA11yViolations(container);

    await user.click(screen.getByText("More choices"));
    await user.click(screen.getByLabelText("Check Vrooli after install"));
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.queryByText("Update Go separately, then check again.")).toBeNull();
    expect(await button("Yes, install this copy")).toBeEnabled();
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the files-only needs list");
    expect(within(needs).queryByText(/download/i)).toBeNull();
    expect(within(needs).getByText(filesNotice)).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });
});
