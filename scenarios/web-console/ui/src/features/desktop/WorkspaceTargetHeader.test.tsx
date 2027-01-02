import userEvent from "@testing-library/user-event";
import { createRef } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { WorkspaceTargetHeader } from "./WorkspaceTargetHeader";

function renderHeader() {
  render(<WorkspaceTargetHeader
    isDevice={false}
    driving="idle"
    busy={false}
    onClose={() => undefined}
    onSwitch={() => undefined}
    commands={[]}
    menuTrigger={createRef<HTMLButtonElement>()}
    detail={{ id: "target-id", label: "Browser" }}
  />);
}

it("uses locale keys for shared target chrome in pseudo-locale tests", () => {
  renderHeader();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.chooseTarget })).toBeVisible();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.options })).toBeVisible();
});

it.each([
  ["en", "Choose a target", "Target options"],
  ["ar", "اختر هدفًا", "خيارات الهدف"],
  ["ja", "ターゲットを選択", "ターゲットのオプション"],
] as const)("renders accessible target chrome in %s", async (locale, choose, options) => {
  await setLocale(locale);
  renderHeader();
  expect(screen.getByRole("button", { name: choose })).toBeVisible();
  expect(screen.getByRole("button", { name: options })).toBeVisible();
});

it("keeps picker navigation and pane controls in a single workspace row", () => {
  render(<WorkspaceTargetHeader picking isDevice={false} driving="idle" busy={false}
    sidebarToggle={<button>Sessions</button>} paneActions={<button>Switch pane</button>}
    onClose={() => undefined} onSwitch={() => undefined} commands={[]} menuTrigger={createRef<HTMLButtonElement>()} />);
  const header = screen.getByRole("banner");
  expect(header).toHaveClass("wc-chrome-surface", "h-11", "border-b");
  expect(header).toContainElement(screen.getByRole("button", { name: "Sessions" }));
  expect(header).toContainElement(screen.getByRole("button", { name: "Switch pane" }));
  expect(header).toContainElement(screen.getByRole("button", { name: strings.workspaceTargetHeader.back }));
  expect(header).toHaveTextContent(strings.workspaceTargetPicker.title.targets);
});

it("switches browser sessions from the title and reserves the arrow for all targets", async () => {
  const switchTarget = vi.fn();
  const openSession = vi.fn();
  render(<WorkspaceTargetHeader isDevice={false} name="Work" driving="idle" busy={false}
    onClose={vi.fn()} onSwitch={switchTarget} commands={[]} menuTrigger={createRef<HTMLButtonElement>()}
    sessions={[{ label: "Shopping", invoke: openSession }]} />);
  await userEvent.setup().click(screen.getByRole("button", { name: "Work" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Shopping" }));
  expect(openSession).toHaveBeenCalledOnce();
  expect(switchTarget).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.switch }));
  expect(switchTarget).toHaveBeenCalledOnce();
});
