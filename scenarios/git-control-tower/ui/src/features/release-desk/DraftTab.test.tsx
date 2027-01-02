import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen } from "@testing-library/react";
import { ReleaseDeskSchema, ReleaseRunSchema, ReleaseSectionProposalSchema, ReleaseStageSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { DraftTab } from "./DraftTab";
import type { DeskController } from "./useReleaseDesk";

function controller(): DeskController {
  const desk = create(ReleaseDeskSchema, { draft: { title: "Notes", sections:
    ["First", "Second"].map((heading) => ({
      heading, id: heading, kind: "theme", markdown: heading + " text",
      blocks: [{ id: "paragraph", kind: "paragraph", text: heading + " text" }],
    })),
  } });
  return {
    desk, ref: { deskId: "desk", repositoryId: "repo" }, busy: null, loading: false,
    actionError: null, loadError: null, clearError: vi.fn(), reload: vi.fn(), run: vi.fn(),
  };
}

describe("Draft editor", () => {
  beforeEach(() => sessionStorage.clear());

  it("preserves a local section through remote revisions and asks before overwriting updated text", () => {
    const desk = controller();
    const view = renderWithProviders(<DraftTab controller={desk} />);
    fireEvent.click(screen.getByRole("tab", { name: "Markdown" }));
    fireEvent.change(screen.getByLabelText("Text"), { target: { value: "My section" } });
    const updated = controller();
    const section = updated.desk?.draft?.sections[0];
    if (!updated.desk || !section) throw new Error("Expected a draft section");
    updated.desk.revision = 2n;
    view.rerender(<DraftTab controller={updated} />);
    expect(screen.getByRole("button", { name: "Save section" })).toBeEnabled();
    section.markdown = "Remote section";
    view.rerender(<DraftTab controller={updated} />);
    expect(screen.getByLabelText("Text")).toHaveValue("My section");
    expect(screen.getByRole("alert")).toHaveTextContent("Remote section");
    expect(screen.getByRole("button", { name: "Save section" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Keep my section edits" }));
    expect(screen.getByRole("button", { name: "Save section" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(screen.getByLabelText("Text")).toHaveValue("Remote section");
  });

  it("recovers older saved title edits and preserves the local title after a failed save", async () => {
    sessionStorage.setItem('gct.release-desk.["repo","desk"].title', JSON.stringify("Local title"));
    const desk = controller();
    vi.mocked(desk.run).mockResolvedValue(undefined);
    renderWithProviders(<DraftTab controller={desk} />);
    expect(screen.getByLabelText("Release title")).toHaveValue("Local title");
    expect(screen.getByRole("alert")).toHaveTextContent("Current saved title: Notes");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Keep my title edit" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await vi.waitFor(() => expect(desk.run).toHaveBeenCalledOnce());
    expect(screen.getByLabelText("Release title")).toHaveValue("Local title");
  });

  it("shows a draft execution read failure even when an older draft is available", () => {
    const desk = controller();
    if (!desk.desk) throw new Error("Expected release desk");
    desk.desk.run = create(ReleaseRunSchema, { draft: create(ReleaseStageSchema, {
      state: "running",
      error: "The release text provider could not confirm this execution's status. GCT will check the same execution again.",
      errorCode: "execution_status_unavailable",
      retryable: true,
    }) });
    expect(desk.desk.run?.draft?.errorCode).toBe("execution_status_unavailable");
    renderWithProviders(<DraftTab controller={desk} />);
    expect(screen.getByRole("alert")).toHaveTextContent("execution_status_unavailable");
    expect(screen.getByRole("alert")).toHaveTextContent("GCT will keep checking this execution.");
    expect(screen.getByText("Notes")).toBeVisible();
  });

  it("keeps separate local section edits across navigation and a remount", () => {
    const desk = controller();
    const view = renderWithProviders(<DraftTab controller={desk} compact />);
    fireEvent.click(screen.getByRole("tab", { name: "Markdown" }));
    fireEvent.change(screen.getByLabelText("Text"), { target: { value: "Working copy" } });
    expect(screen.getByRole("status")).toHaveTextContent("Unsaved changes");
    fireEvent.change(screen.getByLabelText("Section"), { target: { value: "Second" } });
    expect(screen.getByLabelText("Text")).toHaveValue("Second text");
    view.unmount();

    renderWithProviders(<DraftTab controller={desk} />);
    fireEvent.click(screen.getByRole("tab", { name: "Markdown" }));
    expect(screen.getByLabelText("Text")).toHaveValue("Working copy");
    fireEvent.click(screen.getByRole("button", { name: "Title" }));
    expect(screen.getByLabelText("Release title")).toHaveValue("Notes");
  });

  it("preserves a newer working copy when an earlier editor finishes saving after unmount", async () => {
    const desk = controller();
    let finish: () => void = () => { throw new Error("Save was never started"); };
    vi.mocked(desk.run).mockImplementation(() => new Promise((resolve) => {
      finish = () => resolve(desk.desk);
    }));
    const mount = () => {
      const view = renderWithProviders(<DraftTab controller={desk} />);
      fireEvent.click(screen.getByRole("tab", { name: "Markdown" }));
      return view;
    };
    const first = mount();
    fireEvent.change(screen.getByLabelText("Text"), { target: { value: "First edit" } });
    fireEvent.click(screen.getByRole("button", { name: "Save section" }));
    first.unmount();
    const second = mount();
    fireEvent.change(screen.getByLabelText("Text"), { target: { value: "Later edit" } });
    await act(async () => finish());
    second.unmount();
    mount();
    expect(screen.getByLabelText("Text")).toHaveValue("Later edit");
  });

  it("pins a clicked sentence while hovering temporarily inspects another", () => {
    renderWithProviders(<DraftTab controller={controller()} />);
    const first = screen.getByRole("button", { name: "First text" });
    const second = screen.getByRole("button", { name: "Second text" });
    fireEvent.click(second);
    expect(screen.getByTestId("release-evidence")).toHaveTextContent("Second text");
    fireEvent.mouseEnter(first);
    expect(screen.getByTestId("release-evidence")).toHaveTextContent("First text");
    fireEvent.mouseLeave(first);
    expect(screen.getByTestId("release-evidence")).toHaveTextContent("Second text");
    expect(first).toHaveAttribute("aria-pressed", "false");
  });

  it("reviews both versions on mobile and keeps the proposal available after a failed decision", async () => {
    const desk = controller();
    const section = desk.desk?.draft?.sections[0];
    if (!section) throw new Error("Expected a draft section");
    section.proposal = create(ReleaseSectionProposalSchema, { heading: "Revised heading", markdown: "Revised paragraph", note: "Lead with the phone" });
    vi.mocked(desk.run).mockResolvedValue(undefined);
    renderWithProviders(<DraftTab controller={desk} compact />);
    fireEvent.click(screen.getByRole("button", { name: "Compare new version" }));
    const proposed = screen.getByRole("tabpanel", { name: "Proposed" });
    expect(proposed).toHaveTextContent("Revised paragraph");
    proposed.scrollTop = 210;
    fireEvent.click(screen.getByRole("tab", { name: "Current" }));
    const current = screen.getByRole("tabpanel", { name: "Current" });
    expect(current).toHaveTextContent("First text");
    current.scrollTop = 90;
    fireEvent.click(screen.getByRole("tab", { name: "Proposed" }));
    expect(proposed.scrollTop).toBe(210);
    fireEvent.click(screen.getByRole("tab", { name: "Current" }));
    expect(current.scrollTop).toBe(90);
    await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Keep current" })); });
    expect(desk.run).toHaveBeenCalledWith("resolve", expect.any(Function));
    expect(screen.getByRole("tab", { name: "Current" })).toHaveAttribute("aria-selected", "true");
    fireEvent.click(screen.getByRole("button", { name: "Back to draft" }));
    expect(screen.getByRole("button", { name: "Compare new version" })).toBeVisible();
  });

  it("opens one regeneration form on mobile and disables repeat runs", () => {
    const desk = controller();
    const view = renderWithProviders(<DraftTab controller={desk} compact />);
    fireEvent.click(screen.getByRole("button", { name: "Regenerate section" }));
    expect(screen.getAllByLabelText("Note for regeneration")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    const section = desk.desk?.draft?.sections[0];
    if (!section) throw new Error("Expected a draft section");
    section.regenerateState = "running";
    view.rerender(<DraftTab controller={desk} compact />);
    expect(screen.getByRole("button", { name: "Regenerate section" })).toBeDisabled();
  });
});
