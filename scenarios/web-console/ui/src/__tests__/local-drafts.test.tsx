import { strings } from "../consts/strings";
import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { useComposerDraft } from "../hooks/useComposerDraft";
import { LocalDrafts } from "../components/settings/LocalDrafts";

it("shows orphaned and legacy drafts and restores without replacing existing text", () => {
  localStorage.clear();
  localStorage.setItem("wc-mobile-draft-old", "orphan text");
  localStorage.setItem("wc-mobile-draft", "legacy text");
  localStorage.setItem("wc-mobile-draft-new", "current");
  localStorage.setItem("other", "unrelated");
  const opened = vi.fn();
  function Harness() {
    const draft = useComposerDraft("new");
    return <LocalDrafts panes={[{ sessionId: "new", name: "Work" }]} composerDraft={draft}
      onRequestClose={vi.fn()} onOpenComposer={() => opened(draft.getValue())} />;
  }
  renderWithProviders(<Harness />);
  fireEvent.click(screen.getByText(strings.settings.sessionsSection.draftsTitle));
  expect(screen.getByText("legacy text")).toBeVisible();
  expect(screen.queryByText("unrelated")).toBeNull();
  const row = screen.getByText("orphan text").parentElement!;
  fireEvent.click(row.querySelectorAll("button")[1]!);
  expect(opened).toHaveBeenCalledWith("current\norphan text");
  expect(localStorage.getItem("wc-mobile-draft-old")).toBe("orphan text");
});
