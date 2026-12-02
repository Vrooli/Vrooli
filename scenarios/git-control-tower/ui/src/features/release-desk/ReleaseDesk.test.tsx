import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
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
import { CHOOSE_DESK, ReleaseDeskWorkspace } from "./ReleaseDeskWorkspace";
import { deskKey } from "./useReleaseDesk";
import { citedAreas, runSteps } from "./model";
import { mergeThemes, moveArea, reorder } from "./ThemesTab";

vi.mock("./api", async (load) => {
  const actual = await load<typeof import("./api")>();
  const mocked = Object.fromEntries(Object.entries(actual).map(([name, value]) => [name, typeof value === "function" && !["isConflict", "errorMessage", "requestKey"].includes(name) ? vi.fn() : value]));
  return mocked;
});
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
    privacy: { passed: !open, open: open ? 1 : 0, findings: open ? [{ id: "f1", category: "internal_id", excerpt: "programme-four-20261110", sectionHeading: "Research Desk", message: "Readers can't use it." }] : [] },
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
  it("resumes the latest desk, or offers the chooser when there is none", async () => {
    vi.mocked(api.listDesks).mockResolvedValueOnce([]);
    const { onDeskChange } = renderDesk(false, "");
    await waitFor(() => expect(onDeskChange).toHaveBeenCalledWith(CHOOSE_DESK));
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
    expect(await screen.findByTestId("release-moved-banner")).toHaveTextContent("3333333");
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

  it("locks copy and save until the privacy check passes, and never publishes", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    vi.mocked(api.getHandoff).mockResolvedValue(handoff(true));
    vi.mocked(api.resolvePrivacyFinding).mockResolvedValue(drafted());
    renderDesk();
    fireEvent.click(await screen.findByTestId("release-tab-handoff"));
    await screen.findByTestId("release-privacy");
    expect(screen.getByTestId("release-copy-body")).toBeDisabled();
    expect(screen.getByTestId("release-save")).toBeDisabled();
    expect(screen.getByText("Connect GitHub first").closest("button")).toBeDisabled();
    fireEvent.click(screen.getByText("Remove"));
    await waitFor(() => expect(api.resolvePrivacyFinding).toHaveBeenCalledWith(ref, "f1", "remove", 4n));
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
    expect(screen.getByRole("link", { name: /Open compare page/ })).toHaveAttribute("href", "https://github.com/example-org/example-repo/compare/master...agi?expand=1");
  });

  it("uses the Areas, Themes, Draft and Handoff bar on a phone", async () => {
    vi.mocked(api.getDesk).mockResolvedValue(drafted());
    renderDesk(true);
    const nav = await screen.findByTestId("release-mobile-nav");
    for (const label of ["Areas", "Themes", "Draft", "Handoff"]) expect(within(nav).getByText(label)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("release-nav-draft"));
    expect(await screen.findByText("Regenerate section")).toBeInTheDocument();
  });
});

describe("Release Desk model", () => {
  it("orders the run: summaries, themes, draft, handoff", () => {
    expect(runSteps(desk()).next).toBe("summaries");
    expect(runSteps(desk({ run: { areas: create(AreaRunProgressSchema, { state: "running", total: 3 }) } })).next).toBe("wait");
    expect(runSteps(desk({ run: { areas: create(AreaRunProgressSchema, { state: "succeeded", total: 3, succeeded: 3 }) } })).next).toBe("themes");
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
