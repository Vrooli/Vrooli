import { fireEvent, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../test-utils";
import { MessagesFilterPopover } from "../components/messages/MessagesFilterPopover";
import { DEFAULT_MESSAGE_FILTER_STATE } from "../components/MessageJumpList.helpers";

function openFilters() {
  const filters = { ...DEFAULT_MESSAGE_FILTER_STATE, status: "failed" as const, role: "user" as const };
  const searchOptions = { mode: "text" as const, role: "user" as const, caseSensitive: true, wholeWord: false };
  const onFiltersChange = vi.fn();
  const onSearchOptionsChange = vi.fn();
  const onReset = vi.fn();
  render(<MessagesFilterPopover {...{ filters, searchOptions, onFiltersChange, onSearchOptionsChange, onReset }}
    sourceOptions={["codex", "opencode"]} activeCount={2} />);
  const trigger = screen.getByTestId("messages-filter-toggle");
  expect(trigger).toHaveAccessibleName(/2 active/);
  fireEvent.click(trigger);
  return { filters, searchOptions, onFiltersChange, onSearchOptionsChange, onReset };
}

it("preserves the current role when searching work records or changing how text matches", () => {
  const { searchOptions, onSearchOptionsChange, onFiltersChange } = openFilters();
  for (const [control, change] of [
    [screen.getByText("messageJumpList.modeRegex"), { mode: "regex" }],
    [screen.getByLabelText("messageJumpList.matchCase"), { caseSensitive: false }],
    [screen.getByText("messageJumpList.wholeWord"), { wholeWord: true }],
    [screen.getByText("messageJumpList.includeWork"), { includeWork: true }],
  ] as const) {
    fireEvent.click(control);
    expect(onSearchOptionsChange).toHaveBeenLastCalledWith({ ...searchOptions, ...change });
  }
  expect(onFiltersChange).not.toHaveBeenCalled();
});

it("can narrow a failed-message review to OpenCode while keeping unrelated filters", () => {
  const { filters, onFiltersChange, onSearchOptionsChange, onReset } = openFilters();
  for (const [label, change] of [
    ["roleOpenCode", { role: "source:opencode" }],
    ["filterAssistant", { role: "assistant" }],
    ["sortNewest", { sort: "newest" }],
    ["groupRole", { group: "role" }],
    ["statusSummarized", { status: "summarized" }],
    ["contentCode", { content: "code" }],
  ] as const) {
    fireEvent.click(screen.getByText("messageJumpList." + label));
    expect(onFiltersChange).toHaveBeenLastCalledWith({ ...filters, ...change });
  }
  const roles = screen.getByRole("group", { name: "messageJumpList.filterAriaLabel" });
  fireEvent.click(within(roles).getByText("messageJumpList.filterAll"));
  expect(onFiltersChange).toHaveBeenLastCalledWith({ ...filters, role: "all" });
  expect(onReset).not.toHaveBeenCalled();
  expect(onSearchOptionsChange).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("messages-filter-reset"));
  expect(onReset).toHaveBeenCalledOnce();
});
