import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef, useState } from "react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1.3.11";
import { ContextMenu } from "@vrooli/react-component-library/ContextMenu/1.3.9";
import { Dialog } from "@vrooli/react-component-library/Dialog/1.3.12";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2.0.5";
import { Popover, PopoverParts } from "@vrooli/react-component-library/Popover/1.4.4";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1.3.10";
import bottomSheetManifest from "../../../../components/BottomSheet/component.json";
import contextMenuManifest from "../../../../components/ContextMenu/component.json";
import dialogManifest from "../../../../components/Dialog/component.json";
import menuManifest from "../../../../components/Menu/component.json";
import popoverManifest from "../../../../components/Popover/component.json";
import responsiveDialogManifest from "../../../../components/ResponsiveDialog/component.json";

type OverlayName = "Popover" | "Menu" | "ContextMenu" | "Dialog" | "ResponsiveDialog" | "BottomSheet";

const items = [
  { id: "first", label: "First action", onSelect: vi.fn() },
  { id: "last", label: "Last action", onSelect: vi.fn() },
];

function OverlayHarness({ kind }: { kind: OverlayName }) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const closeProps = { open, onOpenChange: setOpen };
  const content = (
    <>
      <button type="button">First focus</button>
      <button type="button">Last focus</button>
    </>
  );

  if (kind === "Popover")
    return (
      <Popover {...closeProps}>
        <PopoverParts.Trigger>Launcher</PopoverParts.Trigger>
        <PopoverParts.Content initialFocus="none">{content}</PopoverParts.Content>
      </Popover>
    );
  if (kind === "Menu")
    return (
      <Menu {...closeProps}>
        <MenuTrigger>Launcher</MenuTrigger>
        <MenuContent>
          <MenuItem>First action</MenuItem>
          <MenuItem>Last action</MenuItem>
        </MenuContent>
      </Menu>
    );
  if (kind === "ContextMenu")
    return (
      <>
        <ContextMenu
          {...closeProps}
          anchorRef={triggerRef}
          title="Actions"
          closeLabel="Close actions"
          items={items}
          triggers={["contextmenu"]}
        >
          <button ref={triggerRef} type="button">Launcher</button>
        </ContextMenu>
      </>
    );

  return (
    <>
      <button ref={triggerRef} type="button" onClick={() => setOpen(true)}>Launcher</button>
      {kind === "Dialog" && (
        <Dialog
          {...closeProps}
          onClose={() => setOpen(false)}
          title="Overlay"
          closeLabel="Close"
          returnFocusRef={triggerRef}
        >
          {content}
        </Dialog>
      )}
      {kind === "ResponsiveDialog" && (
        <ResponsiveDialog
          {...closeProps}
          title="Overlay"
          closeLabel="Close"
          returnFocusRef={triggerRef}
        >
          {content}
        </ResponsiveDialog>
      )}
      {kind === "BottomSheet" && (
        <BottomSheet
          {...closeProps}
          title="Overlay"
          closeLabel="Close"
          returnFocusRef={triggerRef}
        >
          {content}
        </BottomSheet>
      )}
    </>
  );
}

function setViewport(width: number) {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    value: (query: string) => ({
      matches: query.includes("min-width") ? width >= 768 : false,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }),
  });
  Object.defineProperty(document.documentElement, "clientWidth", { configurable: true, value: width });
  Object.defineProperty(window, "innerWidth", { configurable: true, value: width });
}

function open(kind: OverlayName, width = 390) {
  setViewport(width);
  const result = render(<OverlayHarness key={kind} kind={kind} />);
  const launcher = result.container.querySelector<HTMLButtonElement>("button")!;
  if (kind === "ContextMenu") {
    launcher.focus();
    fireEvent.contextMenu(launcher, { clientX: 10, clientY: 10 });
  } else {
    fireEvent.click(launcher);
  }
  return { ...result, launcher };
}

const overlays: OverlayName[] = ["Popover", "Menu", "ContextMenu", "Dialog", "ResponsiveDialog", "BottomSheet"];

beforeAll(() => {
  expect({
    Popover: { imported: "1.4.4", latest: popoverManifest.latest },
    Menu: { imported: "2.0.5", latest: menuManifest.latest },
    ContextMenu: { imported: "1.3.9", latest: contextMenuManifest.latest },
    Dialog: { imported: "1.3.12", latest: dialogManifest.latest },
    ResponsiveDialog: { imported: "1.3.10", latest: responsiveDialogManifest.latest },
    BottomSheet: { imported: "1.3.11", latest: bottomSheetManifest.latest },
  }).toEqual({
    Popover: { imported: popoverManifest.latest, latest: popoverManifest.latest },
    Menu: { imported: menuManifest.latest, latest: menuManifest.latest },
    ContextMenu: { imported: contextMenuManifest.latest, latest: contextMenuManifest.latest },
    Dialog: { imported: dialogManifest.latest, latest: dialogManifest.latest },
    ResponsiveDialog: { imported: responsiveDialogManifest.latest, latest: responsiveDialogManifest.latest },
    BottomSheet: { imported: bottomSheetManifest.latest, latest: bottomSheetManifest.latest },
  });
});

