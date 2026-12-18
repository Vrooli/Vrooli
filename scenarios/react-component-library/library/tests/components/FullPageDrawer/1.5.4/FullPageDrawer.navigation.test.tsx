import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { FullPageDrawer, drawerNavigation } from "../../../../components/FullPageDrawer/versions/1.5.4/FullPageDrawer";

import { createRef } from "react";

it.each([false, true])(
  "uses the heading unless focus is explicitly directed (%s)",
  async (direct) => {
    const root = createRef<HTMLDivElement>();
    const input = createRef<HTMLInputElement>();
    const close = vi.fn();
    renderWithProviders(
      <FullPageDrawer
        ref={root}
        open
        title="Tasks"
        closeLabel="Close"
        onClose={close}
        initialFocusRef={direct ? input : undefined}
      >
        <input ref={input} aria-label="Search tasks" />
      </FullPageDrawer>,
    );
    expect(root.current).toContainElement(screen.getByRole("dialog"));
    await waitFor(() =>
      expect(screen.getByRole(direct ? "textbox" : "heading")).toHaveFocus(),
    );
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(close).toHaveBeenCalledTimes(1);
  },
);

it.each([[true, true], [true, false], [false, true]])(
  "keeps Close unless both navigation (%s) and menu (%s) are supplied",
  async (leading, menu) => {
    const close = vi.fn();
    const back = vi.fn();
    renderWithProviders(
      <FullPageDrawer
        open title="Review" closeLabel="Close" onClose={close}
        testId="review" dismissAffordance="navigation"
        headerLeading={leading ? <button onClick={back}>Back</button> : null}
        headerActions={menu ? <button onClick={close}>Close review</button> : null}
      >
        <p>Saved messages</p>
      </FullPageDrawer>,
    );
    await waitFor(() => expect(screen.getByRole("heading", { name: "Review" })).toHaveFocus());
    expect(Boolean(screen.queryByTestId("review.close"))).toBe(!(leading && menu));
    if (leading) {
      fireEvent.click(screen.getByRole("button", { name: "Back" }));
      expect(back).toHaveBeenCalledOnce();
      expect(close).not.toHaveBeenCalled();
    }
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(close).toHaveBeenCalledOnce();
  },
);

it("supports the reader close action and retains a direct exit without a menu", () => {
  const back = <button>Back</button>;
  const close = vi.fn();
  const renderReader = (hasMenu: boolean) => {
    const header = drawerNavigation(back, "History", hasMenu);
    return <FullPageDrawer
      {...header.props}
      open
      testId="reader"
      closeLabel="Close"
      onClose={close}
      headerActions={header.closeInMenu && <button onClick={close}>Close history</button>}
    >Messages</FullPageDrawer>;
  };
  const view = renderWithProviders(renderReader(true));
  fireEvent.click(screen.getByRole("button", { name: "Close history" }));
  expect(close).toHaveBeenCalledOnce();
  view.rerender(renderReader(false));
  fireEvent.click(screen.getByTestId("reader.close"));
  expect(close).toHaveBeenCalledTimes(2);
});
