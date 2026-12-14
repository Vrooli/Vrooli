import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  AreaRunProgressSchema,
  DeskMovementSchema,
  ReadAreaEvidenceResponseSchema,
  ReleaseAreaSchema,
  ReleaseDeskSchema,
  ReleaseHandoffSchema,
  type ReleaseDesk,
} from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import * as api from "./api";
import { copyText } from "../../lib/clipboard";
import { CHOOSE_DESK, ReleaseDeskWorkspace } from "./ReleaseDeskWorkspace";
import { renderHookWithQueryClient } from "../../test-utils/render";
import { deskKey, useReleaseDesk } from "./useReleaseDesk";
import { citedAreas, runSteps } from "./model";
import { mergeThemes, moveArea, reorder } from "./ThemesTab";

vi.mock("./api", async (load) => {
  const actual = await load<typeof import("./api")>();
  const mocked = Object.fromEntries(Object.entries(actual).map(([name, value]) => [name, typeof value === "function" && !["isConflict", "errorMessage", "requestKey"].includes(name) ? vi.fn() : value]));
  return mocked;
});
vi.mock("../../lib/clipboard", () => ({ copyText: vi.fn() }));
vi.mock("../../lib/hooks", () => ({
  useBranches: () => ({ data: { current: "agi", locals: [{ name: "agi" }, { name: "master" }, { name: "feature" }], remotes: [], timestamp: "" } }),
}));

const ref = { repositoryId: "7", deskId: "desk-1" };

type DeskInit = MessageInitShape<typeof ReleaseDeskSchema>;

function desk(overrides: DeskInit = {}): ReleaseDesk {
  const base: DeskInit = {
    id: "desk-1",
    repositoryId: "7",
    revision: 4n,
    base: { ref: "master", commit: "aaaaaaaaaaaa", version: "v3.2.0" },
    head: { ref: "agi", commit: "bbbbbbbbbbbb" },
    mergeState: "fast_forward",
    totals: { commits: 2370, areas: 3, newAreas: 1, changedAreas: 1, removedAreas: 1, filesChanged: 400, commitsWithoutDescription: 1944 },
    pinnedAt: "2026-12-01T14:02:00Z",
    areas: [
      { key: "scenarios/research-desk", label: "scenarios/research-desk", kind: "scenario", change: "new", summaryState: "none", impact: 900n },
      { key: "scenarios/agent-manager", label: "scenarios/agent-manager", kind: "scenario", change: "changed", summaryState: "none", impact: 500n, highlighted: true },
      { key: "scenarios/gone", label: "scenarios/gone", kind: "scenario", change: "removed", summaryState: "none", impact: 10n },
    ],
    run: { snapshot: { state: "succeeded", detail: "3 areas · 2370 commits · built in 1.2 s" } },
    styleExamples: [{ version: "v3.2.0", source: "PR #309" }],
  };
  // Overrides replace whole top-level fields, which is all these tests need.
  return create(ReleaseDeskSchema, { ...base, ...overrides } as DeskInit);
}

function drafted(): ReleaseDesk {
  return desk({
    run: { snapshot: { state: "succeeded" }, areas: create(AreaRunProgressSchema, { state: "succeeded", total: 3, succeeded: 3 }), themes: { state: "succeeded" }, draft: { state: "succeeded" } },
    themes: { themes: [{ id: "t1", name: "Research Desk", tagline: "research you can steer", areaKeys: ["scenarios/research-desk"] }, { id: "t2", name: "Agent Manager", tagline: "every agent, one place", areaKeys: ["scenarios/agent-manager"] }] },
    draft: {
      title: "Vrooli v3.3.0: Agents that do real work",
      wordCount: 1040,
      sections: [
        { id: "overview", kind: "overview", heading: "Overview", markdown: "This release brings 2,370 commits.", blocks: [{ id: "o1", kind: "paragraph", text: "This release brings 2,370 commits.", sourceIds: ["scenarios/research-desk"] }] },
        { id: "t1", kind: "theme", themeId: "t1", heading: "Research Desk: research you can steer", markdown: "Steer research from a phone.", editedByOperator: true, blocks: [{ id: "b1", kind: "paragraph", text: "Steer research from a phone.", sourceIds: ["scenarios/research-desk#1"] }],
          proposal: { heading: "Research Desk: supervised research", markdown: "A rewritten paragraph.", blocks: [] } },
      ],
      versions: [{ number: 1, author: "ai", createdAt: "2026-12-01T14:22:00Z", label: "Draft written" }],
    },
  });
}