describe("current overlay releases share dismissal and focus ownership", () => {
  it.each(overlays)("%s closes on Escape and returns focus to its launcher", async (kind) => {
    const { launcher } = open(kind);
    const focusedContent = kind === "ContextMenu"
      ? screen.getByRole("menuitem", { name: "First action" })
      : kind === "Menu"
        ? screen.getByRole("menuitem", { name: "First action" })
        : kind === "Popover"
          ? screen.getByRole("button", { name: "First focus" })
          : screen.getByRole("button", { name: "First focus" });
    focusedContent.focus();
    fireEvent.keyDown(focusedContent, { key: "Escape" });

    await waitFor(() => expect(launcher).toHaveFocus());
  });

  it.each(overlays)("%s dismisses from outside its surface", async (kind) => {
    open(kind, kind === "ContextMenu" ? 1024 : 390);
    if (kind === "Popover" || kind === "Menu" || (kind === "ContextMenu" && window.innerWidth >= 768)) {
      fireEvent.pointerDown(document.body);
    } else if (kind === "ContextMenu") {
      fireEvent.click(screen.getByTestId("overlays.context-menu"));
    } else {
      fireEvent.click(screen.getByTestId(`overlays.${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : "dialog"}.backdrop`));
    }

    await waitFor(() => {
      const selector = kind === "Popover" || kind === "Menu"
        ? "[data-rcl-popover]"
        : `[data-rcl-${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : kind === "ContextMenu" ? "context-menu" : "dialog"}]`;
      const root = document.querySelector<HTMLElement>(selector);
      const closed = !root || (kind === "Popover" || kind === "Menu"
        ? root?.getAttribute("data-open") === "false"
        : root?.getAttribute("data-state") === "closed");
      expect(closed).toBe(true);
    });
  });

  it.each(["ContextMenu", "Dialog", "ResponsiveDialog", "BottomSheet"] as const)(
    "%s traps focus and locks document scrolling in its modal presentation",
    async (kind) => {
      open(kind);
      await waitFor(() => expect(document.body.style.position).toBe("fixed"));
      const panel = document.querySelector<HTMLElement>(
        `[data-rcl-${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : kind === "ContextMenu" ? "context-menu" : "dialog"}] [role="${kind === "ContextMenu" ? "menu" : "dialog"}"], [data-rcl-${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : kind === "ContextMenu" ? "context-menu" : "dialog"}] .rcl-dialog__surface, [data-rcl-${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : kind === "ContextMenu" ? "context-menu" : "dialog"}] .rcl-responsive-dialog__panel, [data-rcl-${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : kind === "ContextMenu" ? "context-menu" : "dialog"}] .rcl-bottom-sheet__panel`,
      )!;
      const focusable = Array.from(panel.querySelectorAll<HTMLElement>("button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])"));
      let tab = true;
      act(() => {
        focusable.at(-1)!.focus();
        tab = fireEvent.keyDown(focusable.at(-1)!, { key: "Tab" });
      });
      expect(tab).toBe(false);
      expect(document.activeElement).toBe(focusable[0]);

      const backdrop = kind === "ContextMenu"
        ? document.querySelector<HTMLElement>(".rcl-context-menu__backdrop")!
        : screen.getByTestId(`overlays.${kind === "ResponsiveDialog" ? "responsive-dialog" : kind === "BottomSheet" ? "bottom-sheet" : "dialog"}.backdrop`);
      fireEvent.click(backdrop);
      await waitFor(() => expect(document.body.style.position).toBe(""));
      expect(document.body.style.overflow).not.toBe("hidden");
      expect(document.body.style.top).toBe("");
    },
  );

  it.each(["Popover", "Menu"] as const)("%s does not lock document scrolling or trap Tab", async (kind) => {
    open(kind);
    expect(document.body.style.position).toBe("");
    expect(document.body.style.overflow).not.toBe("hidden");
    expect(document.body.style.top).toBe("");
    const last = kind === "Menu"
      ? screen.getByRole("menuitem", { name: "Last action" })
      : screen.getByRole("button", { name: "Last focus" });
    let tab = true;
    act(() => {
      last.focus();
      tab = fireEvent.keyDown(last, { key: "Tab" });
    });
    expect(tab).toBe(true);
    expect(document.activeElement).toBe(last);
    expect(document.body.style.position).toBe("");
    expect(document.body.style.overflow).not.toBe("hidden");
    expect(document.body.style.top).toBe("");
  });
});
