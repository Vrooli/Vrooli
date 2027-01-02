import type { ReactElement } from "react";
import { vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "./renderWithProviders";
import { WorkspaceContext, type Workspace } from "../app/workspace";

export function page(ui: ReactElement, route = "/", props: Partial<Workspace> = {}) {
  if (!("showModal" in HTMLDialogElement.prototype)) {
    Object.defineProperties(HTMLDialogElement.prototype, {
      showModal: {
        configurable: true,
        value(this: HTMLDialogElement) {
          this.open = true;
        },
      },
      close: {
        configurable: true,
        value(this: HTMLDialogElement) {
          this.open = false;
        },
      },
    });
  }
  const workspace: Workspace = {
    libraryId: "lib",
    phone: false,
    expert: false,
    setExpert: vi.fn(),
    guest: false,
    changeGuest: vi.fn(),
    notify: vi.fn(),
    bringIn: vi.fn(),
    sendOut: vi.fn(),
    ...props,
  };
  const user = userEvent.setup();
  const view = renderWithProviders(<WorkspaceContext.Provider value={workspace}>{ui}</WorkspaceContext.Provider>, {
    route,
  });
  const click = async (name: string | RegExp) => user.click(await screen.findByRole("button", { name }));
  return { ...view, user, workspace, click };
}