function handoff(open: boolean) {
  return create(ReleaseHandoffSchema, {
    title: "Vrooli v3.3.0: Agents that do real work",
    bodyMarkdown: "# Vrooli v3.3.0\n\nThis release brings 2,370 commits.",
    version: "v3.3.0",
    suggestedVersion: "v3.3.0",
    versionReason: "minor: new areas, nothing removed from the public surface",
    alternativeVersion: "v4.0.0",
    alternativeReason: "26 scenarios removed",
    compareUrl: "https://github.com/example-org/example-repo/compare/master...agi?expand=1",
    copyUnlocked: !open,
    copyLockedReason: open ? "Resolve 1 privacy finding first" : "",
    releasePath: "docs/releases/v3.3.0.md",
    bodyDigest: "sha256:reviewed",
    wordCount: 1040,
    githubPublish: { available: false, state: "locked", reason: "Connect GitHub first. Copy-out works without it.", connectionState: "not_connected" },
    privacy: { passed: !open, open: open ? 1 : 0, findings: open ? [{ id: "f1", category: "internal_id", resolution: "open", sectionId: "t1", excerpt: "programme-four-20261110", sectionHeading: "Research Desk", message: "Readers can't use it." }] : [] },
    repositoryName: "vrooli",
  });
}

function renderDesk(isMobile = false, deskParam = "desk-1") {
  const onDeskChange = vi.fn();
  const onExit = vi.fn();
  const { queryClient } = renderWithProviders(<ReleaseDeskWorkspace repoId="7" deskParam={deskParam} onDeskChange={onDeskChange} onExit={onExit} isMobile={isMobile} />);
  return { onDeskChange, onExit, queryClient };
}

beforeEach(() => {
  vi.mocked(api.checkDesk).mockResolvedValue(create(DeskMovementSchema, { moved: false }));
  vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, {
    row: { key: "scenarios/research-desk", label: "scenarios/research-desk", kind: "scenario", change: "new", summaryState: "summarized" },
    summary: { state: "succeeded", tier: "fast", tagline: "Supervised research", claims: [{ text: "Research runs from a phone.", sourceIds: ["S1"] }] },
    sources: [{ id: "S1", kind: "doc", reference: "scenarios/research-desk/README.md", title: "scenarios/research-desk/README.md", detail: "Added · lines 1–6" }],
  }));
});

