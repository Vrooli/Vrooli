import { expect, it, vi } from "vitest";
import { fireEvent, screen, render } from "@testing-library/react";
import { CollectionPage, CollectionReader } from "../../../../components/CollectionPage/versions/1.7.10/CollectionPage";

it("moves focus into mobile details and recovers when the opener disappears", () => {
  const media = window.matchMedia;
  const change = vi.fn();
  vi.stubGlobal("matchMedia", (query: string) =>
    query.includes("55.999rem")
      ? {
          matches: true,
          addEventListener: vi.fn(),
          removeEventListener: vi.fn(),
        }
      : media.call(window, query),
  );
  const page = (pane: "collection" | "inspector", removed = false) => (
    <CollectionPage
      mobilePane={pane}
      onMobilePaneChange={change}
      detailLabel="Task details"
      regions={{
        header: false,
        filters: false,
        collection: removed ? "No tasks" : <button>Open task</button>,
        inspector: removed ? null : "Review changes",
      }}
    />
  );
  try {
    const { container, rerender } = render(page("collection"));
    screen.getByText("Open task").focus();
    rerender(page("inspector"));
    expect(screen.getByRole("region", { name: "Task details" })).toHaveFocus();
    fireEvent.click(screen.getByText("Back to collection"));
    expect(change).toHaveBeenCalledWith("collection");
    const opener = screen.getByRole("button", { name: "Open task" });
    vi.spyOn(opener, "getClientRects").mockReturnValue([
      new DOMRect(),
    ] as unknown as DOMRectList);
    rerender(page("collection"));
    expect(opener).toHaveFocus();
    rerender(page("inspector"));
    opener.setAttribute("disabled", "");
    rerender(page("collection"));
    expect(
      container.querySelector("[data-rcl-collection-primary]"),
    ).toHaveFocus();
    rerender(page("inspector"));
    rerender(page("collection", true));
    expect(
      container.querySelector("[data-rcl-collection-primary]"),
    ).toHaveFocus();
  } finally {
    vi.unstubAllGlobals();
  }
});

it("gives embedded queues independent scroll regions without constraining standalone pages", () => {
  const content = {
    collection: <div><div data-rcl-virtualized="true">Queue</div></div>,
    inspector: <article>Selected item</article>,
  };
  const { container, rerender } = render(
    <CollectionPage mobilePane="collection" regions={{ ...content, header: false, filters: false }} />,
  );
  const page = () => container.querySelector<HTMLElement>("[data-rcl-collection-page]")!;
  const primary = () => container.querySelector<HTMLElement>("[data-rcl-collection-primary]")!;
  const inspector = screen.getByRole("region", { name: "Selected item details" });
  expect(getComputedStyle(page()).blockSize).toBe("100%");
  expect(getComputedStyle(primary()).overflow).toBe("auto");
  expect(getComputedStyle(inspector).overflow).toBe("auto");
  expect(getComputedStyle(screen.getByText("Queue").parentElement!).flexGrow).toBe("1");
  rerender(<CollectionPage regions={{ ...content, header: "Tasks" }} />);
  expect(page().hasAttribute("data-rcl-collection-embedded")).toBe(false);
  expect(getComputedStyle(primary()).overflow).not.toBe("auto");
});

it("returns focus to a recycled virtual row by key, respecting subsequent user focus", () => {
  const media = window.matchMedia;
  vi.stubGlobal("matchMedia", (query: string) => query.includes("55.999rem")
    ? { matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }
    : media.call(window, query));
  vi.useFakeTimers();
  const page = (mobilePane: "collection" | "inspector") => (
    <CollectionPage mobilePane={mobilePane} regions={{
      header: false,
      filters: false,
      collection: <>
        <button>Other</button>
        {mobilePane === "collection" && <button data-rcl-collection-key="task:499">Task</button>}
      </>,
      inspector: "Detail",
    }} />
  );
  try {
    const { rerender } = render(page("collection"));
    for (const moved of [false, true]) {
      screen.getByText("Task").focus();
      rerender(page("inspector"));
      rerender(page("collection"));
      const task = screen.getByText("Task");
      vi.spyOn(task, "getClientRects").mockReturnValue([new DOMRect()] as unknown as DOMRectList);
      const other = screen.getByText("Other");
      if (moved) other.focus();
      vi.advanceTimersByTime(32);
      expect(moved ? other : task).toHaveFocus();
    }
  } finally {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});

it("retains the reader and its state when keyboard-accessible context opens and closes", () => {
  const reader = (expanded: boolean) => (
    <CollectionReader contextLabel="Provenance" context={expanded && <p>Saved yesterday</p>}>
      <input aria-label="Find in conversation" />
    </CollectionReader>
  );
  const { rerender } = render(reader(false));
  const input = screen.getByRole("textbox");
  fireEvent.change(input, { target: { value: "recovery" } });
  rerender(reader(true));
  expect(screen.getByRole("region", { name: "Provenance" }).tabIndex).toBe(0);
  expect(screen.getByRole("textbox")).toBe(input);
  rerender(reader(false));
  expect(screen.queryByRole("region", { name: "Provenance" })).toBeNull();
  expect(screen.getByRole("textbox")).toBe(input);
  expect(input).toHaveValue("recovery");
});