describe("Release Desk workspace", () => {
  it.each([false, true])("reviews current failed rows and restores the area browser (mobile %s)", async (mobile) => {
    const data = desk();
    for (const row of data.areas.slice(0, 2)) row.summaryState = "failed";
    if (!data.run) throw new Error("Expected an existing release run");
    data.run.areas = create(AreaRunProgressSchema, { state: "failed", total: 3, failed: 3 });
    vi.mocked(api.getDesk).mockResolvedValue(data);
    renderDesk(mobile);
    const search = await screen.findByRole("searchbox");
    fireEvent.change(search, { target: { value: "gone" } });
    fireEvent.click(screen.getByRole("button", { name: "Review 2 failed summaries" }));
    expect(search).toHaveValue("");
    expect(screen.queryByTestId("release-area-scenarios/gone")).toBeNull();
    fireEvent.click(screen.getByTestId("release-filter-new"));
    fireEvent.change(search, { target: { value: "research" } });
    fireEvent.click(screen.getByTestId("release-area-scenarios/research-desk"));
    if (mobile) fireEvent.click(screen.getByTestId("release-nav-areas"));
    expect(screen.getByRole("searchbox")).toHaveValue("research");
    fireEvent.click(screen.getByRole("button", { name: "Exit review" }));
    expect(screen.getByRole("searchbox")).toHaveValue("gone");
    expect(screen.getByTestId("release-area-scenarios/gone")).toBeVisible();
  });

  it("keeps one keyboard stop and names the active panel in each nested tablist", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    renderDesk();
    const workspace = within(await screen.findByRole("tablist", { name: "Release draft" }));
    const area = workspace.getByRole("tab", { name: "Area" });
    area.focus();
    fireEvent.keyDown(area, { key: "End" });
    const handoffTab = workspace.getByRole("tab", { name: "Handoff" });
    expect(handoffTab).toHaveFocus();
    fireEvent.keyDown(handoffTab, { key: "ArrowLeft" });
    expect(workspace.getByRole("tab", { name: "Draft" })).toHaveFocus();
    const views = within(await screen.findByRole("tablist", { name: "Draft view" }));
    const preview = views.getByRole("tab", { name: "Preview" });
    fireEvent.keyDown(preview, { key: "ArrowLeft" });
    const markdown = views.getByRole("tab", { name: "Markdown", selected: true });
    expect(markdown).toHaveFocus();
    expect(preview.tabIndex).toBe(-1);
    expect(screen.getByRole("tabpanel", { name: "Markdown" }).id).toBe(markdown.getAttribute("aria-controls"));
  });

  it("resumes the latest desk, or offers the chooser when there is none", async () => {
    vi.mocked(api.listDesks).mockResolvedValueOnce([]);
    const { onDeskChange } = renderDesk(false, "");
    await waitFor(() => expect(onDeskChange).toHaveBeenCalledWith(CHOOSE_DESK));
  });

  it("keeps the new repository selected when the previous snapshot finishes opening", async () => {
    let finish!: (value: ReleaseDesk) => void;
    vi.mocked(api.listDesks).mockResolvedValue([]);
    vi.mocked(api.openDesk).mockReturnValue(new Promise((resolve) => { finish = resolve; }));
    const props = { deskParam: CHOOSE_DESK, onDeskChange: vi.fn(), onExit: vi.fn(), isMobile: false };
    const view = renderWithProviders(<ReleaseDeskWorkspace {...props} repoId="7" />);
    fireEvent.click(await screen.findByTestId("release-open"));
    await waitFor(() => expect(api.openDesk).toHaveBeenCalled());
    view.rerender(<ReleaseDeskWorkspace {...props} repoId="8" />);
    await act(async () => finish(desk()));
    expect(props.onDeskChange).not.toHaveBeenCalled();
    expect(screen.getByTestId("release-open")).toBeEnabled();
  });

  it("keeps the newest revision when a poll finishes after a desk action", async () => {
    let finish!: (value: ReleaseDesk) => void;
    vi.mocked(api.getDesk).mockResolvedValueOnce(desk()).mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const { result, queryClient } = renderHookWithQueryClient(() => useReleaseDesk(ref));
    await waitFor(() => expect(result.current.desk?.revision).toBe(4n));
    act(() => result.current.reload());
    const duplicate = vi.fn();
    await act(async () => {
      const update = result.current.run("edit", async () => desk({ revision: 5n }));
      await result.current.run("edit", duplicate);
      await update;
      finish(desk());
    });
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(result.current.desk?.revision).toBe(5n);
    expect(duplicate).not.toHaveBeenCalled();
  });

  it("finds areas beyond the collapsed group by path and keeps the search on mobile return and resize", async () => {
    const areas = Array.from({ length: 14 }, (_, index) => ({
      key: `area-${index}`, label: `Area ${index}`, path: `scenarios/component-${index}`,
      change: "new", kind: "scenario", impact: BigInt(20 - index),
    }));
    vi.mocked(api.getDesk).mockResolvedValue(desk({ areas }));
    const props = { repoId: "7", deskParam: "desk-1", onDeskChange: vi.fn(), onExit: vi.fn() };
    const view = renderWithProviders(<ReleaseDeskWorkspace {...props} isMobile={false} />);
    const input = await screen.findByRole("searchbox");
    expect(screen.queryByTestId("release-area-area-13")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "New 14 areas" }));
    fireEvent.change(input, { target: { value: " COMPONENT-13 " } });
    expect(screen.getByText("1 matching area")).toBeVisible();
    fireEvent.click(screen.getByTestId("release-filter-changed"));
    expect(screen.getByText("No areas match your search.")).toBeVisible();
    fireEvent.click(screen.getByTestId("release-filter-new"));
    view.rerender(<ReleaseDeskWorkspace {...props} isMobile />);
    fireEvent.click(screen.getByTestId("release-area-area-13"));
    fireEvent.click(within(screen.getByTestId("gct-mobile-content")).getByRole("button", { name: "Areas" }));
    expect(screen.getByRole("searchbox")).toHaveValue(" COMPONENT-13 ");
    view.rerender(<ReleaseDeskWorkspace {...props} isMobile={false} />);
    expect(screen.getByTestId("release-area-area-13")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Clear area search" }));
    expect(screen.getByRole("searchbox")).toHaveFocus();
    expect(screen.getByRole("button", { name: "New 14 areas" })).toHaveAttribute("aria-expanded", "false");
  });

  it("returns from snapshot drilldown to the filtered mobile list across layout changes", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk());
    const props = { repoId: "7", deskParam: "desk-1", onDeskChange: vi.fn(), onExit: vi.fn() };
    const view = renderWithProviders(<ReleaseDeskWorkspace {...props} isMobile />);
    fireEvent.change(await screen.findByRole("searchbox"), { target: { value: "missing" } });
    fireEvent.click(screen.getByRole("button", { name: "Snapshot" }));
    const content = within(screen.getByTestId("gct-mobile-content"));
    expect(content.getByRole("button", { name: "Areas" })).toHaveFocus();
    view.rerender(<ReleaseDeskWorkspace {...props} isMobile={false} />);
    expect(screen.getByTestId("release-snapshot")).toBeVisible();
    view.rerender(<ReleaseDeskWorkspace {...props} isMobile />);
    const [largestArea] = within(screen.getByTestId("release-snapshot")).getAllByRole("button");
    if (!largestArea) throw new Error("Expected an area in the snapshot");
    fireEvent.click(largestArea);
    const back = within(screen.getByTestId("gct-mobile-content")).getByRole("button", { name: "Snapshot" });
    expect(back).toHaveFocus();
    fireEvent.click(back);
    fireEvent.click(within(screen.getByTestId("gct-mobile-content")).getByRole("button", { name: "Areas" }));
    expect(screen.getByRole("searchbox")).toHaveValue("missing");
    expect(screen.getByRole("button", { name: "Snapshot" })).toHaveFocus();
  });

  it("keeps the same active tab across screen sizes", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    const props = { repoId: "7", deskParam: "desk-1", onDeskChange: vi.fn(), onExit: vi.fn() };
    const view = renderWithProviders(<ReleaseDeskWorkspace {...props} isMobile />);
    fireEvent.click(await screen.findByTestId("release-nav-draft"));
    view.rerender(<ReleaseDeskWorkspace {...props} isMobile={false} />);
    expect(screen.getByRole("tab", { name: "Draft" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows action failures on mobile and lets the operator dismiss them", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk());
    vi.mocked(api.startAreaSummaries).mockRejectedValueOnce(new Error("Summaries unavailable"));
    renderDesk(true);
    fireEvent.click(await screen.findByTestId("release-next-action"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Summaries unavailable");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("pins master ← the current branch and starts nothing", async () => {
    vi.mocked(api.listDesks).mockResolvedValue([]);
    vi.mocked(api.openDesk).mockResolvedValue(desk());
    const { onDeskChange } = renderDesk(false, CHOOSE_DESK);
    fireEvent.click(await screen.findByTestId("release-open"));
    await waitFor(() => expect(api.openDesk).toHaveBeenCalledWith("7", "master", "agi"));
    expect(onDeskChange).toHaveBeenCalledWith("desk-1");
    expect(api.startAreaSummaries).not.toHaveBeenCalled();
  });

  it("takes over the slots like History mode and starts summaries only on request", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk());
    vi.mocked(api.startAreaSummaries).mockResolvedValue(desk({ run: { snapshot: { state: "succeeded" }, areas: create(AreaRunProgressSchema, { state: "running", total: 3, running: 3 }) } }));
    const { onExit } = renderDesk();
    expect(await screen.findByTestId("release-areas-panel")).toBeInTheDocument();
    expect(screen.getByText("Release Desk")).toBeInTheDocument();
    expect(screen.getByTestId("release-run-panel")).toBeInTheDocument();
    expect(screen.getByTestId("release-snapshot")).toBeInTheDocument();
    expect(screen.getByText("Merges cleanly")).toBeInTheDocument();
    expect(api.startAreaSummaries).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("release-next-action"));
    await waitFor(() => expect(api.startAreaSummaries).toHaveBeenCalledWith(ref, "fast"));
    fireEvent.click(screen.getByTestId("exit-release-desk"));
    expect(onExit).toHaveBeenCalled();
  });

  it("shows an area's cited summary and sources", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk());
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-area-scenarios/research-desk"));
    const detail = await screen.findByTestId("release-area-detail");
    expect(await within(detail).findByText(/Research runs from a phone/)).toBeInTheDocument();
    expect(within(detail).getAllByText("scenarios/research-desk/README.md").length).toBeGreaterThan(0);
  });

  it("closes the previous area's summary editor when another area is selected", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk());
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-area-scenarios/research-desk"));
    const details = await screen.findByTestId("release-area-detail");
    fireEvent.click(await within(details).findByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Your summary" }), { target: { value: "Research only" } });
    fireEvent.click(screen.getByTestId("release-area-scenarios/agent-manager"));
    expect(screen.queryByRole("textbox", { name: "Your summary" })).toBeNull();
  });

  it("offers recovery when the recent desks cannot be loaded", async () => {
    vi.mocked(api.listDesks).mockRejectedValueOnce(new Error("Cannot list desks")).mockResolvedValueOnce([]);
    const { onDeskChange } = renderDesk(false, "");
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot list desks");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(onDeskChange).toHaveBeenCalledWith(CHOOSE_DESK));
  });

  it("reads a selected file patch on demand from the pinned area", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk({ mergeBase: "cccccccccccc" }));
    vi.mocked(api.readAreaEvidence).mockResolvedValue(create(ReadAreaEvidenceResponseSchema, {
      files: [{ path: "scenarios/research-desk/file.md", status: "A", linesAdded: 1n }], total: 1,
    }));
    vi.mocked(api.readAreaPatch).mockResolvedValue("@@ -0,0 +1 @@\n+New content\n");
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-area-scenarios/research-desk"));
    const detail = within(await screen.findByTestId("release-area-detail"));
    fireEvent.click(await detail.findByRole("button", { name: "Net diff" }));
    const fileList = within(await detail.findByRole("list", { name: "Changed files" }));
    fireEvent.click(await fileList.findByRole("button", { name: /scenarios\/research-desk\/file\.md/ }));
    expect(await screen.findByText("+New content")).toBeInTheDocument();
    expect(api.readAreaPatch).toHaveBeenCalledWith(ref, "scenarios/research-desk", "scenarios/research-desk/file.md", { expectedMergeBase: "cccccccccccc", expectedHead: "bbbbbbbbbbbb" });
  });

  it("offers branch movement as an update that keeps edits", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(desk({ movement: { moved: true, headRef: "agi", pinnedHead: "bbbbbbbbbbbb", currentHead: "cccccccccccc", newCommits: 6, affectedAreaKeys: ["scenarios/research-desk"] } }));
    vi.mocked(api.refreshDesk).mockResolvedValue(desk());
    renderDesk();
    const banner = await screen.findByTestId("release-moved-banner");
    expect(banner).toHaveTextContent("agi has 6 new commits");
    expect(banner).toHaveTextContent("your edits are kept");
    fireEvent.click(screen.getByTestId("release-update-areas"));
    await waitFor(() => expect(api.refreshDesk).toHaveBeenCalledWith(ref, 4n));
  });

  it("shows a later base-only move after keeping the earlier pins", async () => {
    const movement = create(DeskMovementSchema, {
      moved: true, baseMoved: true, pinnedBase: "111111111111", currentBase: "222222222222",
      pinnedHead: "aaaaaaaaaaaa", currentHead: "aaaaaaaaaaaa", affectedAreaKeys: [],
    });
    vi.mocked(api.checkDesk).mockResolvedValue(movement);
    vi.mocked(api.getDesk).mockResolvedValue(desk({ movement }));
    const { queryClient } = renderDesk();
    const first = await screen.findByTestId("release-moved-banner");
    expect(first).toHaveTextContent("master moved");
    expect(first).not.toHaveTextContent("0 new commits");
    fireEvent.click(within(first).getByRole("button", { name: "Keep pinned" }));
    expect(screen.queryByTestId("release-moved-banner")).toBeNull();

    const next = create(DeskMovementSchema, { ...movement, currentBase: "333333333333" });
    vi.mocked(api.checkDesk).mockResolvedValue(next);
    vi.mocked(api.getDesk).mockResolvedValue(desk({ movement: next }));
    await act(() => queryClient.invalidateQueries({ queryKey: [...deskKey(ref), "movement"], exact: true }));
    const nextBanner = await screen.findByTestId("release-moved-banner");
    fireEvent.click(within(nextBanner).getByRole("button", { name: "Details" }));
    expect(nextBanner).toHaveTextContent("3333333");
  });

  it("keeps operator edits and asks before using a regenerated section", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.resolveSectionProposal).mockResolvedValue(drafted());
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-draft"));
    expect(await screen.findByText("Edited by you · kept")).toBeInTheDocument();
    const compare = screen.getByTestId("release-proposal-compare");
    expect(compare).toHaveTextContent("A rewritten paragraph.");
    fireEvent.click(within(compare).getByText("Keep current"));
    await waitFor(() => expect(api.resolveSectionProposal).toHaveBeenCalledWith(ref, "t1", false, 4n));
    fireEvent.click(screen.getByText("Steer research from a phone."));
    await waitFor(() => expect(screen.getByTestId("release-evidence")).toHaveTextContent("Research runs from a phone."));
  });

  it("distinguishes area citations, linked evidence, and missing claims", async () => {
    const snapshot = drafted();
    const key = "scenarios/research-desk";
    const citedBlock = snapshot.draft?.sections[1]?.blocks[0];
    if (!citedBlock) throw new Error("Expected cited draft block");
    citedBlock.sourceIds = [key, key + "#1", key + "#3"];
    vi.mocked(api.getDesk).mockResolvedValue(snapshot);
    vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, {
      summary: { tagline: "Supervised research", claims: [
        { text: "Mobile research", sourceIds: ["S1", "S3"] },
        { text: "Unrelated change", sourceIds: ["S2"] },
      ] },
      sources: [{ id: "S1", title: "Mobile README" }, { id: "S2", title: "Unrelated plan" }],
    }));
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-draft"));
    fireEvent.click(screen.getByText("This release brings 2,370 commits."));
    const panel = within(screen.getByTestId("release-evidence"));
    expect(await panel.findByText(/Cites the area as a whole/)).toHaveTextContent("Supervised research");
    expect(panel.queryByText(/Mobile research/)).toBeNull();
    fireEvent.click(screen.getByText("Steer research from a phone."));
    expect(await panel.findByText(/Claim 1 · Mobile research/)).toBeInTheDocument();
    expect(panel.getByText("Mobile README")).toBeInTheDocument();
    expect(panel.getByText(/Source S3 is unavailable/)).toBeInTheDocument();
    expect(panel.getByText(/Claim 3 is unavailable/)).toBeInTheDocument();
    expect(panel.queryByText("Unrelated plan")).toBeNull();
  });

  it("resolves the first claim of a manual summary without attaching arbitrary area sources", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, {
      manualSummary: "Operators can steer research from a phone.",
      summary: { state: "manual", manual: true, claims: [{ text: "Cached AI claim", sourceIds: ["S1"] }] },
      sources: [{ id: "S1", title: "Other file" }],
    }));
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-draft"));
    fireEvent.click(screen.getByText("Steer research from a phone."));
    const panel = within(screen.getByTestId("release-evidence"));
    expect(await panel.findByText(/Operator summary · Operators can steer research from a phone/)).toBeInTheDocument();
    expect(panel.queryByText(/Cached AI claim/)).toBeNull();
    expect(panel.getByText(/current area evidence/)).toBeInTheDocument();
    expect(panel.queryByText("Other file")).toBeNull();
  });

  it.each(["title", "t1"])("opens the editable privacy finding at %s and preserves local edits on return", async (sectionId) => {
    const report = handoff(true);
    const finding = report.privacy?.findings[0];
    if (!finding) throw new Error("Expected a privacy finding in the handoff fixture");
    finding.sectionId = sectionId;
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(report);
    renderDesk();
    const openEditor = async () => {
      fireEvent.click(await screen.findByTestId("release-tab-handoff"));
      const edit = await screen.findByRole("button", { name: "Edit in draft" });
      await waitFor(() => expect(edit).toBeEnabled());
      fireEvent.click(edit);
      return screen.findByRole("textbox", { name: sectionId === "title" ? "Release title" : "Text" });
    };
    const field = await openEditor();
    expect(field).toHaveValue(sectionId === "title" ? drafted().draft?.title : "Steer research from a phone.");
    fireEvent.change(field, { target: { value: "A reader-friendly rewrite" } });
    expect(await openEditor()).toHaveValue("A reader-friendly rewrite");
    expect(api.resolvePrivacyFinding).not.toHaveBeenCalled();
  });

  it("locks copy and save until the privacy check passes, and never publishes", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(true));
    vi.mocked(api.resolvePrivacyFinding).mockResolvedValue(drafted());
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    await screen.findByTestId("release-privacy");
    expect(screen.getByTestId("release-copy-body")).toBeDisabled();
    expect(screen.getByTestId("release-save")).toBeDisabled();
    expect(screen.getByRole("link", { name: /Open GitHub comparison/ })).toBeVisible();
    expect(screen.queryByRole("button", { name: /Connect GitHub first|Locked/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Review 1 finding to unlock copying" }));
    expect(screen.getByText("Remove")).toHaveFocus();
    fireEvent.click(screen.getByText("Remove"));
    await waitFor(() => expect(api.resolvePrivacyFinding).toHaveBeenCalledWith(ref, "f1", "remove", 4n));
  });

  it("keeps the body mounted and locks copy and file creation while a newer revision is checked", async () => {
    const data = drafted();
    vi.mocked(api.getDesk).mockResolvedValue(data);
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    const { queryClient } = renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    const body = await screen.findByTestId("release-handoff-body");
    fireEvent.click(screen.getByTestId("release-save"));
    let finish!: (value: ReturnType<typeof handoff>) => void;
    vi.mocked(api.getHandoff).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    act(() => { queryClient.setQueryData(deskKey(ref), { ...data, revision: data.revision + 1n }); });
    await screen.findByText("Checking the latest draft…");
    expect(screen.getByTestId("release-handoff-body")).toBe(body);
    expect(screen.getByTestId("release-create-file")).toBeDisabled();
    expect(screen.getByTestId("release-copy-body")).toBeDisabled();
    expect(screen.queryByRole("link", { name: "Open GitHub comparison" })).toBeNull();
    act(() => finish(handoff(true)));
    await screen.findByText("1 to resolve");
    expect(screen.getByTestId("release-copy-body")).toBeDisabled();
    expect(screen.queryByTestId("release-create-file")).toBeNull();
  });

  it("retains the checked body after a newer handoff check fails, with outgoing actions locked", async () => {
    const data = drafted();
    const reviewed = handoff(false);
    vi.mocked(api.getDesk).mockResolvedValue(data);
    vi.mocked(api.getHandoff).mockResolvedValue(reviewed);
    const { queryClient } = renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    const body = await screen.findByTestId("release-handoff-body");
    expect(screen.getByTestId("release-copy-body")).toBeEnabled();

    vi.mocked(api.getHandoff).mockRejectedValueOnce(new Error("Offline"));
    act(() => { queryClient.setQueryData(deskKey(ref), { ...data, revision: data.revision + 1n }); });
    expect(await screen.findByRole("alert")).toHaveTextContent("The last checked draft is still visible. Offline");
    expect(screen.getByTestId("release-handoff-body")).toBe(body);
    expect(screen.getByTestId("release-copy-body")).toBeDisabled();
    expect(screen.getByTestId("release-save")).toBeDisabled();
    expect(screen.queryByRole("link", { name: "Open GitHub comparison" })).toBeNull();

    const newBody = "Checked text for the new revision";
    vi.mocked(api.getHandoff).mockResolvedValue({ ...reviewed, bodyMarkdown: newBody, bodyDigest: "sha256:new" });
    fireEvent.click(screen.getByRole("button", { name: "Retry check" }));
    expect(await screen.findByText(newBody)).toBeVisible();
    expect(screen.getByTestId("release-copy-body")).toBeEnabled();
    expect(api.saveReleaseFile).not.toHaveBeenCalled();
  });

  it("ignores clipboard confirmation from an earlier reviewed draft", async () => {
    const reviewed = handoff(false);
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(reviewed);
    let settle!: (ok: boolean) => void;
    vi.mocked(copyText).mockImplementationOnce(() => new Promise(resolve => { settle = resolve; }));
    const { queryClient } = renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    fireEvent.click(await screen.findByRole("button", { name: "Copy body" }));
    expect(copyText).toHaveBeenCalledWith(reviewed.bodyMarkdown);

    const next = { ...reviewed, bodyDigest: "sha256:updated", bodyMarkdown: "Updated reviewed draft." };
    vi.mocked(api.getHandoff).mockResolvedValue(next);
    await act(() => queryClient.invalidateQueries({ queryKey: ["release-handoff"] }));
    expect(await screen.findByText(next.bodyMarkdown)).toBeVisible();
    await act(async () => settle(true));
    expect(screen.getByRole("button", { name: "Copy body" })).toBeEnabled();

    vi.mocked(copyText).mockResolvedValueOnce(true);
    fireEvent.click(screen.getByRole("button", { name: "Copy body" }));
    expect(await screen.findByRole("button", { name: "Body copied" })).toBeVisible();
    expect(copyText).toHaveBeenLastCalledWith(next.bodyMarkdown);
  });

  it("keeps pinned notes copyable and hides the named comparison when a branch moves", async () => {
    const data = drafted();
    vi.mocked(api.getDesk).mockResolvedValue(data);
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    const { queryClient } = renderDesk(true);
    fireEvent.click(await screen.findByTestId("release-nav-handoff"));
    const actions = await screen.findByRole("group", { name: "Pull request actions" });
    expect(within(actions).getByRole("link", { name: "Open GitHub comparison" })).toBeVisible();

    act(() => {
      queryClient.setQueryData(deskKey(ref), {
        ...data,
        movement: create(DeskMovementSchema, { moved: true, pinnedHead: data.head?.commit, currentHead: "cccccccccccc", newCommits: 1 }),
      });
    });
    expect(await within(actions).findByTestId("release-comparison-unavailable")).toHaveTextContent("The draft still uses the pinned commits.");
    expect(within(actions).queryByRole("link", { name: "Open GitHub comparison" })).toBeNull();
    expect(within(actions).getByRole("button", { name: "Copy body" })).toBeEnabled();
    expect(screen.getByText("Pinned aaaaaaaaaaaa ← bbbbbbbbbbbb")).toBeVisible();
  });

  it("opens the section with changed evidence while preserving access to the draft copy", async () => {
    const data = drafted();
    if (!data.draft?.sections[1]) throw new Error("The fixture must include a second section");
    data.draft.sections[1].stale = true;
    vi.mocked(api.getDesk).mockResolvedValue(data);
    vi.mocked(api.getHandoff).mockResolvedValue({ ...handoff(false), compareUrl: "" });
    renderDesk(true);
    fireEvent.click(await screen.findByTestId("release-nav-handoff"));
    const actions = await screen.findByRole("group", { name: "Pull request actions" });
    expect(within(actions).queryByRole("link", { name: "Open GitHub comparison" })).toBeNull();
    expect(within(actions).getByRole("button", { name: "Copy body" })).toBeEnabled();
    fireEvent.click(within(actions).getByRole("button", { name: "Review changed section" }));
    expect(await screen.findByRole("textbox", { name: "Text" })).toHaveValue("Steer research from a phone.");
    expect(screen.getByRole("region", { name: "Research Desk: research you can steer" })).toHaveFocus();
  });

  it("recovers from a failed handoff check and shows the server's destination once", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    const result = handoff(false);
    result.destination = "vrooli · Pull request master ← agi";
    vi.mocked(api.getHandoff).mockRejectedValueOnce(new Error("Offline")).mockResolvedValue(result);
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
    fireEvent.click(screen.getByRole("button", { name: "Retry check" }));
    expect(await screen.findByText(result.destination, { exact: true })).toBeVisible();
  });

  it("validates version edits locally and requires a new file confirmation after cancelling", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    fireEvent.click(await screen.findByTestId("release-save"));
    const input = screen.getByLabelText("Version");
    fireEvent.change(input, { target: { value: "next release" } });
    expect(screen.getByRole("button", { name: "Use" })).toBeDisabled();
    expect(input).toHaveAccessibleDescription(/v3.3.0/);
    expect(screen.getByRole("button", { name: "Copy body" })).toBeDisabled();
    expect(screen.getByText("Apply or cancel the version edit before copying.")).toBeVisible();
    expect(screen.queryByTestId("release-create-file")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(input).toHaveValue("v3.3.0");
    expect(screen.getByTestId("release-save")).toBeEnabled();
    expect(screen.queryByTestId("release-create-file")).toBeNull();
  });

  it("asks for fresh confirmation when the reviewed body changes", async () => {
    const result = handoff(false);
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(result);
    const { queryClient } = renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    fireEvent.click(await screen.findByTestId("release-save"));
    expect(screen.getByTestId("release-create-file")).toBeEnabled();
    vi.mocked(api.getHandoff).mockResolvedValue({ ...result, bodyDigest: "new digest", bodyMarkdown: "Changed body" });
    await act(() => queryClient.invalidateQueries({ queryKey: ["release-handoff"] }));
    await screen.findByText("Changed body");
    expect(screen.queryByTestId("release-create-file")).toBeNull();
    expect(screen.getByTestId("release-save")).toBeEnabled();
  });

  it("offers the latest draft when the server refuses a stale file confirmation", async () => {
    const reviewed = handoff(false);
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(reviewed);
    vi.mocked(api.saveReleaseFile).mockRejectedValueOnce(new ConnectError("Review the body again", Code.FailedPrecondition));
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    fireEvent.click(await screen.findByTestId("release-save"));
    fireEvent.click(screen.getByTestId("release-create-file"));

    const review = await screen.findByRole("button", { name: "Review latest draft" });
    expect(screen.queryByTestId("release-create-file")).toBeNull();
    const next = { ...reviewed, bodyDigest: "sha256:new", bodyMarkdown: "Newest reviewed body" };
    vi.mocked(api.getHandoff).mockResolvedValue(next);
    fireEvent.click(review);
    expect(await screen.findByText(next.bodyMarkdown)).toBeVisible();
    expect(screen.getByTestId("release-save")).toBeEnabled();
    expect(api.saveReleaseFile).toHaveBeenCalledTimes(1);
  });

  it("saves the reviewed body only after confirmation, as an unstaged file", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    vi.mocked(api.saveReleaseFile).mockResolvedValue({ path: "docs/releases/v3.3.0.md", staged: false } as Awaited<ReturnType<typeof api.saveReleaseFile>>);
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    fireEvent.click(await screen.findByTestId("release-save"));
    expect(api.saveReleaseFile).not.toHaveBeenCalled();
    expect(screen.getByTestId("release-save-confirm")).toHaveTextContent("It is not staged or committed");
    fireEvent.click(screen.getByTestId("release-create-file"));
    await waitFor(() => expect(api.saveReleaseFile).toHaveBeenCalledWith(ref, "v3.3.0", "sha256:reviewed"));
    expect(await screen.findByText(/Created docs\/releases\/v3.3.0.md. It is not staged/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Open GitHub comparison/ })).toHaveAttribute("href", "https://github.com/example-org/example-repo/compare/master...agi?expand=1");
    expect(screen.getByText(/finish creating and merging the pull request on GitHub/i)).toBeVisible();
    expect(screen.queryByRole("button", { name: /connect github first|locked/i })).toBeNull();
    expect(screen.queryByRole("link", { name: /Open compare page/ })).toBeNull();
  });

  it("uses the Areas, Themes, Draft and Handoff bar on a phone", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    renderDesk(true);
    const nav = await screen.findByTestId("release-mobile-nav");
    for (const label of ["Areas", "Themes", "Draft", "Handoff"]) expect(within(nav).getByText(label)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("release-nav-draft"));
    expect(await screen.findByText("Regenerate section")).toBeInTheDocument();
  });

  it("keeps copy and GitHub comparison together in the phone handoff actions", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(false));
    renderDesk(true);
    fireEvent.click(await screen.findByTestId("release-nav-handoff"));

    const actions = await screen.findByRole("group", { name: "Pull request actions" });
    expect(within(actions).getByRole("button", { name: "Copy body" })).toBeEnabled();
    expect(within(actions).getByRole("link", { name: "Open GitHub comparison" })).toHaveAttribute("target", "_blank");
    expect(within(actions).queryByTestId("release-save")).toBeNull();
  });
});

describe("Release Desk model", () => {
  it("orders the run: summaries, themes, draft, handoff", () => {
    expect(runSteps(desk()).next).toBe("summaries");
    expect(runSteps(desk({ run: { areas: create(AreaRunProgressSchema, { state: "running", total: 3 }) } })).next).toBe("wait");
    expect(runSteps(desk({ areas: desk().areas.map(row => ({ ...row, summaryState: "summarized" })), run: { areas: create(AreaRunProgressSchema, { state: "succeeded", total: 3, succeeded: 3 }) } })).next).toBe("themes");
    expect(runSteps(drafted()).next).toBe("handoff");
  });

  it("groups cited claims by area", () => {
    expect(citedAreas(["a#1", "a#3", "b"])).toEqual([{ areaKey: "a", claims: [1, 3] }, { areaKey: "b", claims: [] }]);
  });

  it("moves, merges and reorders themes without losing areas", () => {
    const themes = [{ id: "t1", name: "One", tagline: "", areaKeys: ["a", "b"] }, { id: "t2", name: "Two", tagline: "", areaKeys: ["c"] }];
    expect(moveArea(themes, "b", "t2").map((t) => t.areaKeys)).toEqual([["a"], ["c", "b"]]);
    expect(moveArea(themes, "b", "__unassigned__").flatMap((t) => t.areaKeys)).toEqual(["a", "c"]);
    expect(mergeThemes(themes, "t2", "t1")).toEqual([{ id: "t1", name: "One", tagline: "", areaKeys: ["a", "b", "c"] }]);
    expect(reorder(themes, 1, 0).map((t) => t.id)).toEqual(["t2", "t1"]);
  });
});
